package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"gopkg.in/yaml.v3"
)

func TestParseEnvironmentPort(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantPort  int
		wantValid bool
		wantError string
	}{
		{name: "unset"},
		{name: "blank", value: "   "},
		{name: "valid", value: "8318", wantPort: 8318, wantValid: true},
		{name: "trimmed", value: " 8318 ", wantPort: 8318, wantValid: true},
		{name: "lower bound", value: "1", wantPort: 1, wantValid: true},
		{name: "upper bound", value: "65535", wantPort: 65535, wantValid: true},
		{name: "not a number", value: "abc", wantError: "invalid CLI_PROXY_PORT"},
		{name: "zero", value: "0", wantError: "invalid CLI_PROXY_PORT"},
		{name: "negative", value: "-1", wantError: "invalid CLI_PROXY_PORT"},
		{name: "out of range", value: "65536", wantError: "invalid CLI_PROXY_PORT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			port, valid, err := parseEnvironmentPort(tt.value)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("parseEnvironmentPort(%q) error = %v, want %q", tt.value, err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if port != tt.wantPort || valid != tt.wantValid {
				t.Fatalf("parseEnvironmentPort(%q) = (%d, %v), want (%d, %v)", tt.value, port, valid, tt.wantPort, tt.wantValid)
			}
		})
	}
}

func TestWriteEnvironmentConfigSeed(t *testing.T) {
	t.Run("creates missing file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		data := []byte("port: 8318\n")
		if err := writeEnvironmentConfigSeed(path, data); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != string(data) {
			t.Fatalf("seed file = %q, %v", got, err)
		}
	})

	t.Run("rewrites differing content", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte("port: 8317\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		data := []byte("port: 8318\n")
		if err := writeEnvironmentConfigSeed(path, data); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != string(data) {
			t.Fatalf("seed file = %q, %v", got, err)
		}
	})

	t.Run("keeps identical content", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		data := []byte("port: 8318\n")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		old := mustStatModTime(t, path)
		if err := writeEnvironmentConfigSeed(path, data); err != nil {
			t.Fatal(err)
		}
		if got := mustStatModTime(t, path); !got.Equal(old) {
			t.Fatal("identical seed was rewritten")
		}
	})

	t.Run("skips empty data", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := writeEnvironmentConfigSeed(path, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("empty seed created a file: %v", err)
		}
	})

	t.Run("reports write failure", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing", "config.yaml")
		if err := writeEnvironmentConfigSeed(path, []byte("port: 8318\n")); err == nil {
			t.Fatal("expected an error for an unwritable path")
		}
	})
}

func mustStatModTime(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

func TestStoredConfigDiffersFromSeed(t *testing.T) {
	seed := []byte("config-version: 8\nserver:\n  port: 8318\n")
	prepared, err := config.PrepareConfigBytesForUploadWithOptional(seed, false)
	if err != nil {
		t.Fatal(err)
	}
	if !config.IsPreparedConfigFromSeed(seed, prepared) {
		t.Fatal("prepared seed must be recognized to suppress false warnings")
	}

	tests := []struct {
		name   string
		seed   []byte
		stored []byte
		want   bool
	}{
		{name: "identical bytes", seed: seed, stored: seed},
		{name: "empty stored", seed: seed},
		{name: "automatic startup rewrite", seed: seed, stored: prepared},
		{name: "meaningful difference", seed: seed, stored: []byte("config-version: 8\nserver:\n  port: 8318\naccess:\n  api-keys: [managed]\n"), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := storedConfigDiffersFromSeed(tt.seed, tt.stored); got != tt.want {
				t.Fatalf("storedConfigDiffersFromSeed() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReadEnvironmentConfig(t *testing.T) {
	tests := []struct {
		name         string
		config       string
		expectedPort string
		wantPort     int
		wantError    string
	}{
		{name: "legacy config on deployed port", config: "port: 8318\napi-keys: [client-key]\n", expectedPort: "8318", wantPort: 8318},
		{name: "legacy port overridden", config: "port: 8317\napi-keys: [client-key]\n", expectedPort: "8318", wantPort: 8318},
		{name: "v8 port overridden", config: "config-version: 8\nserver:\n  port: 8317\naccess:\n  api-keys: [client-key]\n", expectedPort: "8318", wantPort: 8318},
		{name: "missing port supplied by deployment", config: "api-keys: [client-key]\n", expectedPort: "8318", wantPort: 8318},
		{name: "no override", config: "port: 8317\n", wantPort: 8317},
		{name: "whitespace override", config: "port: 8317\n", expectedPort: " 8318 ", wantPort: 8318},
		{name: "aliased server", config: "defaults: &defaults\n  port: 8317\n  host: 0.0.0.0\nserver: *defaults\n", expectedPort: "8318", wantPort: 8318},
		{name: "invalid yaml", config: "port: [\n", expectedPort: "8318", wantError: "validate environment configuration"},
		{name: "comments only", config: "# no configuration\n", expectedPort: "8318", wantError: "config payload is empty"},
		{name: "missing port and override", config: "api-keys: [client-key]\n", wantError: "must set a server port"},
		{name: "invalid override", config: "port: 8317\n", expectedPort: "abc", wantError: "invalid CLI_PROXY_PORT"},
		{name: "zero override", config: "port: 8317\n", expectedPort: "0", wantError: "invalid CLI_PROXY_PORT"},
		{name: "out of range override", config: "port: 8317\n", expectedPort: "65536", wantError: "invalid CLI_PROXY_PORT"},
		{name: "invalid configured port", config: "port: 65536\n", wantError: "must set a server port"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			data, err := readEnvironmentConfig(path, tt.expectedPort)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("readEnvironmentConfig() error = %v, want %q", err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := config.ParseConfigBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			if got.Port != tt.wantPort {
				t.Fatalf("port = %d, want %d", got.Port, tt.wantPort)
			}
			before, err := config.ParseConfigBytes([]byte(tt.config))
			if err != nil {
				t.Fatal(err)
			}
			originalPort := before.Port
			before.Port = got.Port
			if !reflect.DeepEqual(before, got) {
				t.Fatal("port override changed other effective settings")
			}
			if originalPort == got.Port && string(data) != tt.config {
				t.Fatal("unchanged port should preserve the original payload")
			}
		})
	}
}

func TestEnvironmentPortOverridePreservesProviderConfig(t *testing.T) {
	payload := `# Keep custom settings and comments.
port: 8317
api-keys: [client-key]
openai-compatibility:
  - name: provider
    base-url: https://example.invalid/v1
    api-key-entries:
      - api-key: provider-key
    models:
      - name: test-model
        alias: friendly-model
custom-setting:
  port: 8317
  value: "00123"
`
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := readEnvironmentConfig(path, "8318")
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]any
	if err = yaml.Unmarshal([]byte(payload), &before); err != nil {
		t.Fatal(err)
	}
	if err = yaml.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	delete(after, "server")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("port override changed the original configuration values")
	}
	if !strings.Contains(string(data), "# Keep custom settings and comments.") {
		t.Fatal("port override discarded comments")
	}
}
