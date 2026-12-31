/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package config

import (
	"context"
	"log/slog"
	"os"
	"reflect"
	"regexp"
	"strings"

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
	normalizeKeys(&document, reflect.TypeFor[Configuration](), map[typedNode]bool{})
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

// typedNode is a mapping or a list of the file together with the configuration type it fills.
type typedNode struct {
	node   *yaml.Node
	target reflect.Type
}

// normalizeKeys rewrites each key below node that differs from a configuration key only in case to
// the documented spelling. The decoder ignores such a key like an unknown one, and an ignored
// Basic-Password would leave the receiver open. The keys of maps, such as room names, stay as
// they are. visited ends the walk at an anchor that contains itself, which the decoder reports.
func normalizeKeys(node *yaml.Node, target reflect.Type, visited map[typedNode]bool) {
	switch node.Kind {
	case yaml.DocumentNode:
		normalizeKeys(node.Content[0], target, visited)
	case yaml.AliasNode:
		normalizeKeys(node.Alias, target, visited)
	case yaml.SequenceNode:
		list := typedNode{node, target}
		if visited[list] {
			return
		}
		visited[list] = true
		// Either a list of the configuration or the mappings one merge key names.
		if target.Kind() == reflect.Slice {
			target = target.Elem()
		}
		for _, item := range node.Content {
			normalizeKeys(item, target, visited)
		}
	case yaml.MappingNode:
		mapping := typedNode{node, target}
		if target.Kind() != reflect.Struct || visited[mapping] {
			return
		}
		visited[mapping] = true
		for i := 0; i < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			if key.Kind == yaml.AliasNode {
				key = key.Alias
			}
			if key.ShortTag() == "!!merge" {
				normalizeKeys(value, target, visited)
				continue
			}
			for _, field := range reflect.VisibleFields(target) {
				if name := field.Tag.Get("yaml"); strings.EqualFold(key.Value, name) {
					node.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name, Line: key.Line, Column: key.Column}
					normalizeKeys(value, field.Type, visited)
				}
			}
		}
	}
}
