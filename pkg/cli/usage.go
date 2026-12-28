package cli

import (
	"strings"
)

func (app *App) synopsis() string {
	var b strings.Builder
	b.WriteString("usage: ")
	b.WriteString(app.Name)
	for _, f := range app.Flags {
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
	if app.Operands != "" {
		b.WriteString(" [--] ")
		b.WriteString(app.Operands)
	}
	return b.String()
}

func (app *App) helpText() string {
	var b strings.Builder
	if app.Summary != "" {
		b.WriteString(app.Name)
		b.WriteString(" - ")
		b.WriteString(app.Summary)
		b.WriteString("\n\n")
	}
	b.WriteString(app.synopsis())
	b.WriteString("\n")

	type row struct {
		left  string
		right string
	}
	rows := make([]row, 0, len(app.Flags)+2)
	for _, f := range app.Flags {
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
		rows = append(rows, row{left: left, right: right})
	}
	rows = append(rows, row{left: "-h, --help", right: "show this help"})
	if app.Version != "" {
		rows = append(rows, row{left: "    --version", right: "print version"})
	}

	width := 0
	for _, r := range rows {
		if len(r.left) > width {
			width = len(r.left)
		}
	}
	b.WriteString("\nflags:\n")
	for _, r := range rows {
		b.WriteString("  ")
		b.WriteString(r.left)
		b.WriteString(strings.Repeat(" ", width-len(r.left)+2))
		b.WriteString(r.right)
		b.WriteByte('\n')
	}
	return b.String()
}
