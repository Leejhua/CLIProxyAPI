package main

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"gopkg.in/yaml.v3"
)

func readEnvironmentConfig(path, expectedPortValue string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read environment configuration: %w", err)
	}
	cfg, err := config.ParseConfigBytes(data)
	if err != nil {
		return nil, fmt.Errorf("validate environment configuration: %w", err)
	}
	if value := strings.TrimSpace(expectedPortValue); value != "" {
		expectedPort, hasPort, errParse := parseEnvironmentPort(expectedPortValue)
		if errParse != nil {
			return nil, errParse
		}
		if hasPort && cfg.Port != expectedPort {
			// Override the effective v8 port without round-tripping Config, which
			// would discard unrecognized fields and rewrite credential values.
			var doc yaml.Node
			if err = yaml.Unmarshal(data, &doc); err != nil {
				return nil, fmt.Errorf("decode environment configuration: %w", err)
			}
			if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
				return nil, fmt.Errorf("environment configuration must be a YAML mapping")
			}
			root := doc.Content[0]
			server := environmentMappingValue(root, "server")
			if server.Kind == yaml.AliasNode {
				alias := server.Alias
				*server = *alias
				server.Anchor = ""
				server.Content = append([]*yaml.Node(nil), alias.Content...)
			}
			if server.Kind != yaml.MappingNode {
				*server = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			}
			port := environmentMappingValue(server, "port")
			*port = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(expectedPort), HeadComment: port.HeadComment, LineComment: port.LineComment}
			data, err = yaml.Marshal(&doc)
			if err != nil {
				return nil, fmt.Errorf("encode environment configuration: %w", err)
			}
			cfg, err = config.ParseConfigBytes(data)
			if err != nil {
				return nil, fmt.Errorf("validate overridden environment configuration: %w", err)
			}
		}
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return nil, fmt.Errorf("environment configuration must set a server port between 1 and 65535")
	}
	return data, nil
}

// parseEnvironmentPort validates CLI_PROXY_PORT, which may be unset.
func parseEnvironmentPort(value string) (int, bool, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, false, nil
	}
	port, errParse := strconv.Atoi(trimmed)
	if errParse != nil || port <= 0 || port > 65535 {
		return 0, false, fmt.Errorf("invalid CLI_PROXY_PORT %q", trimmed)
	}
	return port, true, nil
}

func environmentMappingValue(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			// Replace the pointer so aliases elsewhere retain their original value.
			value := *node.Content[i+1]
			node.Content[i+1] = &value
			return &value
		}
	}
	value := &yaml.Node{}
	node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
	return value
}

// writeEnvironmentConfigSeed saves the effective environment bytes so that a
// fresh database is seeded with the deployment port. A database that already
// holds configuration ignores this file, so it never overwrites stored values.
func writeEnvironmentConfigSeed(path string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	current, errRead := os.ReadFile(path)
	if errRead == nil && bytes.Equal(current, data) {
		return nil
	}
	if errWrite := os.WriteFile(path, data, 0o600); errWrite != nil {
		return fmt.Errorf("write environment configuration seed: %w", errWrite)
	}
	return nil
}

// storedConfigDiffersFromSeed reports whether the stored configuration wins over
// the environment seed without being one of the automatic startup rewrites
// (generated server-id and hashed management secret).
func storedConfigDiffersFromSeed(seed, stored []byte) bool {
	if len(stored) == 0 || bytes.Equal(seed, stored) {
		return false
	}
	return !config.IsPreparedConfigFromSeed(seed, stored)
}
