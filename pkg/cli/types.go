package cli

import "time"

// NonEmptyString requires at least one character.
type NonEmptyString string

func (NonEmptyString) Rules(r *StringRules) { r.NonEmpty() }

// NonBlankString rejects empty and whitespace-only values.
type NonBlankString string

func (NonBlankString) Rules(r *StringRules) { r.NotBlank() }

// AlphanumericString requires letters and digits only.
type AlphanumericString string

func (AlphanumericString) Rules(r *StringRules) { r.Alphanumeric() }

// AlphaString requires letters only.
type AlphaString string

func (AlphaString) Rules(r *StringRules) { r.Alpha() }

// NumericString requires digits only.
type NumericString string

func (NumericString) Rules(r *StringRules) { r.Numeric() }

// Slug is lowercase letters and digits separated by single hyphens.
type Slug string

func (Slug) Rules(r *StringRules) {
	r.Pattern(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
}

// Identifier starts with a letter or underscore, followed by letters, digits,
// underscores, or hyphens.
type Identifier string

func (Identifier) Rules(r *StringRules) {
	r.Pattern(`^[A-Za-z_][A-Za-z0-9_-]*$`)
}

// PositiveInt requires a value of at least 1.
type PositiveInt int

func (PositiveInt) Rules(r *IntRules) { r.Min(1) }

// NonNegativeInt requires a value of at least 0.
type NonNegativeInt int

func (NonNegativeInt) Rules(r *IntRules) { r.Min(0) }

// Port requires a TCP or UDP port number from 1 to 65535.
type Port int

func (Port) Rules(r *IntRules) { r.Range(1, 65535) }

// Percent requires a value from 0 to 100.
type Percent int

func (Percent) Rules(r *IntRules) { r.Range(0, 100) }

// PositiveDuration requires a duration of at least 1ns.
type PositiveDuration time.Duration

func (PositiveDuration) Rules(r *DurationRules) { r.Min(time.Nanosecond) }

// NonBlankStringList requires at least one item and no blank items.
type NonBlankStringList []string

func (NonBlankStringList) Rules(r *StringListRules) {
	r.MinItems(1).Each(NotBlank())
}

// UniqueStrings requires that no item repeats.
type UniqueStrings []string

func (UniqueStrings) Rules(r *StringListRules) { r.Unique() }

// Name requires a non-blank value of at most 64 characters.
type Name string

func (Name) Rules(r *StringRules) {
	r.NotBlank().MaxLen(64)
}

// Timeout is a duration with a 30s default and a 1s minimum.
type Timeout time.Duration

func (Timeout) Default() string { return "30s" }
func (Timeout) Rules(r *DurationRules) {
	r.Min(time.Second)
}

// Host requires a non-blank hostname or IP address of at most 253 characters.
type Host string

func (Host) Rules(r *StringRules) {
	r.NotBlank().NoWhitespace().MaxLen(253)
}

// Help is a boolean flag type for an app-defined help toggle. The built-in -h
// and --help flags are automatic, and the flag name "help" is reserved.
type Help bool
