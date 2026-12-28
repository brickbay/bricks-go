package cfg

import (
	"fmt"
	"os"

	"github.com/brickbay/bricks-go/internal/yaml"
)

// ParseYAML parses a documented YAML subset into flat string values using the
// in-package parser under internal/yaml, with no third-party dependency. Nested
// mappings flatten with dots, scalars keep their text as written, sequences of
// scalars are comma-joined, and null values are omitted. An empty or
// comment-only document yields an empty map.
func ParseYAML(data []byte) (map[string]string, error) {
	tree, err := yaml.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("cfg: %w", err)
	}
	out := make(map[string]string)
	if err := flattenMap(out, tree, "", "yaml"); err != nil {
		return nil, err
	}
	return out, nil
}

// LoadYAMLFile reads the file at path and parses it with ParseYAML.
func LoadYAMLFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cfg: read %s: %w", path, err)
	}
	return ParseYAML(data)
}
