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

func parse(app *App, argv []string) (*Args, parseAction, error) {
	args := &Args{
		defs:     make(map[string]Flag, len(app.Flags)),
		values:   make(map[string]any, len(app.Flags)),
		provided: make(map[string]bool, len(app.Flags)),
	}
	shorts := make(map[string]Flag, len(app.Flags))
	for _, f := range app.Flags {
		args.defs[f.name] = f
		if f.short != "" {
			shorts[f.short] = f
		}
		v, err := f.parseDefault()
		if err != nil {
			return nil, actionRun, err
		}
		args.values[f.name] = v
	}

	for i := 0; i < len(argv); i++ {
		token := argv[i]
		if token == "--" {
			args.positional = append(args.positional, argv[i+1:]...)
			break
		}
		if token == "-" || !strings.HasPrefix(token, "-") {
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
					return nil, actionRun, fmt.Errorf("flag --help does not take a value")
				}
				return args, actionHelp, nil
			}
			if name == "version" && app.Version != "" {
				if hasValue {
					return nil, actionRun, fmt.Errorf("flag --version does not take a value")
				}
				return args, actionVersion, nil
			}

			f, ok := args.defs[name]
			if !ok {
				return nil, actionRun, fmt.Errorf("unknown flag --%s", name)
			}
			if !f.takesValue() {
				if !hasValue {
					value = "true"
				}
			} else if !hasValue {
				if i+1 >= len(argv) {
					return nil, actionRun, fmt.Errorf("flag needs an argument: --%s", name)
				}
				i++
				value = argv[i]
			}
			if err := args.set(f, value); err != nil {
				return nil, actionRun, err
			}
			continue
		}

		body := token[1:]
		for j := 0; j < len(body); j++ {
			ch := string(body[j])
			if ch == "h" {
				return args, actionHelp, nil
			}
			f, ok := shorts[ch]
			if !ok {
				return nil, actionRun, fmt.Errorf("unknown flag -%s", ch)
			}
			if !f.takesValue() {
				if j+1 < len(body) && body[j+1] == '=' {
					if err := args.set(f, body[j+2:]); err != nil {
						return nil, actionRun, err
					}
					break
				}
				if err := args.set(f, "true"); err != nil {
					return nil, actionRun, err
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
					return nil, actionRun, fmt.Errorf("flag needs an argument: -%s", ch)
				}
				i++
				value = argv[i]
			}
			if err := args.set(f, value); err != nil {
				return nil, actionRun, err
			}
			break
		}
	}

	return args, actionRun, nil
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
