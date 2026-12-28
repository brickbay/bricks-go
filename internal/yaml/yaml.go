package yaml

import (
	"fmt"
	"strconv"
	"strings"
)

// Parse parses a documented YAML subset into a nested tree with no
// third-party dependency. The subset covers block mappings, block sequences,
// single-line flow mappings and sequences, plain scalars, single- and
// double-quoted scalars, comments, anchors, aliases, and leading "---" or
// trailing "..." document markers. Scalars keep their text as written, null
// values become nil, mappings become map[string]any, and sequences become
// []any. An empty or comment-only document yields an empty tree. Duplicate
// keys are errors.
func Parse(data []byte) (map[string]any, error) {
	lines, err := scanLines(string(data))
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return map[string]any{}, nil
	}
	p := &parser{lines: lines, anchors: make(map[string]*treeNode)}
	root, err := p.parseRoot()
	if err != nil {
		return nil, err
	}
	if root == nil || root.kind == kindNull {
		return map[string]any{}, nil
	}
	if root.kind != kindMapping {
		return nil, fmt.Errorf("yaml: root value must be a mapping")
	}
	return nodeToTree(root)
}

func nodeToTree(n *treeNode) (map[string]any, error) {
	tree := make(map[string]any, len(n.entries))
	for _, entry := range n.entries {
		if _, exists := tree[entry.key]; exists {
			return nil, fmt.Errorf("yaml: key %q is defined more than once", entry.key)
		}
		value, err := nodeToValue(entry.value)
		if err != nil {
			return nil, err
		}
		tree[entry.key] = value
	}
	return tree, nil
}

func nodeToValue(n *treeNode) (any, error) {
	switch n.kind {
	case kindNull:
		return nil, nil
	case kindScalar:
		return n.scalar, nil
	case kindSequence:
		items := make([]any, 0, len(n.items))
		for _, item := range n.items {
			v, err := nodeToValue(item)
			if err != nil {
				return nil, err
			}
			items = append(items, v)
		}
		return items, nil
	default:
		return nodeToTree(n)
	}
}

type line struct {
	num    int
	indent int
	text   string
}

type kind int

const (
	kindNull kind = iota
	kindScalar
	kindMapping
	kindSequence
)

type treeNode struct {
	kind    kind
	scalar  string
	entries []entry
	items   []*treeNode
}

type entry struct {
	key   string
	value *treeNode
}

type parser struct {
	lines   []line
	pos     int
	anchors map[string]*treeNode
}

func scanLines(input string) ([]line, error) {
	rawLines := strings.Split(input, "\n")
	var lines []line
	seenStart := false
	seenContent := false
	ended := false
	for i, raw := range rawLines {
		num := i + 1
		raw = strings.TrimSuffix(raw, "\r")
		indent := 0
		for indent < len(raw) && (raw[indent] == ' ' || raw[indent] == '\t') {
			if raw[indent] == '\t' {
				return nil, fmt.Errorf("yaml: line %d: tabs are not allowed in indentation", num)
			}
			indent++
		}
		rest := strings.TrimRight(stripYAMLComment(raw[indent:]), " \t")
		if rest == "" {
			continue
		}
		if ended {
			return nil, fmt.Errorf("yaml: multiple documents are not supported")
		}
		if indent == 0 && rest == "---" {
			if seenStart || seenContent {
				return nil, fmt.Errorf("yaml: multiple documents are not supported")
			}
			seenStart = true
			continue
		}
		if indent == 0 && rest == "..." {
			ended = true
			continue
		}
		if rest == "---" || rest == "..." {
			return nil, fmt.Errorf("yaml: line %d: unexpected document marker", num)
		}
		seenContent = true
		lines = append(lines, line{num: num, indent: indent, text: rest})
	}
	return lines, nil
}

func stripYAMLComment(s string) string {
	var quote byte
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote == '"' {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				quote = 0
			}
			continue
		}
		if quote == '\'' {
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[', '{':
			depth++
		case ']', '}':
			if depth > 0 {
				depth--
			}
		case '#':
			if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
				return s[:i]
			}
		}
	}
	return s
}

func (p *parser) parseRoot() (*treeNode, error) {
	line := p.lines[0]
	if line.indent != 0 {
		return nil, fmt.Errorf("yaml: line %d: unexpected indentation", line.num)
	}
	if isComplexKey(line.text) {
		return nil, fmt.Errorf("yaml: line %d: complex mapping keys are not supported", line.num)
	}
	var node *treeNode
	var err error
	switch {
	case isSequenceLine(line.text):
		node, err = p.parseBlockSequence(0)
	case kindMappingLine(line.text):
		node, err = p.parseBlockMapping(0)
	default:
		node, err = p.parseBlockScalarRoot(line)
	}
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.lines) {
		return nil, fmt.Errorf("yaml: line %d: unexpected content", p.lines[p.pos].num)
	}
	return node, nil
}

