package cli_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
)

type singleValue[T any] struct {
	Value T `cli:"value"`
}

func expectValues[T any](t *testing.T, wantCode int, wantErr string, values ...string) {
	t.Helper()
	var in singleValue[T]
	app := cli.App{
		Name:   "tool",
		Inputs: &in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	argv := make([]string, 0, len(values)*2)
	for _, value := range values {
		argv = append(argv, "--value", value)
	}
	code, _, stderr := execute(t, app, argv...)
	if code != wantCode {
		t.Errorf("exit code = %d, want %d (stderr=%q)", code, wantCode, stderr)
	}
	if wantErr != "" && !strings.Contains(stderr, wantErr) {
		t.Errorf("stderr = %q, want substring %q", stderr, wantErr)
	}
	if wantErr == "" && stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestBuiltInStringTypes(t *testing.T) {
	t.Run("NonEmptyString", func(t *testing.T) {
		expectValues[cli.NonEmptyString](t, 0, "", "x")
		expectValues[cli.NonEmptyString](t, 2, "must not be empty", "")
	})
	t.Run("NonBlankString", func(t *testing.T) {
		expectValues[cli.NonBlankString](t, 0, "", "x")
		expectValues[cli.NonBlankString](t, 2, "must not be blank", " ")
	})
	t.Run("AlphanumericString", func(t *testing.T) {
		expectValues[cli.AlphanumericString](t, 0, "", "abc123")
		expectValues[cli.AlphanumericString](t, 2, "must be alphanumeric", "a-b")
	})
	t.Run("AlphaString", func(t *testing.T) {
		expectValues[cli.AlphaString](t, 0, "", "abc")
		expectValues[cli.AlphaString](t, 2, "must contain only letters", "a1")
	})
	t.Run("NumericString", func(t *testing.T) {
		expectValues[cli.NumericString](t, 0, "", "123")
		expectValues[cli.NumericString](t, 2, "must contain only digits", "12a")
	})
	t.Run("Slug", func(t *testing.T) {
		expectValues[cli.Slug](t, 0, "", "my-tool-2")
		expectValues[cli.Slug](t, 2, "must match ^[a-z0-9]+(?:-[a-z0-9]+)*$", "My Tool")
		expectValues[cli.Slug](t, 2, "must match", "two--hyphens")
	})
	t.Run("Identifier", func(t *testing.T) {
		expectValues[cli.Identifier](t, 0, "", "my_var-2")
		expectValues[cli.Identifier](t, 2, "must match ^[A-Za-z_][A-Za-z0-9_-]*$", "2fast")
	})
	t.Run("Name", func(t *testing.T) {
		expectValues[cli.Name](t, 0, "", "Ada")
		expectValues[cli.Name](t, 2, "must not be blank", " ")
		expectValues[cli.Name](t, 2, "must be at most 64 characters", strings.Repeat("a", 65))
	})
	t.Run("Host", func(t *testing.T) {
		expectValues[cli.Host](t, 0, "", "example.com")
		expectValues[cli.Host](t, 2, "must not be blank", "")
		expectValues[cli.Host](t, 2, "must not contain whitespace", "bad host")
	})
}

func TestBuiltInTimeoutType(t *testing.T) {
	type timeoutInput struct {
		Value cli.Timeout `cli:"value"`
	}
	in := &timeoutInput{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, _, stderr := execute(t, app)
	if code != 0 || stderr != "" {
		t.Fatalf("default timeout: code=%d stderr=%q", code, stderr)
	}
	if in.Value != cli.Timeout(30*time.Second) {
		t.Errorf("Timeout default = %v, want 30s", time.Duration(in.Value))
	}

	expectValues[cli.Timeout](t, 0, "", "1s")
	expectValues[cli.Timeout](t, 2, "must be at least 1s", "500ms")
}

func TestBuiltInHelpType(t *testing.T) {
	type helpInput struct {
		Value cli.Help `cli:"value"`
	}
	in := &helpInput{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	if code, _, stderr := execute(t, app); code != 0 || stderr != "" || in.Value {
		t.Fatalf("help default: code=%d stderr=%q value=%v", code, stderr, in.Value)
	}
	if code, _, stderr := execute(t, app, "--value"); code != 0 || stderr != "" || !in.Value {
		t.Fatalf("help set: code=%d stderr=%q value=%v", code, stderr, in.Value)
	}
	if code, _, stderr := execute(t, app, "--value=false"); code != 0 || stderr != "" || in.Value {
		t.Fatalf("help false: code=%d stderr=%q value=%v", code, stderr, in.Value)
	}
}

func TestBuiltInIntTypes(t *testing.T) {
	t.Run("PositiveInt", func(t *testing.T) {
		expectValues[cli.PositiveInt](t, 0, "", "1")
		expectValues[cli.PositiveInt](t, 2, "must be at least 1", "0")
	})
	t.Run("NonNegativeInt", func(t *testing.T) {
		expectValues[cli.NonNegativeInt](t, 0, "", "0")
		expectValues[cli.NonNegativeInt](t, 2, "must be at least 0", "-1")
	})
	t.Run("Port", func(t *testing.T) {
		expectValues[cli.Port](t, 0, "", "1")
		expectValues[cli.Port](t, 0, "", "65535")
		expectValues[cli.Port](t, 2, "must be between 1 and 65535", "0")
		expectValues[cli.Port](t, 2, "must be between 1 and 65535", "65536")
	})
	t.Run("Percent", func(t *testing.T) {
		expectValues[cli.Percent](t, 0, "", "0")
		expectValues[cli.Percent](t, 0, "", "100")
		expectValues[cli.Percent](t, 2, "must be between 0 and 100", "101")
	})
}

func TestBuiltInDurationAndListTypes(t *testing.T) {
	t.Run("PositiveDuration", func(t *testing.T) {
		expectValues[cli.PositiveDuration](t, 0, "", "1ns")
		expectValues[cli.PositiveDuration](t, 0, "", "1s")
		expectValues[cli.PositiveDuration](t, 2, "must be at least 1ns", "0s")
	})
	t.Run("NonBlankStringList", func(t *testing.T) {
		expectValues[cli.NonBlankStringList](t, 0, "", "a", "b")
		expectValues[cli.NonBlankStringList](t, 2, "must not be blank", " ")
	})
	t.Run("UniqueStrings", func(t *testing.T) {
		expectValues[cli.UniqueStrings](t, 0, "", "a", "b")
		expectValues[cli.UniqueStrings](t, 2, `must not contain duplicate "a"`, "a", "a")
	})
}

func TestNonBlankStringListDefaultRejected(t *testing.T) {
	type inputs struct {
		Value cli.NonBlankStringList `cli:"value" default:""`
	}
	in := &inputs{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, _, stderr := execute(t, app)
	if code != 1 || !strings.Contains(stderr, "must contain at least 1 item") {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
}
