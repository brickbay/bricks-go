package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
)

// Shell names a supported shell for generated completion scripts.
type Shell string

const (
	ShellBash Shell = "bash"
	ShellZsh  Shell = "zsh"
	ShellFish Shell = "fish"
)

// Candidate is one completion suggestion. Value is the token inserted into the
// command line; Description is optional help text shown by shells that support
// it.
type Candidate struct {
	Value       string
	Description string
}

// Complete returns completion candidates for words, which are the arguments
// after the program name up to the cursor. The last word is the partial token
// being completed; an empty words list completes the root with an empty prefix.
// It validates the app tree and never runs a handler or mutates the app.
func (app App) Complete(words []string) ([]Candidate, error) {
	root, err := app.buildTree()
	if err != nil {
		return nil, err
	}
	return completeTree(root, words), nil
}

// CompletionScript returns a shell script for Bash, Zsh, or Fish that calls the
// app's built-in "__complete" command and falls back to file completion when it
// returns no candidates. The app must set Completion.
func (app App) CompletionScript(shell Shell) (string, error) {
	if !app.Completion {
		return "", errors.New("completion is not enabled: set App.Completion")
	}
	if app.Name == "" {
		return "", errors.New("name is required")
	}
	name := shellQuote(app.Name)
	switch shell {
	case ShellBash:
		fn := completionFuncName("_", app.Name, "_completions")
		return fmt.Sprintf(`# bash completion for %s
%s() {
    local value
    COMPREPLY=()
    while IFS=$'\t' read -r value _; do
        [ -n "$value" ] || continue
        COMPREPLY+=("$value")
    done < <(%s __complete "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null)
}
complete -o default -F %s %s
`, app.Name, fn, name, fn, name), nil
	case ShellZsh:
		fn := completionFuncName("_", app.Name, "_completions")
		return fmt.Sprintf(`#compdef %s

%s() {
    local line
    local -a matches
    matches=()
    for line in "${(@f)$(%s __complete "${(@)words[2,CURRENT]}" 2>/dev/null)}"; do
        [ -n "$line" ] || continue
        matches+=("${line//$'\t'/:}")
    done
    if (( ${#matches} == 0 )); then
        _files
        return
    fi
    _describe 'completions' matches
}
compdef %s %s
`, app.Name, fn, name, fn, name), nil
	case ShellFish:
		fn := completionFuncName("__", app.Name, "_completions")
		return fmt.Sprintf(`# fish completion for %s
function %s
    set -l tokens (commandline -opc)
    set -e tokens[1]
    set -l current (commandline -ct)
    if test -n "$current"
        set -a tokens $current
    else
        set -a tokens ""
    end
    %s __complete $tokens 2>/dev/null
end
complete -c %s -a '(%s)'
`, app.Name, fn, name, name, fn), nil
	default:
		return "", fmt.Errorf("unsupported completion shell %q: want bash, zsh, or fish", shell)
	}
}

func completionFuncName(prefix, appName, suffix string) string {
	var b strings.Builder
	b.WriteString(prefix)
	for _, r := range appName {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	b.WriteString(suffix)
	return b.String()
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func completeTree(root *commandNode, words []string) []Candidate {
	if len(words) == 0 {
		words = []string{""}
	}
	partial := words[len(words)-1]
	committed := words[:len(words)-1]

	node := root
	present := map[string]bool{}
	flagParsing := true
	expectValue := false
	descend := func(child *commandNode) {
		node = child
		present = map[string]bool{}
		flagParsing = true
	}

	for i := 0; i < len(committed); i++ {
		token := committed[i]
		if token == "--" {
			flagParsing = false
			if node.isBranch() {
				if i+1 < len(committed) {
					child := node.lookup(committed[i+1])
					if child == nil {
						return nil
					}
					descend(child)
					i++
				}
			}
			continue
		}
		if !flagParsing {
			if node.isBranch() {
				child := node.lookup(token)
				if child == nil {
					return nil
				}
				descend(child)
			}
			continue
		}
		if token == "-" || !strings.HasPrefix(token, "-") {
			if node.isBranch() {
				child := node.lookup(token)
				if child == nil {
					return nil
				}
				descend(child)
			}
			continue
		}
		if strings.HasPrefix(token, "--") {
			name := token[2:]
			hasValue := false
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				name = name[:eq]
				hasValue = true
			}
			if name == "help" {
				present["help"] = true
				continue
			}
			if name == "version" && node.version != "" {
				present["version"] = true
				continue
			}
			f, ok := findLongFlag(node, name)
			if !ok {
				return nil
			}
			present[f.name] = true
			if f.takesValue() && !hasValue {
				if i+1 < len(committed) {
					i++
				} else {
					expectValue = true
				}
			}
			continue
		}

		body := token[1:]
		for j := 0; j < len(body); j++ {
			ch := string(body[j])
			if ch == "h" {
				present["help"] = true
				break
			}
			f, ok := findShortFlag(node, ch)
			if !ok {
				return nil
			}
			present[f.name] = true
			if !f.takesValue() {
				if j+1 < len(body) && body[j+1] == '=' {
					break
				}
				continue
			}
			rest := body[j+1:]
			if strings.HasPrefix(rest, "=") || rest != "" {
				break
			}
			if i+1 < len(committed) {
				i++
			} else {
				expectValue = true
			}
			break
		}
	}

	if expectValue {
		return nil
	}
	if node.isBranch() && (!flagParsing || !strings.HasPrefix(partial, "-")) {
		return completeCommands(node, partial)
	}
	if flagParsing && strings.HasPrefix(partial, "-") {
		return completeFlags(node, partial, present)
	}
	return nil
}

func findLongFlag(node *commandNode, name string) (Flag, bool) {
	for _, f := range node.flags {
		if f.name == name {
			return f, true
		}
	}
	return Flag{}, false
}

func findShortFlag(node *commandNode, short string) (Flag, bool) {
	for _, f := range node.flags {
		if f.short == short {
			return f, true
		}
	}
	return Flag{}, false
}

func completeCommands(node *commandNode, prefix string) []Candidate {
	var out []Candidate
	for _, child := range node.commands {
		if child.hidden || !strings.HasPrefix(child.name, prefix) {
			continue
		}
		out = append(out, Candidate{Value: child.name, Description: child.summary})
	}
	return out
}

func completeFlags(node *commandNode, prefix string, present map[string]bool) []Candidate {
	var out []Candidate
	add := func(value, description string) {
		if strings.HasPrefix(value, prefix) {
			out = append(out, Candidate{Value: value, Description: description})
		}
	}
	for _, f := range node.flags {
		if f.hidden {
			continue
		}
		if present[f.name] && f.kind != kindStringList {
			continue
		}
		add("--"+f.name, f.usage)
		if f.short != "" {
			add("-"+f.short, f.usage)
		}
	}
	if !present["help"] {
		add("--help", "show this help")
	}
	if node.isRoot && node.version != "" && !present["version"] {
		add("--version", "print version")
	}
	return out
}

func writeCandidates(w io.Writer, candidates []Candidate) {
	replacer := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")
	for _, c := range candidates {
		value := replacer.Replace(c.Value)
		description := replacer.Replace(c.Description)
		if description == "" {
			_, _ = io.WriteString(w, value+"\n")
			continue
		}
		_, _ = io.WriteString(w, value+"\t"+description+"\n")
	}
}
