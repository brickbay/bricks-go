package cli_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
)

type badCase[T any] struct {
	value T
	want  string
}

type ruleCase[T any] struct {
	name string
	rule func(T) error
	good []T
	bad  []badCase[T]
}

func runRuleCases[T any](t *testing.T, cases []ruleCase[T]) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, value := range tc.good {
				if err := tc.rule(value); err != nil {
					t.Errorf("rule(%v) = %v, want nil", value, err)
				}
			}
			for _, bc := range tc.bad {
				err := tc.rule(bc.value)
				if err == nil {
					t.Errorf("rule(%v) = nil, want %q", bc.value, bc.want)
					continue
				}
				if err.Error() != bc.want {
					t.Errorf("rule(%v) = %q, want %q", bc.value, err.Error(), bc.want)
				}
			}
		})
	}
}

func TestStringValidators(t *testing.T) {
	runRuleCases(t, []ruleCase[string]{
		{
			name: "NonEmpty",
			rule: cli.NonEmpty(),
			good: []string{"x"},
			bad:  []badCase[string]{{value: "", want: "must not be empty"}},
		},
		{
			name: "NotBlank",
			rule: cli.NotBlank(),
			good: []string{"x", " x "},
			bad: []badCase[string]{
				{value: "", want: "must not be blank"},
				{value: " \t\n", want: "must not be blank"},
			},
		},
		{
			name: "Alphanumeric",
			rule: cli.Alphanumeric(),
			good: []string{"abc123", "Ä1"},
			bad: []badCase[string]{
				{value: "", want: "must be alphanumeric"},
				{value: "abc-123", want: "must be alphanumeric"},
				{value: "a b", want: "must be alphanumeric"},
			},
		},
		{
			name: "Alpha",
			rule: cli.Alpha(),
			good: []string{"abc", "Ä"},
			bad: []badCase[string]{
				{value: "", want: "must contain only letters"},
				{value: "abc1", want: "must contain only letters"},
			},
		},
		{
			name: "Numeric",
			rule: cli.Numeric(),
			good: []string{"0123"},
			bad: []badCase[string]{
				{value: "", want: "must contain only digits"},
				{value: "12a", want: "must contain only digits"},
			},
		},
		{
			name: "MinLen multiple",
			rule: cli.MinLen(3),
			good: []string{"abc", "héllo"},
			bad:  []badCase[string]{{value: "ab", want: "must be at least 3 characters"}},
		},
		{
			name: "MinLen singular",
			rule: cli.MinLen(1),
			good: []string{"a"},
			bad:  []badCase[string]{{value: "", want: "must be at least 1 character"}},
		},
		{
			name: "MaxLen multiple",
			rule: cli.MaxLen(3),
			good: []string{"abc", "héo"},
			bad:  []badCase[string]{{value: "abcd", want: "must be at most 3 characters"}},
		},
		{
			name: "MaxLen singular",
			rule: cli.MaxLen(1),
			good: []string{"a"},
			bad:  []badCase[string]{{value: "ab", want: "must be at most 1 character"}},
		},
		{
			name: "ExactLen",
			rule: cli.ExactLen(2),
			good: []string{"ab", "éé"},
			bad: []badCase[string]{
				{value: "a", want: "must be exactly 2 characters"},
				{value: "abc", want: "must be exactly 2 characters"},
			},
		},
		{
			name: "ExactLen singular",
			rule: cli.ExactLen(1),
			good: []string{"a"},
			bad:  []badCase[string]{{value: "", want: "must be exactly 1 character"}},
		},
		{
			name: "Match",
			rule: cli.Match(regexp.MustCompile(`^[a-z]+$`)),
			good: []string{"abc"},
			bad: []badCase[string]{
				{value: "ABC", want: "must match ^[a-z]+$"},
				{value: "abc1", want: "must match ^[a-z]+$"},
			},
		},
		{
			name: "Match nil pattern",
			rule: cli.Match(nil),
			bad:  []badCase[string]{{value: "x", want: "pattern is not configured"}},
		},
		{
			name: "OneOf",
			rule: cli.OneOf("a", "b"),
			good: []string{"a", "b"},
			bad:  []badCase[string]{{value: "c", want: `must be one of: "a", "b"`}},
		},
		{
			name: "OneOf empty",
			rule: cli.OneOf(),
			bad:  []badCase[string]{{value: "a", want: "must be one of the allowed values"}},
		},
		{
			name: "HasPrefix",
			rule: cli.HasPrefix("pre"),
			good: []string{"pre", "prefix"},
			bad:  []badCase[string]{{value: "x", want: `must start with "pre"`}},
		},
		{
			name: "HasSuffix",
			rule: cli.HasSuffix("suf"),
			good: []string{"suf", "xsuf"},
			bad:  []badCase[string]{{value: "x", want: `must end with "suf"`}},
		},
		{
			name: "NoWhitespace",
			rule: cli.NoWhitespace(),
			good: []string{"ab", "a-b"},
			bad: []badCase[string]{
				{value: "a b", want: "must not contain whitespace"},
				{value: "a\tb", want: "must not contain whitespace"},
			},
		},
	})
}

