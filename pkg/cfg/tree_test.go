package cfg_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/cfg"
)

func TestTreeFlatten(t *testing.T) {
	values := map[string]any{
		"server": map[string]any{
			"port": 8080,
			"tags": []any{"a", "b"},
		},
		"debug":   true,
		"ratio":   1.5,
		"count":   uint(3),
		"empty":   []any{},
		"mixed":   []any{1, true, "x", nil},
		"when":    time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		"wait":    1500 * time.Millisecond,
		"nothing": nil,
	}
	layer, err := cfg.Tree("file", values)
	if err != nil {
		t.Fatalf("Tree() error = %v", err)
	}
	if layer.Name != "file" {
		t.Errorf("Name = %q, want file", layer.Name)
	}
	want := map[string]string{
		"server.port": "8080",
		"server.tags": "a,b",
		"debug":       "true",
		"ratio":       "1.5",
		"count":       "3",
		"empty":       "",
		"mixed":       "1,true,x,",
		"when":        "2026-01-02T03:04:05Z",
		"wait":        "1.5s",
	}
	if !reflect.DeepEqual(layer.Values, want) {
		t.Errorf("Tree() = %v, want %v", layer.Values, want)
	}
}

func TestTreeTypedSlicesAndStringsKept(t *testing.T) {
	layer, err := cfg.Tree("file", map[string]any{
		"ports": []int{80, 443},
		"names": []string{"a", "b"},
		"text":  "keep,comma",
	})
	if err != nil {
		t.Fatalf("Tree() error = %v", err)
	}
	want := map[string]string{
		"ports": "80,443",
		"names": "a,b",
		"text":  "keep,comma",
	}
	if !reflect.DeepEqual(layer.Values, want) {
		t.Errorf("Tree() = %v, want %v", layer.Values, want)
	}
}

