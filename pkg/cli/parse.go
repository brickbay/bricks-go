package cli

import (
	"fmt"
	"strings"
)

type parseAction int

const (
	actionRun parseAction = iota
	actionHelp
	actionVersion
)

// nodeParse is one node's parsed segment of argv. At a branch node, childName
// and rest carry the selected command and the tokens that belong to it; at a
// leaf node, positional holds every operand instead.
type nodeParse struct {
	args      *Args
	action    parseAction
	childName string
	hasChild  bool
	rest      []string
}

func parseNode(node *commandNode, argv []string) (*nodeParse, error) {
	result := &nodeParse{}
	args := &Args{
		defs:     make(map[string]Flag, len(node.flags)),
		values:   make(map[string]any, len(node.flags)),
		provided: make(map[string]bool, len(node.flags)),
		path:     append([]string(nil), node.path...),
	}
	shorts := make(map[string]Flag, len(node.flags))
	for _, f := range node.flags {
		args.defs[f.name] = f
		if f.short != "" {
			shorts[f.short] = f
		}
		v, err := f.parseDefault()
		if err != nil {
			return nil, err
		}
		args.values[f.name] = v
	}
	result.args = args
	branch := node.isBranch()

	for i := 0; i < len(argv); i++ {
		token := argv[i]
		if token == "--" {
			if branch {
				if i+1 < len(argv) {
					result.childName = argv[i+1]
					result.hasChild = true
					result.rest = argv[i+2:]
				}
				return result, nil
			}
			args.positional = append(args.positional, argv[i+1:]...)
			return result, nil
		}
		if token == "-" || !strings.HasPrefix(token, "-") {
			if branch {
				result.childName = token
				result.hasChild = true
				result.rest = argv[i+1:]
				return result, nil
			}
			args.positional = append(args.positional, token)
			continue
		}

		if strings.HasPrefix(token, "--") {
			name := token[2:]
			value := ""
			hasValue := false
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				value = name[eq+1:]
				name = name[:eq]
				hasValue = true
			}

			if name == "help" {
				if hasValue {
					return nil, fmt.Errorf("flag --help does not take a value")
				}
				result.action = actionHelp
				return result, nil
			}
			if name == "version" && node.version != "" {
				if hasValue {
					return nil, fmt.Errorf("flag --version does not take a value")
				}
				result.action = actionVersion
				return result, nil
			}

			f, ok := args.defs[name]
			if !ok {
				return nil, fmt.Errorf("unknown flag --%s", name)
			}
			if !f.takesValue() {
				if !hasValue {
					value = "true"
				}
			} else if !hasValue {
				if i+1 >= len(argv) {
					return nil, fmt.Errorf("flag needs an argument: --%s", name)
				}
				i++
				value = argv[i]
			}
			if err := args.set(f, value); err != nil {
				return nil, err
			}
			continue
		}

		body := token[1:]
		for j := 0; j < len(body); j++ {
			ch := string(body[j])
			if ch == "h" {
				result.action = actionHelp
				return result, nil
			}
			f, ok := shorts[ch]
			if !ok {
				return nil, fmt.Errorf("unknown flag -%s", ch)
			}
			if !f.takesValue() {
				if j+1 < len(body) && body[j+1] == '=' {
					if err := args.set(f, body[j+2:]); err != nil {
						return nil, err
					}
					break
				}
				if err := args.set(f, "true"); err != nil {
					return nil, err
				}
				continue
			}
			rest := body[j+1:]
			explicit := false
			if strings.HasPrefix(rest, "=") {
				rest = rest[1:]
				explicit = true
			}
			var value string
			if rest != "" || explicit {
				value = rest
			} else {
				if i+1 >= len(argv) {
					return nil, fmt.Errorf("flag needs an argument: -%s", ch)
				}
				i++
				value = argv[i]
			}
			if err := args.set(f, value); err != nil {
				return nil, err
			}
			break
		}
	}

	return result, nil
}

func (a *Args) set(f Flag, raw string) error {
	if f.kind == kindStringList {
		if !a.provided[f.name] {
			a.values[f.name] = []string{raw}
			a.provided[f.name] = true
			return nil
		}
		current := a.values[f.name].([]string)
		next := make([]string, len(current), len(current)+1)
		copy(next, current)
		a.values[f.name] = append(next, raw)
		return nil
	}
	value, err := f.parseArg(raw)
	if err != nil {
		return fmt.Errorf("invalid value %q for --%s: %v", raw, f.name, err)
	}
	a.values[f.name] = value
	a.provided[f.name] = true
	return nil
}
