/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package config

import (
	"context"
	"log/slog"
	"os"
	"regexp"

	"go.yaml.in/yaml/v3"
)

var envVariable = regexp.MustCompile(`\$\{(\w+)\}`)

func ParseConfiguration(ctx context.Context, configPath string) *Configuration {
	content, err := os.ReadFile(configPath) // #nosec G304 -- the operator chooses the configuration file
	if err != nil {
		slog.ErrorContext(ctx, "Could not read configuration file", slog.String("path", configPath), slog.Any("error", err))
		return nil
	}
	configuration, err := decodeConfiguration(content)
	if err != nil {
		slog.ErrorContext(ctx, "Could not decode configuration file", slog.String("path", configPath), slog.Any("error", err))
		return nil
	}
	if hasErrors := validateConfiguration(ctx, configuration); hasErrors {
		return nil
	}
	return configuration
}

func decodeConfiguration(content []byte) (*Configuration, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(content, &document); err != nil {
		return nil, err
	}
	// A file without any content has no document node to decode. Validation reports what it lacks.
	if document.IsZero() {
		return &Configuration{}, nil
	}
	expandEnvVariables(&document)
	var configuration Configuration
	if err := document.Decode(&configuration); err != nil {
		return nil, err
	}
	return &configuration, nil
}

// expandEnvVariables replaces every ${name} in the scalars below node with the value of that
// environment variable and keeps the text of unset ones. Expansion happens inside parsed scalars,
// so a value is never read as YAML syntax. A plain scalar is resolved again afterwards, because
// numbers and booleans may come from a variable too.
func expandEnvVariables(node *yaml.Node) {
	switch node.Kind {
	case yaml.AliasNode:
		// The anchored node is expanded where it is defined.
		return
	case yaml.ScalarNode:
		expanded := envVariable.ReplaceAllStringFunc(node.Value, func(reference string) string {
			if value, ok := os.LookupEnv(envVariable.FindStringSubmatch(reference)[1]); ok {
				return value
			}
			return reference
		})
		if expanded == node.Value {
			return
		}
		node.Value = expanded
		if node.Style == 0 {
			node.Tag = ""
			// A string field decodes null to the empty string, so a password of "null" or "~"
			// would turn authentication off.
			if node.ShortTag() == "!!null" {
				node.Tag = "!!str"
			}
		}
	default:
		for _, child := range node.Content {
			expandEnvVariables(child)
		}
	}
}
