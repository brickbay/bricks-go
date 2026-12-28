package yaml_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/brickbay/bricks-go/internal/yaml"
)

func TestParseTree(t *testing.T) {
	data := []byte(`---
# leading comment
server:
  host: 0.0.0.0
  port: 8080
  none: null
tags: [web, api]
name: 'it''s quoted'
escaped: "line\nnext\t\"x\""
flow: {a: 1, b: {c: true}}
...
`)
	got, err := yaml.Parse(data)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want := map[string]any{
		"server": map[string]any{
			"host": "0.0.0.0",
			"port": "8080",
			"none": nil,
		},
		"tags":    []any{"web", "api"},
		"name":    "it's quoted",
		"escaped": "line\nnext\t\"x\"",
		"flow": map[string]any{
			"a": "1",
			"b": map[string]any{"c": "true"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse() = %#v, want %#v", got, want)
	}
}

func TestParseScalarsKeepText(t *testing.T) {
	got, err := yaml.Parse([]byte("int: 42\nfloat: 1.50\nbool: true\ntime: 2026-01-02T03:04:05Z\nquoted: \"\"\n"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want := map[string]any{
		"int":    "42",
		"float":  "1.50",
		"bool":   "true",
		"time":   "2026-01-02T03:04:05Z",
		"quoted": "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse() = %#v, want %#v", got, want)
	}
}

func TestParseBlockSequences(t *testing.T) {
	got, err := yaml.Parse([]byte("tags:\n  - a\n  - \"b c\"\nlist:\n  - 1\n"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want := map[string]any{
		"tags": []any{"a", "b c"},
		"list": []any{"1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse() = %#v, want %#v", got, want)
	}
}

func TestParseAnchorsAndAliases(t *testing.T) {
	got, err := yaml.Parse([]byte("base: &base value\ncopy: *base\nnested: &n\n  port: 8080\nagain: *n\n"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want := map[string]any{
		"base":   "value",
		"copy":   "value",
		"nested": map[string]any{"port": "8080"},
		"again":  map[string]any{"port": "8080"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse() = %#v, want %#v", got, want)
	}
}

func TestParseEmptyDocuments(t *testing.T) {
	for _, data := range []string{"", "# comment\n", "---\n", "---\n...\n"} {
		got, err := yaml.Parse([]byte(data))
		if err != nil || len(got) != 0 {
			t.Errorf("Parse(%q) = %#v, %v; want empty map", data, got, err)
		}
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"root sequence", "- a\n", "root value must be a mapping"},
		{"root scalar", "hello\n", "root value must be a mapping"},
		{"multiple documents", "a: 1\n---\nb: 2\n", "multiple documents are not supported"},
		{"second document marker", "---\n---\na: 1\n", "multiple documents are not supported"},
		{"content after end marker", "a: 1\n...\nb: 2\n", "multiple documents are not supported"},
		{"duplicate key", "a: 1\na: 2\n", `key "a" is defined more than once`},
		{"merge key", "base: &b {a: 1}\nchild:\n  <<: *b\n", `merge key "<<" is not supported`},
		{"complex key", "? [a, b]\n: c\n", "complex mapping keys are not supported"},
		{"tab indentation", "a:\n\tb: 1\n", "tabs are not allowed in indentation"},
		{"block scalar", "a: |\n  text\n", "block scalars are not supported"},
		{"tag", "a: !!str 1\n", "tags are not supported"},
		{"unterminated flow", "a: [1\n", "unterminated flow sequence"},
		{"unterminated quote", "a: \"open\n", "unterminated quoted scalar"},
		{"unknown alias", "a: *missing\n", `unknown alias "missing"`},
		{"bad escape", "a: \"\\q\"\n", "unknown escape"},
		{"empty key", "a: 1\n: 2\n", "empty mapping key"},
		{"unexpected indentation", "a: 1\n  b: 2\n", "unexpected indentation"},
		{"expected mapping entry", "a: 1\n- b\n", "expected mapping entry"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := yaml.Parse([]byte(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Parse(%q) error = %v, want containing %q", tc.data, err, tc.want)
			}
		})
	}
}
