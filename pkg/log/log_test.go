package log_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/log"
)

// fixedClock returns a constant instant and counts how often the logger asked
// for it, which is how the contract's "no clock call for a dropped record" and
// "one call per record" requirements are pinned.
type fixedClock struct {
	mu    sync.Mutex
	at    time.Time
	calls int
}

func (c *fixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.at
}

func (c *fixedClock) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func stamp() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 123_000_000, time.UTC) }

// loggerOn returns a logger writing to out with a frozen clock.
func loggerOn(out io.Writer, opts log.Options) *log.Logger {
	opts.Output = out
	if opts.Clock == nil {
		opts.Clock = &fixedClock{at: stamp()}
	}
	return log.New(opts)
}

func wantLines(t *testing.T, buf *bytes.Buffer, want ...string) {
	t.Helper()
	got := splitLines(buf.String())
	if len(got) != len(want) {
		t.Fatalf("wrote %d lines %q, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d =\n%q\nwant\n%q", i+1, got[i], want[i])
		}
	}
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func TestParseLevelNames(t *testing.T) {
	for _, tc := range []struct {
		text string
		want log.Level
	}{
		{"debug", log.Debug},
		{"INFO", log.Info},
		{"Warn", log.Warn},
		{"error", log.Error},
	} {
		got, err := log.ParseLevel(tc.text)
		if err != nil {
			t.Errorf("ParseLevel(%q) error: %v", tc.text, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestParseLevelRejectsOtherText(t *testing.T) {
	for _, text := range []string{"", "warning", "trace", " info", "info ", "inf"} {
		_, err := log.ParseLevel(text)
		if err == nil {
			t.Errorf("ParseLevel(%q) succeeded, want error", text)
			continue
		}
		if !strings.Contains(err.Error(), text) {
			t.Errorf("ParseLevel(%q) error = %v, want it to name the input", text, err)
		}
	}
}

func TestParseFormatNames(t *testing.T) {
	if f, err := log.ParseFormat("JSON"); err != nil || f != log.JSON {
		t.Errorf("ParseFormat(JSON) = %v, %v, want JSON, nil", f, err)
	}
	if f, err := log.ParseFormat("text"); err != nil || f != log.Text {
		t.Errorf("ParseFormat(text) = %v, %v, want text, nil", f, err)
	}
	_, err := log.ParseFormat("logfmt")
	if err == nil || !strings.Contains(err.Error(), "logfmt") {
		t.Errorf("ParseFormat(logfmt) error = %v, want it to name the input", err)
	}
}

func TestLevelAndFormatNames(t *testing.T) {
	for _, tc := range []struct {
		level log.Level
		name  string
	}{
		{log.Debug, "debug"},
		{log.Info, "info"},
		{log.Warn, "warn"},
		{log.Error, "error"},
		{log.Level(9), "Level(9)"},
	} {
		if got := tc.level.String(); got != tc.name {
			t.Errorf("Level(%d).String() = %q, want %q", int(tc.level), got, tc.name)
		}
	}
	if got := log.Format(7).String(); got != "Format(7)" {
		t.Errorf("Format(7).String() = %q, want Format(7)", got)
	}
}

func TestZeroOptionsThresholdIsInfo(t *testing.T) {
	logger := log.New(log.Options{})
	if logger.Enabled(log.Debug) {
		t.Error("zero Options enabled Debug, want the Info threshold")
	}
	for _, level := range []log.Level{log.Info, log.Warn, log.Error} {
		if !logger.Enabled(level) {
			t.Errorf("zero Options disabled %v, want enabled", level)
		}
	}
	if logger.Enabled(log.Level(-4)) {
		t.Error("zero Options enabled a level below Debug")
	}
}

func TestZeroOptionsUsesStderrAndRealClock(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "log-default-output")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	original := os.Stderr
	os.Stderr = file
	t.Cleanup(func() { os.Stderr = original })

	logger := log.New(log.Options{Format: log.JSON})
	logger.Warn("landed on stderr")

	if err := file.Sync(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(data))
	var record struct {
		Time  string `json:"time"`
		Level string `json:"level"`
		Msg   string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		t.Fatalf("default output %q is not JSON: %v", line, err)
	}
	if record.Level != "warn" || record.Msg != "landed on stderr" {
		t.Fatalf("default output line = %q, want the record on stderr", line)
	}
	// A zero Clock is the system clock, so the instant must be real and in the
	// documented layout.
	at, err := time.Parse("2006-01-02T15:04:05.000Z07:00", record.Time)
	if err != nil {
		t.Fatalf("default clock instant %q: %v", record.Time, err)
	}
	if time.Since(at) > time.Minute {
		t.Errorf("default clock instant %q is not now", record.Time)
	}
}

func TestNewRejectsInvalidWiring(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts log.Options
		want string
	}{
		{"level above Error", log.Options{Level: log.Level(42)}, "level"},
		{"level below Debug", log.Options{Level: log.Level(-4)}, "level"},
		{"format", log.Options{Format: log.Format(42)}, "format"},
	} {
		var buf bytes.Buffer
		func() {
			defer func() {
				p := recover()
				if p == nil {
					t.Errorf("New with a bad %s did not panic", tc.name)
					return
				}
				if !strings.Contains(toText(p), tc.want) {
					t.Errorf("panic for %s = %v, want it to name the option", tc.name, p)
				}
				if buf.Len() != 0 {
					t.Errorf("New wrote %q before rejecting options", buf.String())
				}
			}()
			opts := tc.opts
			opts.Output = &buf
			log.New(opts)
		}()
	}
}

func toText(p any) string {
	if s, ok := p.(string); ok {
		return s
	}
	if e, ok := p.(error); ok {
		return e.Error()
	}
	return "panic"
}

func TestThresholdDropsLowerLevels(t *testing.T) {
	var buf bytes.Buffer
	logger := loggerOn(&buf, log.Options{Level: log.Warn})
	logger.Debug("hidden")
	logger.Info("hidden")
	logger.Warn("visible")
	logger.Error("visible")

	wantLines(t, &buf,
		"time=2026-01-02T03:04:05.123Z level=warn msg=visible",
		"time=2026-01-02T03:04:05.123Z level=error msg=visible",
	)
}

func TestDroppedRecordDoesNotTouchClockOrWriter(t *testing.T) {
	clock := &fixedClock{at: stamp()}
	writer := &countWriter{}
	logger := log.New(log.Options{Level: log.Error, Output: writer, Clock: clock})
	logger.Debug("a")
	logger.Info("b")
	logger.Warn("c")

	if clock.count() != 0 {
		t.Errorf("clock called %d times for dropped records, want 0", clock.count())
	}
	if writer.calls != 0 {
		t.Errorf("writer called %d times for dropped records, want 0", writer.calls)
	}
}

func TestClockCalledOncePerRecord(t *testing.T) {
	clock := &fixedClock{at: stamp()}
	var buf bytes.Buffer
	logger := log.New(log.Options{Output: &buf, Clock: clock})
	logger.Info("one")
	logger.Log(log.Warn, "two", log.String("k", "v"))

	if clock.count() != 2 {
		t.Errorf("clock called %d times, want once per record", clock.count())
	}
}

type countWriter struct {
	mu    sync.Mutex
	calls int
	text  bytes.Buffer
}

func (w *countWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls++
	return w.text.Write(p)
}

func (w *countWriter) snapshot() (int, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.calls, w.text.String()
}

func TestOneWritePerRecord(t *testing.T) {
	writer := &countWriter{}
	logger := log.New(log.Options{Output: writer, Clock: &fixedClock{at: stamp()}})
	logger.Info("a")
	logger.With(log.String("k", "v")).Warn("b")

	calls, text := writer.snapshot()
	if calls != 2 {
		t.Errorf("writer got %d calls, want one per record", calls)
	}
	for _, line := range splitLines(text) {
		if !strings.HasPrefix(line, "time=") {
			t.Errorf("write did not hold a whole record: %q", line)
		}
	}
}

func TestBoundFieldsPrecedeCallFieldsAndRepeat(t *testing.T) {
	var buf bytes.Buffer
	child := loggerOn(&buf, log.Options{}).
		With(log.String("request", "r1")).
		With(log.Int("attempt", 2))
	child.Info("worked", log.String("request", "r9"))

	wantLines(t, &buf,
		"time=2026-01-02T03:04:05.123Z level=info msg=worked request=r1 attempt=2 request=r9",
	)
}

func TestRecordKeysAreNotReserved(t *testing.T) {
	var buf bytes.Buffer
	logger := loggerOn(&buf, log.Options{})
	logger.Info("spoof", log.String("level", "debug"), log.String("msg", "other"))

	wantLines(t, &buf,
		`time=2026-01-02T03:04:05.123Z level=info msg=spoof level=debug msg=other`,
	)
}

func TestWithLeavesReceiverAlone(t *testing.T) {
	var buf bytes.Buffer
	root := loggerOn(&buf, log.Options{}).With(log.String("a", "1"))
	derived := root.With(log.String("b", "2"))

	derived.Info("x")
	root.Info("y")

	wantLines(t, &buf,
		"time=2026-01-02T03:04:05.123Z level=info msg=x a=1 b=2",
		"time=2026-01-02T03:04:05.123Z level=info msg=y a=1",
	)
}

func TestWithWithoutFields(t *testing.T) {
	var buf bytes.Buffer
	root := loggerOn(&buf, log.Options{})
	root.With().Info("bare")
	wantLines(t, &buf, "time=2026-01-02T03:04:05.123Z level=info msg=bare")
}

func TestEmptyKeyFieldIsOmitted(t *testing.T) {
	var buf bytes.Buffer
	logger := loggerOn(&buf, log.Options{})
	logger.Info("kept", log.String("", "dropped"), log.String("k", "v"))

	wantLines(t, &buf, "time=2026-01-02T03:04:05.123Z level=info msg=kept k=v")
}

func TestOutOfRangeLevelIsVisibleAndOrdered(t *testing.T) {
	var buf bytes.Buffer
	logger := loggerOn(&buf, log.Options{Level: log.Error})
	logger.Log(log.Level(9), "future")

	wantLines(t, &buf, "time=2026-01-02T03:04:05.123Z level=Level(9) msg=future")
}

type failingWriter struct {
	mu      sync.Mutex
	writes  int
	failOn  int
	err     error
	shortOn int
}

func (w *failingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes++
	if w.err != nil && w.writes == w.failOn {
		return 0, w.err
	}
	if w.shortOn != 0 && w.writes == w.shortOn {
		return 1, nil
	}
	return len(p), nil
}

func (w *failingWriter) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writes
}

func TestWriteFailureIsStickyAndNotRetried(t *testing.T) {
	boom := errors.New("disk gone")
	writer := &failingWriter{err: boom, failOn: 1}
	logger := loggerOn(writer, log.Options{})
	logger.Info("first")
	logger.Info("second")

	if writer.count() != 2 {
		t.Errorf("writer calls = %d, want both records attempted once", writer.count())
	}
	if err := logger.Err(); !errors.Is(err, boom) {
		t.Errorf("Err() = %v, want the first failure %v", err, boom)
	}
}

func TestFirstFailureWinsOverLaterOnes(t *testing.T) {
	first := errors.New("first failure")
	second := errors.New("second failure")
	writer := &switchingWriter{errors: []error{first, second}}
	logger := loggerOn(writer, log.Options{})
	logger.Info("a")
	logger.Info("b")

	if err := logger.Err(); !errors.Is(err, first) {
		t.Errorf("Err() = %v, want the first failure %v", err, first)
	}
}

type switchingWriter struct {
	mu     sync.Mutex
	errors []error
	writes int
}

func (w *switchingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.writes >= len(w.errors) {
		return len(p), nil
	}
	err := w.errors[w.writes]
	w.writes++
	return 0, err
}

func TestShortWriteCountsAsFailure(t *testing.T) {
	writer := &failingWriter{shortOn: 1}
	logger := loggerOn(writer, log.Options{})
	logger.Info("only one byte landed")

	if err := logger.Err(); !errors.Is(err, io.ErrShortWrite) {
		t.Errorf("Err() = %v, want io.ErrShortWrite", err)
	}
}

func TestNoFailureWhenWritesSucceed(t *testing.T) {
	var buf bytes.Buffer
	logger := loggerOn(&buf, log.Options{})
	logger.Info("ok")

	if err := logger.Err(); err != nil {
		t.Errorf("Err() = %v, want nil", err)
	}
}

func TestChildKeepsItsOwnFailureRecord(t *testing.T) {
	boom := errors.New("disk gone")
	writer := &failingWriter{err: boom, failOn: 1}
	root := loggerOn(writer, log.Options{})
	child := root.With(log.String("k", "v"))

	child.Info("fails first")
	if err := child.Err(); !errors.Is(err, boom) {
		t.Errorf("child Err() = %v, want the failure", err)
	}
	if err := root.Err(); err != nil {
		t.Errorf("root Err() = %v, want no failure recorded on the receiver", err)
	}
}

func TestConcurrentLoggingSerializesWrites(t *testing.T) {
	writer := &overlapWriter{t: t}
	root := log.New(log.Options{
		Output: writer,
		Clock:  &fixedClock{at: stamp()},
		Level:  log.Debug,
	})

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		child := root.With(log.Int("worker", i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 25; n++ {
				child.Info("tick", log.Int("n", n))
			}
		}()
	}
	wg.Wait()

	if got := writer.count(); got != 200 {
		t.Errorf("writer got %d writes, want 200", got)
	}
}

// overlapWriter fails the test when two writes are in flight at once, which is
// what the lock shared by a logger and its children prevents.
type overlapWriter struct {
	t       *testing.T
	mu      sync.Mutex
	inside  bool
	records int
}

func (w *overlapWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	if w.inside {
		w.mu.Unlock()
		w.t.Errorf("two writes overlapped; the shared output lock was not held")
		return len(p), nil
	}
	w.inside = true
	w.mu.Unlock()

	time.Sleep(time.Millisecond)

	text := string(p)
	if strings.Count(text, "\n") != 1 || !strings.HasSuffix(text, "\n") {
		w.t.Errorf("write is not one complete record: %q", text)
	}
	if !strings.HasPrefix(text, "time=2026-01-02T03:04:05.123Z level=info msg=tick worker=") {
		w.t.Errorf("record does not start correctly: %q", text)
	}

	w.mu.Lock()
	w.inside = false
	w.records++
	w.mu.Unlock()
	return len(p), nil
}

func (w *overlapWriter) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.records
}
