package cli

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var durationType = reflect.TypeOf(time.Duration(0))

type structBinding struct {
	dst    reflect.Value
	fields []structFieldBinding
}

type structFieldBinding struct {
	name      string
	index     int
	kind      flagKind
	fieldType reflect.Type
}

func (b *structBinding) bind(args *Args) error {
	for _, fb := range b.fields {
		field := b.dst.Field(fb.index)
		value, ok := args.values[fb.name]
		if !ok {
			return fmt.Errorf("field %q has no parsed value", fb.name)
		}
		switch fb.kind {
		case kindBool:
			v, ok := value.(bool)
			if !ok {
				return fmt.Errorf("field %q: expected bool value, got %T", fb.name, value)
			}
			field.SetBool(v)
		case kindInt:
			v, ok := value.(int)
			if !ok {
				return fmt.Errorf("field %q: expected int value, got %T", fb.name, value)
			}
			field.SetInt(int64(v))
		case kindDuration:
			v, ok := value.(time.Duration)
			if !ok {
				return fmt.Errorf("field %q: expected duration value, got %T", fb.name, value)
			}
			field.SetInt(int64(v))
		case kindString, kindPath, kindSecret:
			v, ok := value.(string)
			if !ok {
				return fmt.Errorf("field %q: expected string value, got %T", fb.name, value)
			}
			field.SetString(v)
		case kindStringList:
			values, ok := value.([]string)
			if !ok {
				return fmt.Errorf("field %q: expected string list value, got %T", fb.name, value)
			}
			list := reflect.MakeSlice(fb.fieldType, len(values), len(values))
			for i, item := range values {
				list.Index(i).SetString(item)
			}
			field.Set(list)
		default:
			return fmt.Errorf("field %q: unsupported flag kind", fb.name)
		}
	}
	return nil
}

type fieldOptions struct {
	name        string
	short       string
	placeholder string
	required    bool
	hidden      bool
	kind        string
}

func buildInputFlags(inputs any) (Flags, *structBinding, error) {
	rv := reflect.ValueOf(inputs)
	if !rv.IsValid() || rv.Kind() != reflect.Pointer || rv.IsNil() {
		return nil, nil, errors.New("Inputs must be a non-nil pointer to a struct")
	}
	elem := rv.Elem()
	if elem.Kind() != reflect.Struct {
		return nil, nil, errors.New("Inputs must be a pointer to a struct")
	}
	typ := elem.Type()
	flags := make(Flags, 0, typ.NumField())
	binding := &structBinding{dst: elem}
	for i := 0; i < typ.NumField(); i++ {
		sf := typ.Field(i)
		if sf.PkgPath != "" {
			continue
		}
		tag := strings.TrimSpace(sf.Tag.Get("cli"))
		if tag == "-" {
			continue
		}
		if sf.Anonymous {
			return nil, nil, fmt.Errorf("field %s: embedded fields are not supported; mark it cli:\"-\" or list fields directly", sf.Name)
		}
		opts, skip, err := parseFieldOptions(sf, sf.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("field %s: %w", sf.Name, err)
		}
		if skip {
			continue
		}
		flag, kind, err := buildStructFlag(sf, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("field %s: %w", sf.Name, err)
		}
		flags = append(flags, flag)
		binding.fields = append(binding.fields, structFieldBinding{
			name:      flag.name,
			index:     i,
			kind:      kind,
			fieldType: sf.Type,
		})
	}
	return flags, binding, nil
}