func (p *parser) parseBlockScalarRoot(line line) (*treeNode, error) {
	p.pos++
	return p.parseValue(line.text, line.indent, line.num)
}

func (p *parser) parseBlockMapping(indent int) (*treeNode, error) {
	node := &treeNode{kind: kindMapping}
	for p.pos < len(p.lines) {
		line := p.lines[p.pos]
		if line.indent < indent {
			break
		}
		if line.indent > indent {
			return nil, fmt.Errorf("yaml: line %d: unexpected indentation", line.num)
		}
		if isSequenceLine(line.text) {
			return nil, fmt.Errorf("yaml: line %d: expected mapping entry", line.num)
		}
		if isComplexKey(line.text) {
			return nil, fmt.Errorf("yaml: line %d: complex mapping keys are not supported", line.num)
		}
		rawKey, rawValue, ok := splitYAMLMapping(line.text)
		if !ok {
			return nil, fmt.Errorf("yaml: line %d: expected \"key: value\"", line.num)
		}
		if rawKey == "<<" {
			return nil, fmt.Errorf("yaml: merge key %q is not supported", "<<")
		}
		key, err := parseKey(rawKey, line.num)
		if err != nil {
			return nil, err
		}
		if key == "" {
			return nil, fmt.Errorf("yaml: line %d: empty mapping key", line.num)
		}
		p.pos++
		value, err := p.parseValue(rawValue, indent, line.num)
		if err != nil {
			return nil, err
		}
		node.entries = append(node.entries, entry{key: key, value: value})
	}
	return node, nil
}

func (p *parser) parseBlockSequence(indent int) (*treeNode, error) {
	node := &treeNode{kind: kindSequence}
	for p.pos < len(p.lines) {
		line := p.lines[p.pos]
		if line.indent < indent {
			break
		}
		if line.indent > indent {
			return nil, fmt.Errorf("yaml: line %d: unexpected indentation", line.num)
		}
		if !isSequenceLine(line.text) {
			return nil, fmt.Errorf("yaml: line %d: expected sequence item", line.num)
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line.text, "-"))
		p.pos++
		item, err := p.parseSequenceItem(raw, line, indent)
		if err != nil {
			return nil, err
		}
		node.items = append(node.items, item)
	}
	return node, nil
}

func (p *parser) parseSequenceItem(raw string, line line, indent int) (*treeNode, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return p.parseNestedOrNull(indent, line.num)
	}
	if strings.HasPrefix(raw, "&") {
		name, rest, err := splitAnchor(raw, line.num)
		if err != nil {
			return nil, err
		}
		var node *treeNode
		if rest == "" {
			node, err = p.parseNestedOrNull(indent, line.num)
		} else {
			node, err = p.parseSequenceItem(rest, line, indent)
		}
		if err != nil {
			return nil, err
		}
		p.anchors[name] = node
		return node, nil
	}
	if raw[0] != '{' && raw[0] != '[' && raw[0] != '"' && raw[0] != '\'' && raw[0] != '*' && raw[0] != '|' && raw[0] != '>' && raw[0] != '!' {
		if rawKey, rawValue, ok := splitYAMLMapping(raw); ok {
			if rawKey == "<<" {
				return nil, fmt.Errorf("yaml: merge key %q is not supported", "<<")
			}
			key, err := parseKey(rawKey, line.num)
			if err != nil {
				return nil, err
			}
			value, err := p.parseValue(rawValue, indent, line.num)
			if err != nil {
				return nil, err
			}
			return &treeNode{kind: kindMapping, entries: []entry{{key: key, value: value}}}, nil
		}
	}
	return p.parseInlineValue(raw, line.num)
}

func (p *parser) parseValue(raw string, parentIndent, lineNum int) (*treeNode, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return p.parseNestedOrNull(parentIndent, lineNum)
	}
	anchor := ""
	if strings.HasPrefix(raw, "&") {
		name, rest, err := splitAnchor(raw, lineNum)
		if err != nil {
			return nil, err
		}
		anchor = name
		raw = rest
		if raw == "" {
			node, err := p.parseNestedOrNull(parentIndent, lineNum)
			if err != nil {
				return nil, err
			}
			p.anchors[anchor] = node
			return node, nil
		}
	}
	node, err := p.parseInlineValue(raw, lineNum)
	if err != nil {
		return nil, err
	}
	if anchor != "" {
		p.anchors[anchor] = node
	}
	return node, nil
}

