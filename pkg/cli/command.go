package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Command describes one subcommand. Set App.Commands to make an app a command
// tree. A command carries the same per-command fields as App (Summary,
// Operands, Flags, Inputs, Run) and may itself declare Commands, so nesting is
// unlimited.
//
// Flags are scoped to the node that declares them: a flag defined on a parent
// is accepted only before the child's command name, and a child never sees a
// parent's flags in its Args. Read parent values from the parent's Inputs
// struct, which is bound when the parent node is parsed.
type Command struct {
	// Name is the command word typed after its parent's path. Required, and
	// unique among siblings. The name "help" is reserved.
	Name string
	// Summary is a one-line description shown in the parent's commands list.
	Summary string
	// Operands is the placeholder for positional arguments in this command's
	// synopsis, such as "FILE..." or "NAME". Must be empty when Commands is
	// non-empty, because a command with children takes no operands.
	Operands string
	// Flags are the accepted flags in help order.
	Flags Flags
	// Inputs, when non-nil, must be a pointer to a struct whose exported
	// fields define flags. It replaces Flags and is populated before Run. If
	// the struct has a Validate() error method, it runs after binding and its
	// error is a usage error for this command.
	Inputs any
	// Commands are this command's own subcommands.
	Commands []Command
	// Hidden omits the command from its parent's commands list while still
	// accepting it on the command line.
	Hidden bool
	// Run handles one invocation of this command. A command with children may
	// leave it nil, which makes a bare invocation a usage error. Return nil on
	// success, a Usagef error for a usage error, or any other error for a
	// runtime error.
	Run func(ctx context.Context, a Args) error
}

// commandNode is one validated node of the command tree.
type commandNode struct {
	name     string
	path     []string
	summary  string
	operands string
	flags    Flags
	inputs   any
	binding  *structBinding
	commands []*commandNode
	version  string
	hidden   bool
	isRoot   bool
	run      func(ctx context.Context, a Args) error
}

func (node *commandNode) errorf(format string, args ...any) error {
	return fmt.Errorf("%s: %s", strings.Join(node.path, " "), fmt.Sprintf(format, args...))
}

func (node *commandNode) isBranch() bool {
	return len(node.commands) > 0
}

func (node *commandNode) lookup(name string) *commandNode {
	for _, child := range node.commands {
		if child.name == name {
			return child
		}
	}
	return nil
}

// buildTree validates the whole app before any token is parsed and returns the
// root node. Errors name the offending command path.
func (app *App) buildTree() (*commandNode, error) {
	if app.Name == "" {
		return nil, errors.New("name is required")
	}
	root := &commandNode{
		name:     app.Name,
		path:     []string{app.Name},
		summary:  app.Summary,
		operands: app.Operands,
		version:  app.Version,
		run:      app.Run,
		isRoot:   true,
	}
	if err := buildNode(root, app.Flags, app.Inputs, app.Commands); err != nil {
		return nil, err
	}
	return root, nil
}

func buildNode(node *commandNode, flags Flags, inputs any, commands []Command) error {
	if inputs != nil {
		if len(flags) > 0 {
			return node.errorf("set either Inputs or Flags, not both")
		}
		built, binding, err := buildInputFlags(inputs)
		if err != nil {
			return node.errorf("%v", err)
		}
		node.flags = built
		node.inputs = inputs
		node.binding = binding
	} else {
		node.flags = flags
	}

	if err := node.validateFlags(); err != nil {
		return err
	}

	if len(commands) > 0 {
		if node.operands != "" {
			return node.errorf("a branch command cannot declare operands")
		}
	} else if node.run == nil {
		if node.isRoot {
			return node.errorf("run handler is required")
		}
		return node.errorf("a leaf command requires a handler")
	}

	seen := make(map[string]bool, len(commands))
	for _, c := range commands {
		if c.Name == "" {
			return node.errorf("a command name is required")
		}
		child := &commandNode{
			name:     c.Name,
			path:     append(append([]string(nil), node.path...), c.Name),
			summary:  c.Summary,
			operands: c.Operands,
			commands: nil,
			hidden:   c.Hidden,
			run:      c.Run,
		}
		if err := validateCommandName(child, seen); err != nil {
			return err
		}
		seen[c.Name] = true
		if err := buildNode(child, c.Flags, c.Inputs, c.Commands); err != nil {
			return err
		}
		node.commands = append(node.commands, child)
	}
	return nil
}

func validateCommandName(node *commandNode, seen map[string]bool) error {
	if node.name == "help" {
		return node.errorf("command name %q is reserved", node.name)
	}
	if !flagNamePattern.MatchString(node.name) {
		return node.errorf("command name %q must start with a letter and contain only letters, digits, and hyphens", node.name)
	}
	if seen[node.name] {
		return node.errorf("command name %q is defined more than once", node.name)
	}
	return nil
}

func (node *commandNode) validateFlags() error {
	builtins := map[string]bool{"help": true}
	if node.version != "" {
		builtins["version"] = true
	}
	names := map[string]bool{}
	shorts := map[string]bool{"h": true}
	for _, f := range node.flags {
		if err := f.validate(); err != nil {
			return node.errorf("flag %q: %v", f.name, err)
		}
		if builtins[f.name] {
			return node.errorf("flag %q conflicts with a built-in flag", f.name)
		}
		if names[f.name] {
			return node.errorf("flag %q is defined more than once", f.name)
		}
		names[f.name] = true
		if f.short != "" {
			if shorts[f.short] {
				return node.errorf("short alias -%s is used more than once", f.short)
			}
			shorts[f.short] = true
		}
		if f.required && f.hasDefault {
			return node.errorf("flag %q: required flags cannot have a default", f.name)
		}
		value, err := f.parseDefault()
		if err != nil {
			return node.errorf("flag %q: invalid default %q: %v", f.name, f.def, err)
		}
		if f.hasDefault {
			if err := f.runValidators(value); err != nil {
				if f.kind == kindSecret {
					return node.errorf("flag %q: invalid default: %v", f.name, err)
				}
				return node.errorf("flag %q: invalid default %q: %v", f.name, f.def, err)
			}
		}
	}
	return nil
}

// checkNode validates one node's parsed arguments. The bool reports whether the
// error is a usage error for this node, as opposed to an app wiring error.
func checkNode(node *commandNode, args *Args) (bool, error) {
	for _, f := range node.flags {
		if f.required && !args.provided[f.name] {
			return true, fmt.Errorf("missing required flag --%s", f.name)
		}
	}
	for _, f := range node.flags {
		if !args.provided[f.name] {
			continue
		}
		if err := f.runValidators(args.values[f.name]); err != nil {
			return true, invalidFlagValueError(f, args.values[f.name], err)
		}
	}
	if node.binding != nil {
		if err := node.binding.bind(args); err != nil {
			return false, node.errorf("%v", err)
		}
		if validator, ok := node.inputs.(interface{ Validate() error }); ok {
			if err := validator.Validate(); err != nil {
				return true, err
			}
		}
	}
	return false, nil
}