func parseFieldOptions(sf reflect.StructField, fieldName string) (fieldOptions, bool, error) {
	opts := fieldOptions{name: kebabCase(fieldName)}
	tag := strings.TrimSpace(sf.Tag.Get("cli"))
	if tag == "-" {
		return opts, true, nil
	}
	if strings.Contains(tag, ",") {
		return opts, false, errors.New("cli tag takes only a flag name; use separate short, kind, default, usage, and validate tags")
	}
	if tag != "" {
		opts.name = tag
	}
	if short := sf.Tag.Get("short"); short != "" {
		opts.short = short
	}
	if raw, ok := sf.Tag.Lookup("kind"); ok {
		kind := strings.TrimSpace(raw)
		switch kind {
		case "", "string":
		case "path", "secret":
			opts.kind = kind
		default:
			return opts, false, fmt.Errorf("unknown kind %q (use string, path, or secret)", kind)
		}
	}
	if placeholder, ok := sf.Tag.Lookup("placeholder"); ok {
		if placeholder == "" {
			return opts, false, errors.New("placeholder tag must not be empty")
		}
		opts.placeholder = placeholder
	}
	if raw, ok := sf.Tag.Lookup("hidden"); ok {
		value, err := parseTagBool(raw)
		if err != nil {
			return opts, false, fmt.Errorf("hidden: %w", err)
		}
		opts.hidden = value
	}
	if raw, ok := sf.Tag.Lookup("required"); ok {
		value, err := parseTagBool(raw)
		if err != nil {
			return opts, false, fmt.Errorf("required: %w", err)
		}
		opts.required = value
	}
	return opts, false, nil
}

func parseTagBool(raw string) (bool, error) {
	if raw == "" {
		return true, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%q must be true or false", raw)
	}
	return value, nil
}

func buildStructFlag(sf reflect.StructField, opts fieldOptions) (Flag, flagKind, error) {
	t := sf.Type
	kind, err := fieldKind(t, opts.kind)
	if err != nil {
		return Flag{}, 0, err
	}
	usage := sf.Tag.Get("usage")
	if usage == "" {
		usage = sf.Tag.Get("help")
	}
	flagOpts := make([]Option, 0, 8)
	if opts.short != "" {
		flagOpts = append(flagOpts, Short(opts.short))
	}
	if opts.placeholder != "" {
		flagOpts = append(flagOpts, Placeholder(opts.placeholder))
	}
	if opts.hidden {
		flagOpts = append(flagOpts, Hidden())
	}
	if def, ok := sf.Tag.Lookup("default"); ok {
		flagOpts = append(flagOpts, Default(def))
	} else if def, ok := typeDefault(t); ok {
		flagOpts = append(flagOpts, Default(def))
	}
	ruleOpts, err := typeRuleOptions(t, kind)
	if err != nil {
		return Flag{}, 0, fmt.Errorf("Rules method: %w", err)
	}
	validateOpts, validateRequired, err := parseValidateTag(kind, sf.Tag.Get("validate"))
	if err != nil {
		return Flag{}, 0, fmt.Errorf("validate tag: %w", err)
	}
	if opts.required || validateRequired {
		flagOpts = append(flagOpts, Required())
	}
	flagOpts = append(flagOpts, ruleOpts...)
	flagOpts = append(flagOpts, validateOpts...)

	var flag Flag
	switch kind {
	case kindBool:
		flag = Bool(opts.name, usage, flagOpts...)
	case kindInt:
		flag = Int(opts.name, usage, flagOpts...)
	case kindDuration:
		flag = Duration(opts.name, usage, flagOpts...)
	case kindStringList:
		flag = StringList(opts.name, usage, flagOpts...)
	case kindPath:
		flag = Path(opts.name, usage, flagOpts...)
	case kindSecret:
		flag = Secret(opts.name, usage, flagOpts...)
	default:
		flag = String(opts.name, usage, flagOpts...)
	}
	return flag, kind, nil
}

