package log

import (
	"strconv"
	"strings"
	"time"
)

// record is one emission: the stamped instant, the level, the message, and the
// fields in the order they are rendered.
type record struct {
	time    time.Time
	level   Level
	message string
	fields  []Field
}

func encodeRecord(format Format, r record) string {
	if format == JSON {
		return encodeJSON(r)
	}
	return encodeText(r)
}

// encodeText renders a record as `time=<instant> level=<name> msg=<message>`
// followed by one key=value pair per field. Keys and values are quoted only
// when leaving them bare would be ambiguous, so a record is always one line.
func encodeText(r record) string {
	var b strings.Builder
	b.WriteString("time=")
	b.WriteString(quoteText(r.time.UTC().Format(timeLayout)))
	b.WriteString(" level=")
	b.WriteString(quoteText(r.level.String()))
	b.WriteString(" msg=")
	b.WriteString(quoteText(r.message))
	for _, f := range r.fields {
		if f.Key == "" {
			continue
		}
		value := normalize(f.Value)
		b.WriteByte(' ')
		b.WriteString(quoteText(f.Key))
		b.WriteByte('=')
		b.WriteString(quoteText(value.text))
	}
	b.WriteByte('\n')
	return b.String()
}

// encodeJSON renders a record as one flat JSON object whose first keys are
// "time", "level", and "msg", followed by one entry per field in field order.
func encodeJSON(r record) string {
	var b strings.Builder
	b.WriteString(`{"time":`)
	b.WriteString(quoteJSON(r.time.UTC().Format(timeLayout)))
	b.WriteString(`,"level":`)
	b.WriteString(quoteJSON(r.level.String()))
	b.WriteString(`,"msg":`)
	b.WriteString(quoteJSON(r.message))
	for _, f := range r.fields {
		if f.Key == "" {
			continue
		}
		value := normalize(f.Value)
		b.WriteByte(',')
		b.WriteString(quoteJSON(f.Key))
		b.WriteByte(':')
		b.WriteString(value.json)
	}
	b.WriteString("}\n")
	return b.String()
}

// quoteText returns text as a bare token, or as a quoted token when a bare
// token could not be read back unambiguously.
func quoteText(text string) string {
	if needsQuote(text) {
		return strconv.Quote(text)
	}
	return text
}

func needsQuote(text string) bool {
	if text == "" {
		return true
	}
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == ' ' || c == '\t' || c == '=' || c == '"' || c == '\\':
			return true
		case c < 0x20 || c == 0x7f:
			return true
		}
	}
	return false
}