func TestIntValidators(t *testing.T) {
	runRuleCases(t, []ruleCase[int]{
		{
			name: "IntMin",
			rule: cli.IntMin(1),
			good: []int{1, 5},
			bad:  []badCase[int]{{value: 0, want: "must be at least 1"}},
		},
		{
			name: "IntMax",
			rule: cli.IntMax(10),
			good: []int{-5, 10},
			bad:  []badCase[int]{{value: 11, want: "must be at most 10"}},
		},
		{
			name: "IntRange",
			rule: cli.IntRange(1, 10),
			good: []int{1, 5, 10},
			bad: []badCase[int]{
				{value: 0, want: "must be between 1 and 10"},
				{value: 11, want: "must be between 1 and 10"},
			},
		},
	})
}

func TestDurationValidators(t *testing.T) {
	runRuleCases(t, []ruleCase[time.Duration]{
		{
			name: "DurationMin",
			rule: cli.DurationMin(time.Second),
			good: []time.Duration{time.Second, 2 * time.Second},
			bad:  []badCase[time.Duration]{{value: 500 * time.Millisecond, want: "must be at least 1s"}},
		},
		{
			name: "DurationMax",
			rule: cli.DurationMax(time.Minute),
			good: []time.Duration{30 * time.Second, time.Minute},
			bad:  []badCase[time.Duration]{{value: 90 * time.Second, want: "must be at most 1m0s"}},
		},
		{
			name: "DurationRange",
			rule: cli.DurationRange(time.Second, time.Minute),
			good: []time.Duration{time.Second, time.Minute},
			bad: []badCase[time.Duration]{
				{value: 0, want: "must be between 1s and 1m0s"},
				{value: 2 * time.Minute, want: "must be between 1s and 1m0s"},
			},
		},
	})
}

func TestListValidators(t *testing.T) {
	runRuleCases(t, []ruleCase[[]string]{
		{
			name: "MinItems multiple",
			rule: cli.MinItems(2),
			good: [][]string{{"a", "b"}},
			bad:  []badCase[[]string]{{value: []string{"a"}, want: "must contain at least 2 items"}},
		},
		{
			name: "MinItems singular",
			rule: cli.MinItems(1),
			good: [][]string{{"a"}},
			bad:  []badCase[[]string]{{value: nil, want: "must contain at least 1 item"}},
		},
		{
			name: "MaxItems multiple",
			rule: cli.MaxItems(2),
			good: [][]string{{"a", "b"}},
			bad:  []badCase[[]string]{{value: []string{"a", "b", "c"}, want: "must contain at most 2 items"}},
		},
		{
			name: "MaxItems singular",
			rule: cli.MaxItems(1),
			good: [][]string{{"a"}},
			bad:  []badCase[[]string]{{value: []string{"a", "b"}, want: "must contain at most 1 item"}},
		},
		{
			name: "Each",
			rule: cli.Each(cli.Alphanumeric()),
			good: [][]string{{"a", "b1"}},
			bad:  []badCase[[]string]{{value: []string{"ok", "bad!"}, want: `item 2 ("bad!"): must be alphanumeric`}},
		},
		{
			name: "Each nil",
			rule: cli.Each(nil),
			bad:  []badCase[[]string]{{value: []string{"a"}, want: "item validator cannot be nil"}},
		},
		{
			name: "Unique",
			rule: cli.Unique(),
			good: [][]string{{"a", "b"}, nil},
			bad:  []badCase[[]string]{{value: []string{"a", "b", "a"}, want: `must not contain duplicate "a"`}},
		},
	})
}

