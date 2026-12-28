package cli

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// StringRules is the chainable validator builder passed to Rules methods on
// string-backed field types.
type StringRules struct {
	rules []func(string) error
	err   error
}

func (r *StringRules) setErr(err error) *StringRules {
	if r.err == nil {
		r.err = err
	}
	return r
}

func (r *StringRules) add(rule func(string) error) *StringRules {
	if rule == nil {
		return r.setErr(errors.New("validator cannot be nil"))
	}
	r.rules = append(r.rules, rule)
	return r
}

func (r *StringRules) NonEmpty() *StringRules     { return r.add(NonEmpty()) }
func (r *StringRules) NotBlank() *StringRules     { return r.add(NotBlank()) }
func (r *StringRules) Alphanumeric() *StringRules { return r.add(Alphanumeric()) }
func (r *StringRules) Alpha() *StringRules        { return r.add(Alpha()) }
func (r *StringRules) Numeric() *StringRules      { return r.add(Numeric()) }
func (r *StringRules) NoWhitespace() *StringRules { return r.add(NoWhitespace()) }
func (r *StringRules) Prefix(prefix string) *StringRules {
	return r.add(HasPrefix(prefix))
}
func (r *StringRules) Suffix(suffix string) *StringRules {
	return r.add(HasSuffix(suffix))
}
func (r *StringRules) OneOf(values ...string) *StringRules {
	return r.add(OneOf(values...))
}
func (r *StringRules) Custom(fn func(string) error) *StringRules {
	return r.add(fn)
}

func (r *StringRules) MinLen(n int) *StringRules {
	if n < 0 {
		return r.setErr(errors.New("minlen must be non-negative"))
	}
	return r.add(MinLen(n))
}

func (r *StringRules) MaxLen(n int) *StringRules {
	if n < 0 {
		return r.setErr(errors.New("maxlen must be non-negative"))
	}
	return r.add(MaxLen(n))
}

func (r *StringRules) Len(n int) *StringRules {
	if n < 0 {
		return r.setErr(errors.New("len must be non-negative"))
	}
	return r.add(ExactLen(n))
}

func (r *StringRules) Match(re *regexp.Regexp) *StringRules {
	if re == nil {
		return r.setErr(errors.New("match pattern cannot be nil"))
	}
	return r.add(Match(re))
}

func (r *StringRules) Pattern(pattern string) *StringRules {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return r.setErr(fmt.Errorf("pattern %q: %v", pattern, err))
	}
	return r.add(Match(re))
}

func (r *StringRules) options() ([]Option, error) {
	if r.err != nil {
		return nil, r.err
	}
	opts := make([]Option, len(r.rules))
	for i, rule := range r.rules {
		opts[i] = Validate(rule)
	}
	return opts, nil
}

// IntRules is the chainable validator builder passed to Rules methods on
// int-backed field types.
type IntRules struct {
	rules []func(int) error
	err   error
}

func (r *IntRules) setErr(err error) *IntRules {
	if r.err == nil {
		r.err = err
	}
	return r
}

func (r *IntRules) add(rule func(int) error) *IntRules {
	if rule == nil {
		return r.setErr(errors.New("validator cannot be nil"))
	}
	r.rules = append(r.rules, rule)
	return r
}

func (r *IntRules) Min(n int) *IntRules { return r.add(IntMin(n)) }
func (r *IntRules) Max(n int) *IntRules { return r.add(IntMax(n)) }
func (r *IntRules) Range(min, max int) *IntRules {
	if min > max {
		return r.setErr(errors.New("range min must not be greater than max"))
	}
	return r.add(IntRange(min, max))
}
func (r *IntRules) Custom(fn func(int) error) *IntRules { return r.add(fn) }

func (r *IntRules) options() ([]Option, error) {
	if r.err != nil {
		return nil, r.err
	}
	opts := make([]Option, len(r.rules))
	for i, rule := range r.rules {
		opts[i] = Validate(rule)
	}
	return opts, nil
}

// DurationRules is the chainable validator builder passed to Rules methods on
// duration field types.
type DurationRules struct {
	rules []func(time.Duration) error
	err   error
}

func (r *DurationRules) setErr(err error) *DurationRules {
	if r.err == nil {
		r.err = err
	}
	return r
}

func (r *DurationRules) add(rule func(time.Duration) error) *DurationRules {
	if rule == nil {
		return r.setErr(errors.New("validator cannot be nil"))
	}
	r.rules = append(r.rules, rule)
	return r
}

func (r *DurationRules) Min(d time.Duration) *DurationRules { return r.add(DurationMin(d)) }
func (r *DurationRules) Max(d time.Duration) *DurationRules { return r.add(DurationMax(d)) }
func (r *DurationRules) Range(min, max time.Duration) *DurationRules {
	if min > max {
		return r.setErr(errors.New("range min must not be greater than max"))
	}
	return r.add(DurationRange(min, max))
}
func (r *DurationRules) Custom(fn func(time.Duration) error) *DurationRules {
	return r.add(fn)
}

func (r *DurationRules) options() ([]Option, error) {
	if r.err != nil {
		return nil, r.err
	}
	opts := make([]Option, len(r.rules))
	for i, rule := range r.rules {
		opts[i] = Validate(rule)
	}
	return opts, nil
}

// StringListRules is the chainable validator builder passed to Rules methods
// on string-list field types.
type StringListRules struct {
	rules []func([]string) error
	err   error
}

func (r *StringListRules) setErr(err error) *StringListRules {
	if r.err == nil {
		r.err = err
	}
	return r
}

func (r *StringListRules) add(rule func([]string) error) *StringListRules {
	if rule == nil {
		return r.setErr(errors.New("validator cannot be nil"))
	}
	r.rules = append(r.rules, rule)
	return r
}

func (r *StringListRules) MinItems(n int) *StringListRules {
	if n < 0 {
		return r.setErr(errors.New("minitems must be non-negative"))
	}
	return r.add(MinItems(n))
}

func (r *StringListRules) MaxItems(n int) *StringListRules {
	if n < 0 {
		return r.setErr(errors.New("maxitems must be non-negative"))
	}
	return r.add(MaxItems(n))
}

func (r *StringListRules) Unique() *StringListRules { return r.add(Unique()) }
func (r *StringListRules) Each(check func(string) error) *StringListRules {
	if check == nil {
		return r.setErr(errors.New("item validator cannot be nil"))
	}
	return r.add(Each(check))
}
func (r *StringListRules) Custom(fn func([]string) error) *StringListRules {
	return r.add(fn)
}

func (r *StringListRules) options() ([]Option, error) {
	if r.err != nil {
		return nil, r.err
	}
	opts := make([]Option, len(r.rules))
	for i, rule := range r.rules {
		opts[i] = Validate(rule)
	}
	return opts, nil
}