func (p *parser) parseNestedOrNull(parentIndent, lineNum int) (*treeNode, error) {
	if p.pos >= len(p.lines) || p.lines[p.pos].indent <= parentIndent {
		return &treeNode{kind: kindNull}, nil
	}
	next := p.lines[p.pos]
	if isSequenceLine(next.text) {
		return p.parseBlockSequence(next.indent)
	}
	if isComplexKey(next.text) {
		return nil, fmt.Errorf("yaml: line %d: complex mapping keys are not supported", next.num)
	}
	if kindMappingLine(next.text) {
		return p.parseBlockMapping(next.indent)
	}
	p.pos++
	return p.parseValue(next.text, next.indent, next.num)
}

func (p *parser) parseInlineValue(raw string, lineNum int) (*treeNode, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return &treeNode{kind: kindNull}, nil
	}
	switch raw[0] {
	case '[', '{':
		f := &flowParser{s: raw, p: p, lineNum: lineNum}
		node, err := f.parseValue()
		if err != nil {
			return nil, err
		}
		f.skipSpaces()
		if f.pos < len(f.s) {
			return nil, fmt.Errorf("yaml: line %d: unexpected text after flow value", lineNum)
		}
		return node, nil
	case '"', '\'':
		text, rest, err := parseQuoted(raw, lineNum)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(rest) != "" {
			return nil, fmt.Errorf("yaml: line %d: unexpected text after quoted value", lineNum)
		}
		return &treeNode{kind: kindScalar, scalar: text}, nil
	case '*':
		name, err := parseAliasName(raw, lineNum)
		if err != nil {
			return nil, err
		}
		target, ok := p.anchors[name]
		if !ok {
			return nil, fmt.Errorf("yaml: line %d: unknown alias %q", lineNum, name)
		}
		return target, nil
	case '|', '>':
		return nil, fmt.Errorf("yaml: line %d: block scalars are not supported", lineNum)
	case '!':
		return nil, fmt.Errorf("yaml: line %d: tags are not supported", lineNum)
	case '&':
		name, rest, err := splitAnchor(raw, lineNum)
		if err != nil {
			return nil, err
		}
		var node *treeNode
		if rest == "" {
			node = &treeNode{kind: kindNull}
		} else {
			node, err = p.parseInlineValue(rest, lineNum)
			if err != nil {
				return nil, err
			}
		}
		p.anchors[name] = node
		return node, nil
	}
	if isNullValue(raw) {
		return &treeNode{kind: kindNull}, nil
	}
	return &treeNode{kind: kindScalar, scalar: raw}, nil
}

type flowParser struct {
	s       string
	pos     int
	p       *parser
	lineNum int
}

func (f *flowParser) skipSpaces() {
	for f.pos < len(f.s) && (f.s[f.pos] == ' ' || f.s[f.pos] == '\t') {
		f.pos++
	}
}

func (f *flowParser) parseValue() (*treeNode, error) {
	f.skipSpaces()
	if f.pos >= len(f.s) {
		return nil, fmt.Errorf("yaml: line %d: unexpected end of flow value", f.lineNum)
	}
	switch f.s[f.pos] {
	case '[':
		return f.parseSequence()
	case '{':
		return f.parseMapping()
	case '"', '\'':
		text, rest, err := parseQuoted(f.s[f.pos:], f.lineNum)
		if err != nil {
			return nil, err
		}
		f.pos += len(f.s[f.pos:]) - len(rest)
		return &treeNode{kind: kindScalar, scalar: text}, nil
	case '*':
		start := f.pos
		f.pos++
		for f.pos < len(f.s) && !strings.ContainsRune(",]} \t", rune(f.s[f.pos])) {
			f.pos++
		}
		name := f.s[start+1 : f.pos]
		if name == "" {
			return nil, fmt.Errorf("yaml: line %d: invalid alias", f.lineNum)
		}
		target, ok := f.p.anchors[name]
		if !ok {
			return nil, fmt.Errorf("yaml: line %d: unknown alias %q", f.lineNum, name)
		}
		return target, nil
	case '&':
		rest := f.s[f.pos:]
		name, remaining, err := splitAnchor(rest, f.lineNum)
		if err != nil {
			return nil, err
		}
		f.pos += len(rest) - len(remaining)
		if strings.TrimSpace(remaining) == "" || strings.HasPrefix(strings.TrimSpace(remaining), ",") ||
			strings.HasPrefix(strings.TrimSpace(remaining), "]") || strings.HasPrefix(strings.TrimSpace(remaining), "}") {
			node := &treeNode{kind: kindNull}
			f.p.anchors[name] = node
			return node, nil
		}
		node, err := f.parseValue()
		if err != nil {
			return nil, err
		}
		f.p.anchors[name] = node
		return node, nil
	case '|', '>':
		return nil, fmt.Errorf("yaml: line %d: block scalars are not supported", f.lineNum)
	case '!':
		return nil, fmt.Errorf("yaml: line %d: tags are not supported", f.lineNum)
	}
	start := f.pos
	for f.pos < len(f.s) && !strings.ContainsRune(",]}", rune(f.s[f.pos])) {
		f.pos++
	}
	text := strings.TrimSpace(f.s[start:f.pos])
	if text == "" || isNullValue(text) {
		return &treeNode{kind: kindNull}, nil
	}
	return &treeNode{kind: kindScalar, scalar: text}, nil
}

