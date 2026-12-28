package cli

import (
	"strings"
)

type helpRow struct {
	left  string
	right string
}

func (node *commandNode) synopsis() string {
	var b strings.Builder
	b.WriteString("usage: ")
	b.WriteString(strings.Join(node.path, " "))
	for _, f := range node.flags {
		if f.hidden {
			continue
		}
		b.WriteString(" [--")
		b.WriteString(f.name)
		if f.takesValue() {
			b.WriteByte(' ')
			b.WriteString(f.placeholderText())
		}
		b.WriteByte(']')
	}
	if node.isBranch() {
		b.WriteString(" COMMAND")
		return b.String()
	}
	if node.operands != "" {
		b.WriteString(" [--] ")
		b.WriteString(node.operands)
	}
	return b.String()
}

func (node *commandNode) helpText() string {
	var b strings.Builder
	if node.summary != "" {
		b.WriteString(strings.Join(node.path, " "))
		b.WriteString(" - ")
		b.WriteString(node.summary)
		b.WriteString("\n\n")
	}
	b.WriteString(node.synopsis())
	b.WriteString("\n")

	if node.isBranch() {
		rows := make([]helpRow, 0, len(node.commands))
		for _, child := range node.commands {
			if child.hidden {
				continue
			}
			rows = append(rows, helpRow{left: child.name, right: child.summary})
		}
		writeHelpTable(&b, "commands", rows)
	}

	rows := make([]helpRow, 0, len(node.flags)+2)
	for _, f := range node.flags {
		if f.hidden {
			continue
		}
		left := "    --" + f.name
		if f.short != "" {
			left = "-" + f.short + ", --" + f.name
		}
		if f.takesValue() {
			left += " " + f.placeholderText()
		}
		right := f.usage
		if f.required {
			right += " (required)"
		}
		if display := f.defaultDisplay(); display != "" {
			right += " (default " + display + ")"
		}
		rows = append(rows, helpRow{left: left, right: right})
	}
	rows = append(rows, helpRow{left: "-h, --help", right: "show this help"})
	if node.version != "" {
		rows = append(rows, helpRow{left: "    --version", right: "print version"})
	}
	writeHelpTable(&b, "flags", rows)
	return b.String()
}

func writeHelpTable(b *strings.Builder, title string, rows []helpRow) {
	if len(rows) == 0 {
		return
	}
	width := 0
	for _, r := range rows {
		if len(r.left) > width {
			width = len(r.left)
		}
	}
	b.WriteString("\n" + title + ":\n")
	for _, r := range rows {
		b.WriteString("  ")
		b.WriteString(r.left)
		if r.right == "" {
			b.WriteByte('\n')
			continue
		}
		b.WriteString(strings.Repeat(" ", width-len(r.left)+2))
		b.WriteString(r.right)
		b.WriteByte('\n')
	}
}