func fieldKind(t reflect.Type, kindOverride string) (flagKind, error) {
	var kind flagKind
	switch {
	case t == durationType:
		kind = kindDuration
	case t.Kind() == reflect.String:
		kind = kindString
	case t.Kind() == reflect.Bool:
		kind = kindBool
	case t.Kind() == reflect.Int:
		kind = kindInt
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.String:
		kind = kindStringList
	case hasDurationRuleMethod(t):
		kind = kindDuration
	default:
		return 0, fmt.Errorf("unsupported type %s (use string, bool, int, time.Duration, or []string)", t)
	}
	if kind != kindString {
		if kindOverride != "" {
			return 0, fmt.Errorf("kind %q only applies to string fields", kindOverride)
		}
		return kind, nil
	}
	switch kindOverride {
	case "", "string":
		return kindString, nil
	case "path":
		return kindPath, nil
	case "secret":
		return kindSecret, nil
	default:
		return 0, fmt.Errorf("unknown kind %q (use string, path, or secret)", kindOverride)
	}
}

func typeDefault(t reflect.Type) (string, bool) {
	if value := reflect.Zero(t); value.IsValid() && value.CanInterface() {
		if provider, ok := value.Interface().(interface{ Default() string }); ok {
			return provider.Default(), true
		}
	}
	if ptr := reflect.New(t); ptr.CanInterface() {
		if provider, ok := ptr.Interface().(interface{ Default() string }); ok {
			return provider.Default(), true
		}
	}
	return "", false
}

func rulesReceiver(t reflect.Type, match func(any) bool) (any, bool) {
	if value := reflect.Zero(t); value.IsValid() && value.CanInterface() {
		if v := value.Interface(); match(v) {
			return v, true
		}
	}
	if ptr := reflect.New(t); ptr.CanInterface() {
		if v := ptr.Interface(); match(v) {
			return v, true
		}
	}
	return nil, false
}

func hasStringRuleMethod(t reflect.Type) bool {
	_, ok := rulesReceiver(t, func(v any) bool {
		_, ok := v.(interface{ Rules(*StringRules) })
		return ok
	})
	return ok
}

func hasIntRuleMethod(t reflect.Type) bool {
	_, ok := rulesReceiver(t, func(v any) bool {
		_, ok := v.(interface{ Rules(*IntRules) })
		return ok
	})
	return ok
}

func hasDurationRuleMethod(t reflect.Type) bool {
	_, ok := rulesReceiver(t, func(v any) bool {
		_, ok := v.(interface{ Rules(*DurationRules) })
		return ok
	})
	return ok
}

func hasStringListRuleMethod(t reflect.Type) bool {
	_, ok := rulesReceiver(t, func(v any) bool {
		_, ok := v.(interface{ Rules(*StringListRules) })
		return ok
	})
	return ok
}

func hasAnyRuleMethod(t reflect.Type) bool {
	return hasStringRuleMethod(t) || hasIntRuleMethod(t) || hasDurationRuleMethod(t) || hasStringListRuleMethod(t)
}

func typeRuleOptions(t reflect.Type, kind flagKind) ([]Option, error) {
	switch kind {
	case kindString, kindPath, kindSecret:
		impl, ok := rulesReceiver(t, func(v any) bool {
			_, ok := v.(interface{ Rules(*StringRules) })
			return ok
		})
		if !ok {
			if hasAnyRuleMethod(t) {
				return nil, errors.New("Rules method does not match flag type")
			}
			return nil, nil
		}
		builder := &StringRules{}
		impl.(interface{ Rules(*StringRules) }).Rules(builder)
		return builder.options()
	case kindInt:
		impl, ok := rulesReceiver(t, func(v any) bool {
			_, ok := v.(interface{ Rules(*IntRules) })
			return ok
		})
		if !ok {
			if hasAnyRuleMethod(t) {
				return nil, errors.New("Rules method does not match flag type")
			}
			return nil, nil
		}
		builder := &IntRules{}
		impl.(interface{ Rules(*IntRules) }).Rules(builder)
		return builder.options()
	case kindDuration:
		impl, ok := rulesReceiver(t, func(v any) bool {
			_, ok := v.(interface{ Rules(*DurationRules) })
			return ok
		})
		if !ok {
			if hasAnyRuleMethod(t) {
				return nil, errors.New("Rules method does not match flag type")
			}
			return nil, nil
		}
		builder := &DurationRules{}
		impl.(interface{ Rules(*DurationRules) }).Rules(builder)
		return builder.options()
	case kindStringList:
		impl, ok := rulesReceiver(t, func(v any) bool {
			_, ok := v.(interface{ Rules(*StringListRules) })
			return ok
		})
		if !ok {
			if hasAnyRuleMethod(t) {
				return nil, errors.New("Rules method does not match flag type")
			}
			return nil, nil
		}
		builder := &StringListRules{}
		impl.(interface{ Rules(*StringListRules) }).Rules(builder)
		return builder.options()
	default:
		if hasAnyRuleMethod(t) {
			return nil, errors.New("Rules method is not supported for bool fields")
		}
		return nil, nil
	}
}

