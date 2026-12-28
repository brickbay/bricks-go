// Package log provides a small, explicit structured logger for Go apps.
//
// A Logger turns a message plus typed fields into one line of leveled output,
// filtered by a threshold, encoded as text or JSON, and written to an
// injectable writer. Child loggers bind fields with With. The clock and
// writer are injected, so timestamps and output are deterministic in tests,
// and the logger keeps the first output failure for Err to report.
//
// It uses only the standard library, owns no global logger, imports no other
// brick, and never reads the process environment, files, or flags. The
// accepted behavior is specified in ascii/log/logging.ascii.
package log

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Level is the severity of a record and the threshold a Logger emits.
// Levels are ordered: Debug < Info < Warn < Error. The zero Level is Info, so
// zero Options logs at Info.
type Level int

const (
	// Debug is the most verbose level.
	Debug Level = -1
	// Info is the default level for operational messages.
	Info Level = 0
	// Warn reports recoverable problems.
	Warn Level = 1
	// Error reports failures.
	Error Level = 2
)

// String returns the lowercase name of a declared level, or "Level(<n>)"
// for a value outside Debug..Error.
func (l Level) String() string {
	switch l {
	case Debug:
		return "debug"
	case Info:
		return "info"
	case Warn:
		return "warn"
	case Error:
		return "error"
	}
	return fmt.Sprintf("Level(%d)", int(l))
}

// ParseLevel converts a level name into a Level. It accepts exactly "debug",
// "info", "warn", and "error", matched case-insensitively, with no
// surrounding whitespace. Any other text is an error naming the input.
//
// ParseLevel is the seam for wiring a level read from configuration or a
// flag into Options.Level without importing another brick.
func ParseLevel(text string) (Level, error) {
	switch {
	case strings.EqualFold(text, "debug"):
		return Debug, nil
	case strings.EqualFold(text, "info"):
		return Info, nil
	case strings.EqualFold(text, "warn"):
		return Warn, nil
	case strings.EqualFold(text, "error"):
		return Error, nil
	}
	return 0, fmt.Errorf("log: unknown level %q", text)
}

// Format selects how a record is rendered.
type Format int

const (
	// Text renders a record as key=value pairs on one line.
	Text Format = 0
	// JSON renders a record as one flat JSON object.
	JSON Format = 1
)

// String returns the lowercase name of a declared format, or "Format(<n>)"
// for any other value.
func (f Format) String() string {
	switch f {
	case Text:
		return "text"
	case JSON:
		return "json"
	}
	return fmt.Sprintf("Format(%d)", int(f))
}

// ParseFormat converts a format name into a Format. It accepts exactly
// "text" and "json", matched case-insensitively, with no surrounding
// whitespace, and returns an error naming the input otherwise.
func ParseFormat(text string) (Format, error) {
	switch {
	case strings.EqualFold(text, "text"):
		return Text, nil
	case strings.EqualFold(text, "json"):
		return JSON, nil
	}
	return 0, fmt.Errorf("log: unknown format %q", text)
}

// Clock supplies the timestamp for each emitted record. SystemClock is the
// production implementation; tests can inject a fixed clock so records are
// byte-for-byte deterministic.
type Clock interface {
	Now() time.Time
}

// SystemClock is the real-time Clock backed by time.Now.
type SystemClock struct{}

// Now implements Clock.
func (SystemClock) Now() time.Time { return time.Now() }

// Options configures a Logger. The zero value selects Info, Text, the
// process standard error stream, and the system clock.
type Options struct {
	Level  Level
	Format Format
	Output io.Writer
	Clock  Clock
}