func (f *flowParser) parseSequence() (*treeNode, error) {
	f.pos++
	node := &treeNode{kind: kindSequence}
	for {
		f.skipSpaces()
		if f.pos >= len(f.s) {
			return nil, fmt.Errorf("yaml: line %d: unterminated flow sequence", f.lineNum)
		}
		if f.s[f.pos] == ']' {
			f.pos++
			return node, nil
		}
		item, err := f.parseValue()
		if err != nil {
			return nil, err
		}
		node.items = append(node.items, item)
		f.skipSpaces()
		if f.pos >= len(f.s) {
			return nil, fmt.Errorf("yaml: line %d: unterminated flow sequence", f.lineNum)
		}
		switch f.s[f.pos] {
		case ',':
			f.pos++
		case ']':
			f.pos++
			return node, nil
		default:
			return nil, fmt.Errorf("yaml: line %d: expected \",\" or \"]\" in flow sequence", f.lineNum)
		}
	}
}

func (f *flowParser) parseMapping() (*treeNode, error) {
	f.pos++
	node := &treeNode{kind: kindMapping}
	for {
		f.skipSpaces()
		if f.pos >= len(f.s) {
			return nil, fmt.Errorf("yaml: line %d: unterminated flow mapping", f.lineNum)
		}
		if f.s[f.pos] == '}' {
			f.pos++
			return node, nil
		}
		key, err := f.parseKey()
		if err != nil {
			return nil, err
		}
		if key == "<<" {
			return nil, fmt.Errorf("yaml: merge key %q is not supported", "<<")
		}
		f.skipSpaces()
		if f.pos >= len(f.s) || f.s[f.pos] != ':' {
			return nil, fmt.Errorf("yaml: line %d: expected \":\" in flow mapping", f.lineNum)
		}
		f.pos++
		f.skipSpaces()
		var value *treeNode
		if f.pos < len(f.s) && (f.s[f.pos] == ',' || f.s[f.pos] == '}') {
			value = &treeNode{kind: kindNull}
		} else {
			value, err = f.parseValue()
			if err != nil {
				return nil, err
			}
		}
		node.entries = append(node.entries, entry{key: key, value: value})
		f.skipSpaces()
		if f.pos >= len(f.s) {
			return nil, fmt.Errorf("yaml: line %d: unterminated flow mapping", f.lineNum)
		}
		switch f.s[f.pos] {
		case ',':
			f.pos++
		case '}':
			f.pos++
			return node, nil
		default:
			return nil, fmt.Errorf("yaml: line %d: expected \",\" or \"}\" in flow mapping", f.lineNum)
		}
	}
}

func (f *flowParser) parseKey() (string, error) {
	f.skipSpaces()
	if f.pos >= len(f.s) {
		return "", fmt.Errorf("yaml: line %d: unexpected end of flow mapping", f.lineNum)
	}
	if f.s[f.pos] == '"' || f.s[f.pos] == '\'' {
		text, rest, err := parseQuoted(f.s[f.pos:], f.lineNum)
		if err != nil {
			return "", err
		}
		f.pos += len(f.s[f.pos:]) - len(rest)
		return text, nil
	}
	start := f.pos
	for f.pos < len(f.s) && f.s[f.pos] != ':' {
		if f.s[f.pos] == ',' || f.s[f.pos] == '}' || f.s[f.pos] == ']' || f.s[f.pos] == '[' || f.s[f.pos] == '{' {
			return "", fmt.Errorf("yaml: line %d: expected \":\" in flow mapping", f.lineNum)
		}
		f.pos++
	}
	key := strings.TrimSpace(f.s[start:f.pos])
	if key == "" {
		return "", fmt.Errorf("yaml: line %d: empty mapping key", f.lineNum)
	}
	return key, nil
}