func parseValidateTag(kind flagKind, tag string) ([]Option, bool, error) {
	if strings.TrimSpace(tag) == "" {
		return nil, false, nil
	}
	var opts []Option
	required := false
	for _, raw := range strings.Split(tag, ",") {
		rule := strings.TrimSpace(raw)
		if rule == "" {
			continue
		}
		key, value, hasValue := splitRule(rule)
		if key == "required" {
			if hasValue {
				return nil, false, errors.New("required does not take a value")
			}
			required = true
			continue
		}
		switch kind {
		case kindString, kindPath, kindSecret:
			fn, err := parseStringRule(key, value, hasValue)
			if err != nil {
				return nil, false, err
			}
			opts = append(opts, Validate(fn))
		case kindInt:
			fn, err := parseIntRule(key, value, hasValue)
			if err != nil {
				return nil, false, err
			}
			opts = append(opts, Validate(fn))
		case kindDuration:
			fn, err := parseDurationRule(key, value, hasValue)
			if err != nil {
				return nil, false, err
			}
			opts = append(opts, Validate(fn))
		case kindStringList:
			fn, err := parseListRule(key, value, hasValue)
			if err != nil {
				return nil, false, err
			}
			opts = append(opts, Validate(fn))
		case kindBool:
			return nil, false, fmt.Errorf("rule %q does not apply to bool fields", rule)
		default:
			return nil, false, fmt.Errorf("rule %q is not supported", rule)
		}
	}
	return opts, required, nil
}

func parseStringRule(key, value string, hasValue bool) (func(string) error, error) {
	noValue := func(rule func(string) error) (func(string) error, error) {
		if hasValue {
			return nil, fmt.Errorf("%s does not take a value", key)
		}
		return rule, nil
	}
	needValue := func() (string, error) {
		if !hasValue || value == "" {
			return "", fmt.Errorf("%s requires a non-empty value", key)
		}
		return value, nil
	}
	switch key {
	case "nonempty":
		return noValue(NonEmpty())
	case "notblank":
		return noValue(NotBlank())
	case "alphanumeric":
		return noValue(Alphanumeric())
	case "alpha":
		return noValue(Alpha())
	case "numeric":
		return noValue(Numeric())
	case "nowhitespace":
		return noValue(NoWhitespace())
	case "minlen", "maxlen", "len":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%s=%q must be a non-negative integer", key, raw)
		}
		switch key {
		case "minlen":
			return MinLen(n), nil
		case "maxlen":
			return MaxLen(n), nil
		default:
			return ExactLen(n), nil
		}
	case "match":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		re, err := regexp.Compile(raw)
		if err != nil {
			return nil, fmt.Errorf("match=%q: %v", raw, err)
		}
		return Match(re), nil
	case "oneof":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		return OneOf(strings.Split(raw, "|")...), nil
	case "prefix":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		return HasPrefix(raw), nil
	case "suffix":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		return HasSuffix(raw), nil
	default:
		return nil, fmt.Errorf("unknown string validator %q", key)
	}
}