// Logger emits leveled, structured records to one writer. A Logger is
// immutable once created: With returns a fresh value, and logging never
// changes a field of the receiver.
//
// A Logger, and every Logger derived from it with With, is safe for
// concurrent use from any goroutine. Writes made through one logger tree are
// serialized on a shared lock, so records never interleave. Unrelated loggers
// built by separate New calls do not coordinate with each other, even when
// they share the same writer.
type Logger struct {
	level  Level
	format Format
	output io.Writer
	clock  Clock
	bound  []Field
	lock   *sync.Mutex

	failMu  sync.Mutex
	failure error
}

// New returns a Logger for opts. A nil Output defaults to os.Stderr, a nil
// Clock defaults to SystemClock{}, level 0 is Info, and format 0 is Text.
//
// New panics naming the invalid value when opts.Level is outside Debug..Error
// or opts.Format is outside Text..JSON, because those are app wiring rather
// than user input.
func New(opts Options) *Logger {
	if opts.Level < Debug || opts.Level > Error {
		panic(fmt.Sprintf("log: invalid level %d", int(opts.Level)))
	}
	if opts.Format != Text && opts.Format != JSON {
		panic(fmt.Sprintf("log: invalid format %d", int(opts.Format)))
	}
	output := opts.Output
	if output == nil {
		output = os.Stderr
	}
	clock := opts.Clock
	if clock == nil {
		clock = SystemClock{}
	}
	return &Logger{
		level:  opts.Level,
		format: opts.Format,
		output: output,
		clock:  clock,
		lock:   &sync.Mutex{},
	}
}

// Enabled reports whether level reaches the logger threshold.
func (l *Logger) Enabled(level Level) bool {
	return level >= l.level
}

// Log emits one record at level with message and fields. A level below the
// threshold returns immediately without calling the clock, encoding, or
// writing.
func (l *Logger) Log(level Level, message string, fields ...Field) {
	if !l.Enabled(level) {
		return
	}
	record := record{
		time:    l.clock.Now(),
		level:   level,
		message: message,
		fields:  l.orderedFields(fields),
	}
	l.write(encodeRecord(l.format, record))
}

// Debug emits a record at Debug.
func (l *Logger) Debug(message string, fields ...Field) {
	l.Log(Debug, message, fields...)
}

// Info emits a record at Info.
func (l *Logger) Info(message string, fields ...Field) {
	l.Log(Info, message, fields...)
}

// Warn emits a record at Warn.
func (l *Logger) Warn(message string, fields ...Field) {
	l.Log(Warn, message, fields...)
}

// Error emits a record at Error.
func (l *Logger) Error(message string, fields ...Field) {
	l.Log(Error, message, fields...)
}

// With returns a fresh Logger whose bound fields are the receiver's bound
// fields followed by fields. The child inherits the receiver's threshold,
// format, clock, output, and shared output lock, and keeps its own failure
// record. The receiver is not modified.
func (l *Logger) With(fields ...Field) *Logger {
	bound := make([]Field, 0, len(l.bound)+len(fields))
	bound = append(bound, l.bound...)
	bound = append(bound, fields...)
	return &Logger{
		level:  l.level,
		format: l.format,
		output: l.output,
		clock:  l.clock,
		bound:  bound,
		lock:   l.lock,
	}
}

// Err returns the first write failure this logger value observed, or nil
// when every write has succeeded. Later failures do not replace the first
// one, a failed write is never retried, and logging continues after a
// failure.
func (l *Logger) Err() error {
	l.failMu.Lock()
	defer l.failMu.Unlock()
	return l.failure
}

func (l *Logger) orderedFields(call []Field) []Field {
	fields := make([]Field, 0, len(l.bound)+len(call))
	fields = append(fields, l.bound...)
	fields = append(fields, call...)
	return fields
}

func (l *Logger) write(line string) {
	l.lock.Lock()
	n, err := io.WriteString(l.output, line)
	l.lock.Unlock()
	if err == nil && n < len(line) {
		err = io.ErrShortWrite
	}
	if err == nil {
		return
	}
	l.failMu.Lock()
	if l.failure == nil {
		l.failure = err
	}
	l.failMu.Unlock()
}