func splitYAMLMapping(s string) (string, string, bool) {
	var quote byte
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote == '"' {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				quote = 0
			}
			continue
		}
		if quote == '\'' {
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[', '{':
			depth++
		case ']', '}':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 && (i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t') {
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return "", "", false
}

func kindMappingLine(s string) bool {
	_, _, ok := splitYAMLMapping(s)
	return ok
}

func isSequenceLine(s string) bool {
	return s == "-" || strings.HasPrefix(s, "- ")
}

func isComplexKey(s string) bool {
	return s == "?" || strings.HasPrefix(s, "? ") || strings.HasPrefix(s, "?\t")
}

func parseKey(raw string, lineNum int) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	switch raw[0] {
	case '"', '\'':
		text, rest, err := parseQuoted(raw, lineNum)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(rest) != "" {
			return "", fmt.Errorf("yaml: line %d: unexpected text after quoted key", lineNum)
		}
		return text, nil
	case '[', '{', '?':
		return "", fmt.Errorf("yaml: line %d: complex mapping keys are not supported", lineNum)
	case '&', '*':
		return "", fmt.Errorf("yaml: line %d: anchors on mapping keys are not supported", lineNum)
	}
	return raw, nil
}

func parseQuoted(s string, lineNum int) (string, string, error) {
	if s == "" {
		return "", "", fmt.Errorf("yaml: line %d: empty quoted scalar", lineNum)
	}
	quote := s[0]
	if quote == '\'' {
		var b strings.Builder
		for i := 1; i < len(s); i++ {
			if s[i] == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					b.WriteByte('\'')
					i++
					continue
				}
				return b.String(), s[i+1:], nil
			}
			b.WriteByte(s[i])
		}
		return "", "", fmt.Errorf("yaml: line %d: unterminated quoted scalar", lineNum)
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			return b.String(), s[i+1:], nil
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			return "", "", fmt.Errorf("yaml: line %d: unterminated quoted scalar", lineNum)
		}
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case '/':
			b.WriteByte('/')
		case '0':
			b.WriteByte(0)
		case 'a':
			b.WriteByte('\a')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case 'e':
			b.WriteByte(0x1b)
		case 'x':
			val, next, err := parseHex(s, i+1, 2, lineNum)
			if err != nil {
				return "", "", err
			}
			b.WriteRune(val)
			i = next - 1
		case 'u':
			val, next, err := parseHex(s, i+1, 4, lineNum)
			if err != nil {
				return "", "", err
			}
			b.WriteRune(val)
			i = next - 1
		case 'U':
			val, next, err := parseHex(s, i+1, 8, lineNum)
			if err != nil {
				return "", "", err
			}
			b.WriteRune(val)
			i = next - 1
		default:
			return "", "", fmt.Errorf("yaml: line %d: unknown escape \\%c", lineNum, s[i])
		}
	}
	return "", "", fmt.Errorf("yaml: line %d: unterminated quoted scalar", lineNum)
}

func parseHex(s string, start, digits, lineNum int) (rune, int, error) {
	if start+digits > len(s) {
		return 0, 0, fmt.Errorf("yaml: line %d: incomplete hex escape", lineNum)
	}
	v, err := strconv.ParseUint(s[start:start+digits], 16, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("yaml: line %d: invalid hex escape", lineNum)
	}
	return rune(v), start + digits, nil
}

func splitAnchor(raw string, lineNum int) (string, string, error) {
	if !strings.HasPrefix(raw, "&") {
		return "", "", fmt.Errorf("yaml: line %d: expected anchor", lineNum)
	}
	end := 1
	for end < len(raw) && !strings.ContainsRune(" \t,]}", rune(raw[end])) {
		end++
	}
	name := raw[1:end]
	if name == "" {
		return "", "", fmt.Errorf("yaml: line %d: empty anchor name", lineNum)
	}
	return name, strings.TrimSpace(raw[end:]), nil
}

func parseAliasName(raw string, lineNum int) (string, error) {
	name := strings.TrimSpace(strings.TrimPrefix(raw, "*"))
	if name == "" || strings.ContainsAny(name, " \t") {
		return "", fmt.Errorf("yaml: line %d: invalid alias", lineNum)
	}
	return name, nil
}

func isNullValue(s string) bool {
	switch s {
	case "~", "null", "Null", "NULL":
		return true
	}
	return false
}