func TestTreeErrors(t *testing.T) {
	cases := []struct {
		name   string
		layer  string
		values map[string]any
		want   string
	}{
		{"empty layer name", "", map[string]any{"a": "1"}, "layer name must not be empty"},
		{"collision flat", "file", map[string]any{"a.b": "1", "a": map[string]any{"b": "2"}}, `key "a.b" is defined more than once`},
		{"collision prefix", "file", map[string]any{"a": map[string]any{"b": "1"}, "a.b.c": "2"}, `key "a.b" is defined more than once`},
		{"array of maps", "file", map[string]any{"items": []any{map[string]any{"a": 1}}}, `key "items": arrays must contain only scalars`},
		{"nested array", "file", map[string]any{"items": []any{[]any{1}}}, `key "items": arrays must contain only scalars`},
		{"unsupported type", "file", map[string]any{"ch": make(chan int)}, `key "ch": unsupported value type`},
		{"typed array of maps", "file", map[string]any{"items": []map[string]any{{"a": 1}}}, `key "items": arrays must contain only scalars`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cfg.Tree(tc.layer, tc.values)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Tree() error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestTreeNilValues(t *testing.T) {
	layer, err := cfg.Tree("defaults", nil)
	if err != nil {
		t.Fatalf("Tree() error = %v", err)
	}
	if layer.Name != "defaults" || layer.Values == nil || len(layer.Values) != 0 {
		t.Errorf("Tree(nil) = %+v, want empty defaults layer", layer)
	}
}

func TestParseYAML(t *testing.T) {
	data := []byte(`server:
  port: 8080
  ratio: 1.50
  debug: true
  text: "hello\nworld"
  when: 2026-01-02T03:04:05Z
  none: null
tags: [a, b]
empty_list: []
anchors:
  base: &base value
  copy: *base
1: numeric-key
`)
	got, err := cfg.ParseYAML(data)
	if err != nil {
		t.Fatalf("ParseYAML() error = %v", err)
	}
	want := map[string]string{
		"server.port":  "8080",
		"server.ratio": "1.50",
		"server.debug": "true",
		"server.text":  "hello\nworld",
		"server.when":  "2026-01-02T03:04:05Z",
		"tags":         "a,b",
		"empty_list":   "",
		"anchors.base": "value",
		"anchors.copy": "value",
		"1":            "numeric-key",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseYAML() = %#v, want %#v", got, want)
	}
}

func TestParseYAMLEmpty(t *testing.T) {
	for _, data := range []string{"", "# only a comment\n", "---\n"} {
		got, err := cfg.ParseYAML([]byte(data))
		if err != nil || len(got) != 0 {
			t.Errorf("ParseYAML(%q) = %v, %v; want empty map", data, got, err)
		}
	}
}

func TestParseYAMLErrors(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"root sequence", "- a\n- b\n", "root value must be a mapping"},
		{"root scalar", "hello\n", "root value must be a mapping"},
		{"multiple documents", "a: 1\n---\nb: 2\n", "multiple documents are not supported"},
		{"invalid yaml", "a: [1\n", "cfg: yaml:"},
		{"merge key", "base: &b {a: 1}\nchild:\n  <<: *b\n", `merge key "<<" is not supported`},
		{"complex key", "? [a, b]\n: c\n", "complex mapping keys are not supported"},
		{"flat collision", "server.port: 1\nserver:\n  port: 2\n", `key "server.port" is defined more than once`},
		{"duplicate key", "a: 1\na: 2\n", `key "a" is defined more than once`},
		{"sequence of mappings", "items:\n  - a: 1\n", `key "items": sequences must contain only scalars`},
		{"nested sequence", "items:\n  - [a]\n", `key "items": sequences must contain only scalars`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cfg.ParseYAML([]byte(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ParseYAML() error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestLoadYAMLFile(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "app.yaml")
	if err := os.WriteFile(yamlPath, []byte("server:\n  port: 7000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := cfg.LoadYAMLFile(yamlPath)
	if err != nil || got["server.port"] != "7000" {
		t.Errorf("LoadYAMLFile() = %v, %v", got, err)
	}
	if _, err := cfg.LoadYAMLFile(filepath.Join(dir, "missing.yaml")); err == nil || !strings.Contains(err.Error(), "missing.yaml") {
		t.Errorf("LoadYAMLFile(missing) error = %v, want path", err)
	}
}

func TestParseYAMLSubsetFeatures(t *testing.T) {
	data := []byte(`---
# block and flow values
server: {host: 0.0.0.0, port: 9000}
name: 'it''s # not a comment' # trailing comment
escaped: "line\nnext\tquote\"slash\\hex\x41uni\u00e9"
tags:
  - web
  - api
nested:
  list: [1, true, "x", null]
  empty: {}
...
`)
	got, err := cfg.ParseYAML(data)
	if err != nil {
		t.Fatalf("ParseYAML() error = %v", err)
	}
	want := map[string]string{
		"server.host": "0.0.0.0",
		"server.port": "9000",
		"name":        "it's # not a comment",
		"escaped":     "line\nnext\tquote\"slash\\hexAuni\u00e9",
		"tags":        "web,api",
		"nested.list": "1,true,x,",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseYAML() = %#v, want %#v", got, want)
	}
}

func TestParseYAMLFlowRootAndAnchors(t *testing.T) {
	got, err := cfg.ParseYAML([]byte(`{base: &base value, copy: *base, list: [*base, b]}`))
	if err != nil {
		t.Fatalf("ParseYAML() error = %v", err)
	}
	want := map[string]string{"base": "value", "copy": "value", "list": "value,b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseYAML() = %#v, want %#v", got, want)
	}

	got, err = cfg.ParseYAML([]byte("base: &b\n  port: 8080\ncopy: *b\n"))
	if err != nil {
		t.Fatalf("ParseYAML() error = %v", err)
	}
	want = map[string]string{"base.port": "8080", "copy.port": "8080"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseYAML() = %#v, want %#v", got, want)
	}
}

func TestParseYAMLSubsetErrors(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"tab indentation", "a:\n\tb: 1\n", "tabs are not allowed in indentation"},
		{"block scalar", "a: |\n  text\n", "block scalars are not supported"},
		{"folded scalar", "a: >\n  text\n", "block scalars are not supported"},
		{"tag", "a: !!str 1\n", "tags are not supported"},
		{"unterminated quote", "a: \"open\n", "unterminated quoted scalar"},
		{"unterminated single quote", "a: 'open\n", "unterminated quoted scalar"},
		{"text after quote", "a: \"x\" y\n", "unexpected text after quoted value"},
		{"unterminated flow map", "a: {b: 1\n", "unterminated flow mapping"},
		{"multiline flow", "a: [1,\n  2]\n", "unterminated flow sequence"},
		{"unknown alias", "a: *missing\n", `unknown alias "missing"`},
		{"bad escape", "a: \"\\q\"\n", "unknown escape"},
		{"empty key", "a: 1\n: 2\n", "empty mapping key"},
		{"content after end marker", "a: 1\n...\nb: 2\n", "multiple documents are not supported"},
		{"leading second doc marker", "---\n---\na: 1\n", "multiple documents are not supported"},
		{"unexpected dedent sibling", "a:\n  b: 1\n c: 2\n", "unexpected indentation"},
		{"sequence item in mapping", "a: 1\n- b\n", "expected mapping entry"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cfg.ParseYAML([]byte(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ParseYAML(%q) error = %v, want containing %q", tc.data, err, tc.want)
			}
		})
	}
}

func TestParseYAMLBlankAndNullValues(t *testing.T) {
	got, err := cfg.ParseYAML([]byte("a:\nb: ~\nc: null\nd: \"\"\ne:\n  f: 1\n"))
	if err != nil {
		t.Fatalf("ParseYAML() error = %v", err)
	}
	want := map[string]string{"d": "", "e.f": "1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseYAML() = %#v, want %#v", got, want)
	}
}
