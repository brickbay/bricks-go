package cfg

import (
	"fmt"
	"strings"
)

// ParseEnvFile parses dotenv-style KEY=VALUE lines into a flat map. Blank
// lines and lines whose first non-space character is "#" are skipped, and an
// optional leading "export " is allowed. Single-quoted values are literal;
// double-quoted values decode newline, tab, quote, and backslash escapes.
// Unquoted values drop a trailing comment that starts with whitespace followed
// by "#". Keys are kept as written and a later duplicate key wins.
func ParseEnvFile(data []byte) (map[string]string, error) {
	out := make(map[string]string)
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		lineNo := i + 1
		line = strings.TrimSuffix(line, "\r")
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		rawKey, rawValue, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("cfg: env file line %d: missing \"=\"", lineNo)
		}
		key := strings.TrimSpace(rawKey)
		if key == "" {
			return nil, fmt.Errorf("cfg: env file line %d: empty key", lineNo)
		}
		value, err := parseEnvValue(rawValue, lineNo)
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

func parseEnvValue(raw string, lineNo int) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if trimmed[0] == '\'' || trimmed[0] == '"' {
		quote := trimmed[0]
		var b strings.Builder
		closed := false
		for i := 1; i < len(trimmed); i++ {
			c := trimmed[i]
			if quote == '"' && c == '\\' && i+1 < len(trimmed) {
				i++
				switch trimmed[i] {
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				case '"':
					b.WriteByte('"')
				case '\\':
					b.WriteByte('\\')
				default:
					b.WriteByte('\\')
					b.WriteByte(trimmed[i])
				}
				continue
			}
			if c == quote {
				closed = true
				rest := strings.TrimSpace(trimmed[i+1:])
				if rest != "" && !strings.HasPrefix(rest, "#") {
					return "", fmt.Errorf("cfg: env file line %d: unexpected text after quoted value", lineNo)
				}
				break
			}
			b.WriteByte(c)
		}
		if !closed {
			return "", fmt.Errorf("cfg: env file line %d: unterminated quoted value", lineNo)
		}
		return b.String(), nil
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && i > 0 && (raw[i-1] == ' ' || raw[i-1] == '\t') {
			return strings.TrimSpace(raw[:i]), nil
		}
	}
	return trimmed, nil
}
