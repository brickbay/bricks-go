package cli

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// All combines validators for the same flag type. Rules run in order and the
// first error is returned.
func All[T any](rules ...func(T) error) func(T) error {
	copied := append([]func(T) error(nil), rules...)
	return func(value T) error {
		for _, rule := range copied {
			if rule == nil {
				return errors.New("validator cannot be nil")
			}
			if err := rule(value); err != nil {
				return err
			}
		}
		return nil
	}
}

// NonEmpty rejects the empty string.
func NonEmpty() func(string) error {
	return func(s string) error {
		if s == "" {
			return errors.New("must not be empty")
		}
		return nil
	}
}

// NotBlank rejects strings containing only whitespace.
func NotBlank() func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("must not be blank")
		}
		return nil
	}
}

// Alphanumeric requires at least one character and only letters and digits.
func Alphanumeric() func(string) error {
	return func(s string) error {
		if s == "" {
			return errors.New("must be alphanumeric")
		}
		for _, r := range s {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				return errors.New("must be alphanumeric")
			}
		}
		return nil
	}
}

// Alpha requires at least one character and only letters.
func Alpha() func(string) error {
	return func(s string) error {
		if s == "" {
			return errors.New("must contain only letters")
		}
		for _, r := range s {
			if !unicode.IsLetter(r) {
				return errors.New("must contain only letters")
			}
		}
		return nil
	}
}

// Numeric requires at least one character and only digits.
func Numeric() func(string) error {
	return func(s string) error {
		if s == "" {
			return errors.New("must contain only digits")
		}
		for _, r := range s {
			if !unicode.IsDigit(r) {
				return errors.New("must contain only digits")
			}
		}
		return nil
	}
}

// MinLen requires at least n characters, counted as Unicode code points.
func MinLen(n int) func(string) error {
	msg := "must be at least " + plural(n, "character")
	return func(s string) error {
		if utf8.RuneCountInString(s) < n {
			return errors.New(msg)
		}
		return nil
	}
}

// MaxLen requires at most n characters, counted as Unicode code points.
func MaxLen(n int) func(string) error {
	msg := "must be at most " + plural(n, "character")
	return func(s string) error {
		if utf8.RuneCountInString(s) > n {
			return errors.New(msg)
		}
		return nil
	}
}

// ExactLen requires exactly n characters, counted as Unicode code points.
func ExactLen(n int) func(string) error {
	msg := "must be exactly " + plural(n, "character")
	return func(s string) error {
		if utf8.RuneCountInString(s) != n {
			return errors.New(msg)
		}
		return nil
	}
}

// Match requires the string to match re.
func Match(re *regexp.Regexp) func(string) error {
	if re == nil {
		return func(string) error { return errors.New("pattern is not configured") }
	}
	msg := "must match " + re.String()
	return func(s string) error {
		if !re.MatchString(s) {
			return errors.New(msg)
		}
		return nil
	}
}

// OneOf requires the string to be one of the allowed values.
func OneOf(allowed ...string) func(string) error {
	set := make(map[string]struct{}, len(allowed))
	for _, value := range allowed {
		set[value] = struct{}{}
	}
	msg := "must be one of the allowed values"
	if len(allowed) > 0 {
		quoted := make([]string, len(allowed))
		for i, value := range allowed {
			quoted[i] = strconv.Quote(value)
		}
		msg = "must be one of: " + strings.Join(quoted, ", ")
	}
	return func(s string) error {
		if _, ok := set[s]; !ok {
			return errors.New(msg)
		}
		return nil
	}
}

// HasPrefix requires the string to start with prefix.
func HasPrefix(prefix string) func(string) error {
	msg := fmt.Sprintf("must start with %q", prefix)
	return func(s string) error {
		if !strings.HasPrefix(s, prefix) {
			return errors.New(msg)
		}
		return nil
	}
}

// HasSuffix requires the string to end with suffix.
func HasSuffix(suffix string) func(string) error {
	msg := fmt.Sprintf("must end with %q", suffix)
	return func(s string) error {
		if !strings.HasSuffix(s, suffix) {
			return errors.New(msg)
		}
		return nil
	}
}

// NoWhitespace rejects strings containing any whitespace character.
func NoWhitespace() func(string) error {
	return func(s string) error {
		for _, r := range s {
			if unicode.IsSpace(r) {
				return errors.New("must not contain whitespace")
			}
		}
		return nil
	}
}

// IntMin requires n >= min.
func IntMin(min int) func(int) error {
	msg := fmt.Sprintf("must be at least %d", min)
	return func(n int) error {
		if n < min {
			return errors.New(msg)
		}
		return nil
	}
}

// IntMax requires n <= max.
func IntMax(max int) func(int) error {
	msg := fmt.Sprintf("must be at most %d", max)
	return func(n int) error {
		if n > max {
			return errors.New(msg)
		}
		return nil
	}
}

// IntRange requires min <= n <= max.
func IntRange(min, max int) func(int) error {
	msg := fmt.Sprintf("must be between %d and %d", min, max)
	return func(n int) error {
		if n < min || n > max {
			return errors.New(msg)
		}
		return nil
	}
}

// DurationMin requires d >= min.
func DurationMin(min time.Duration) func(time.Duration) error {
	msg := fmt.Sprintf("must be at least %s", min)
	return func(d time.Duration) error {
		if d < min {
			return errors.New(msg)
		}
		return nil
	}
}

// DurationMax requires d <= max.
func DurationMax(max time.Duration) func(time.Duration) error {
	msg := fmt.Sprintf("must be at most %s", max)
	return func(d time.Duration) error {
		if d > max {
			return errors.New(msg)
		}
		return nil
	}
}

// DurationRange requires min <= d <= max.
func DurationRange(min, max time.Duration) func(time.Duration) error {
	msg := fmt.Sprintf("must be between %s and %s", min, max)
	return func(d time.Duration) error {
		if d < min || d > max {
			return errors.New(msg)
		}
		return nil
	}
}

// MinItems requires at least n list items.
func MinItems(n int) func([]string) error {
	msg := "must contain at least " + plural(n, "item")
	return func(values []string) error {
		if len(values) < n {
			return errors.New(msg)
		}
		return nil
	}
}

// MaxItems requires at most n list items.
func MaxItems(n int) func([]string) error {
	msg := "must contain at most " + plural(n, "item")
	return func(values []string) error {
		if len(values) > n {
			return errors.New(msg)
		}
		return nil
	}
}

// Each applies check to every item, reporting the 1-based position and the
// offending value.
func Each(check func(string) error) func([]string) error {
	if check == nil {
		return func([]string) error { return errors.New("item validator cannot be nil") }
	}
	return func(values []string) error {
		for i, value := range values {
			if err := check(value); err != nil {
				return fmt.Errorf("item %d (%q): %v", i+1, value, err)
			}
		}
		return nil
	}
}

// Unique rejects duplicate list items, reporting the first duplicate.
func Unique() func([]string) error {
	return func(values []string) error {
		seen := make(map[string]struct{}, len(values))
		for _, value := range values {
			if _, ok := seen[value]; ok {
				return fmt.Errorf("must not contain duplicate %q", value)
			}
			seen[value] = struct{}{}
		}
		return nil
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