func parseIntRule(key, value string, hasValue bool) (func(int) error, error) {
	needValue := func() (string, error) {
		if !hasValue || value == "" {
			return "", fmt.Errorf("%s requires a non-empty value", key)
		}
		return value, nil
	}
	switch key {
	case "min", "max":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("%s=%q must be an integer", key, raw)
		}
		if key == "min" {
			return IntMin(n), nil
		}
		return IntMax(n), nil
	case "range":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		min, max, err := parseIntRange(raw)
		if err != nil {
			return nil, err
		}
		return IntRange(min, max), nil
	default:
		return nil, fmt.Errorf("unknown int validator %q", key)
	}
}

func parseIntRange(raw string) (int, int, error) {
	parts := strings.Split(raw, "..")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("range must be MIN..MAX, got %q", raw)
	}
	min, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, fmt.Errorf("range %q has an invalid minimum", raw)
	}
	max, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, fmt.Errorf("range %q has an invalid maximum", raw)
	}
	if min > max {
		return 0, 0, fmt.Errorf("range %q has min greater than max", raw)
	}
	return min, max, nil
}

func parseDurationRule(key, value string, hasValue bool) (func(time.Duration) error, error) {
	needValue := func() (string, error) {
		if !hasValue || value == "" {
			return "", fmt.Errorf("%s requires a non-empty value", key)
		}
		return value, nil
	}
	switch key {
	case "min", "max":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		d, err := time.ParseDuration(raw)
		if err != nil {
			return nil, fmt.Errorf("%s=%q is not a duration", key, raw)
		}
		if key == "min" {
			return DurationMin(d), nil
		}
		return DurationMax(d), nil
	case "range":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		parts := strings.Split(raw, "..")
		if len(parts) != 2 {
			return nil, fmt.Errorf("range must be MIN..MAX, got %q", raw)
		}
		min, err := time.ParseDuration(parts[0])
		if err != nil {
			return nil, fmt.Errorf("range %q has an invalid minimum", raw)
		}
		max, err := time.ParseDuration(parts[1])
		if err != nil {
			return nil, fmt.Errorf("range %q has an invalid maximum", raw)
		}
		if min > max {
			return nil, fmt.Errorf("range %q has min greater than max", raw)
		}
		return DurationRange(min, max), nil
	default:
		return nil, fmt.Errorf("unknown duration validator %q", key)
	}
}

func parseListRule(key, value string, hasValue bool) (func([]string) error, error) {
	noValue := func(rule func([]string) error) (func([]string) error, error) {
		if hasValue {
			return nil, fmt.Errorf("%s does not take a value", key)
		}
		return rule, nil
	}
	needValue := func() (string, error) {
		if !hasValue || value == "" {
			return "", fmt.Errorf("%s requires a non-empty value", key)
		}
		return value, nil
	}
	switch key {
	case "minitems", "maxitems":
		raw, err := needValue()
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%s=%q must be a non-negative integer", key, raw)
		}
		if key == "minitems" {
			return MinItems(n), nil
		}
		return MaxItems(n), nil
	case "unique":
		return noValue(Unique())
	case "each":
		if !hasValue || value == "" {
			return nil, errors.New("each requires a string rule")
		}
		innerKey, innerValue, innerHasValue := splitRule(value)
		fn, err := parseStringRule(innerKey, innerValue, innerHasValue)
		if err != nil {
			return nil, fmt.Errorf("each=%s: %w", value, err)
		}
		return Each(fn), nil
	default:
		return nil, fmt.Errorf("unknown list validator %q", key)
	}
}

func splitRule(s string) (key, value string, hasValue bool) {
	if i := strings.IndexByte(s, '='); i >= 0 {
		return strings.TrimSpace(s[:i]), s[i+1:], true
	}
	return strings.TrimSpace(s), "", false
}

func kebabCase(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || nextLower {
					b.WriteByte('-')
				}
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