func TestAllCombinator(t *testing.T) {
	rule := cli.All(cli.NonEmpty(), cli.MaxLen(3))
	if err := rule("ab"); err != nil {
		t.Errorf("All(ab) = %v, want nil", err)
	}
	if err := rule(""); err == nil || err.Error() != "must not be empty" {
		t.Errorf("All(\"\") = %v, want must not be empty", err)
	}
	if err := rule("abcd"); err == nil || err.Error() != "must be at most 3 characters" {
		t.Errorf("All(abcd) = %v, want must be at most 3 characters", err)
	}

	ordered := cli.All(cli.HasPrefix("a"), cli.HasSuffix("z"))
	if err := ordered("b"); err == nil || err.Error() != `must start with "a"` {
		t.Errorf("All(b) = %v, want first rule error", err)
	}
	if err := ordered("ab"); err == nil || err.Error() != `must end with "z"` {
		t.Errorf("All(ab) = %v, want second rule error", err)
	}

	nilRule := cli.All[string](nil)
	if err := nilRule("x"); err == nil || err.Error() != "validator cannot be nil" {
		t.Errorf("All(nil) = %v, want validator cannot be nil", err)
	}
}

func TestDefaultValidatorsWithCLI(t *testing.T) {
	newApp := func() cli.App {
		return cli.App{
			Name: "tool",
			Flags: cli.Flags{
				cli.String("name", "name", cli.Validate(cli.All(
					cli.NonEmpty(),
					cli.Alphanumeric(),
					cli.MaxLen(5),
				))),
				cli.Int("count", "count", cli.Default("2"), cli.Validate(cli.IntRange(1, 4))),
				cli.Duration("timeout", "timeout", cli.Validate(cli.DurationMin(time.Second))),
				cli.StringList("tag", "tag", cli.Validate(cli.All(
					cli.MinItems(1),
					cli.Each(cli.Alphanumeric()),
					cli.Unique(),
				))),
			},
			Run: func(ctx context.Context, a cli.Args) error { return nil },
		}
	}

	code, stdout, stderr := execute(t, newApp(),
		"--name", "Ada",
		"--count", "3",
		"--timeout", "5s",
		"--tag", "a",
		"--tag", "b",
	)
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("valid invocation: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	tests := []struct {
		name string
		argv []string
		want string
	}{
		{
			name: "name",
			argv: []string{"--name", "Ada!"},
			want: "error: invalid value \"Ada!\" for --name: must be alphanumeric\nusage: tool [--name NAME]",
		},
		{
			name: "count",
			argv: []string{"--name", "Ada", "--count", "5"},
			want: "error: invalid value \"5\" for --count: must be between 1 and 4\nusage: tool [--name NAME]",
		},
		{
			name: "timeout",
			argv: []string{"--name", "Ada", "--timeout", "500ms"},
			want: "error: invalid value \"500ms\" for --timeout: must be at least 1s\nusage: tool [--name NAME]",
		},
		{
			name: "tag duplicate",
			argv: []string{"--name", "Ada", "--tag", "a", "--tag", "a"},
			want: "error: invalid value \"a,a\" for --tag: must not contain duplicate \"a\"\nusage: tool [--name NAME]",
		},
		{
			name: "tag item",
			argv: []string{"--name", "Ada", "--tag", "ok", "--tag", "bad!"},
			want: "error: invalid value \"ok,bad!\" for --tag: item 2 (\"bad!\"): must be alphanumeric\nusage: tool [--name NAME]",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := execute(t, newApp(), tc.argv...)
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.HasPrefix(stderr, tc.want) {
				t.Errorf("stderr = %q, want prefix %q", stderr, tc.want)
			}
		})
	}

	badDefault := cli.App{
		Name: "tool",
		Flags: cli.Flags{
			cli.Int("count", "count", cli.Default("5"), cli.Validate(cli.IntRange(1, 4))),
		},
		Run: func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, _, stderr = execute(t, badDefault)
	if code != 1 || !strings.Contains(stderr, `invalid default "5": must be between 1 and 4`) {
		t.Errorf("bad default: code=%d stderr=%q", code, stderr)
	}
}
