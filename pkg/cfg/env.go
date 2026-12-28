package cfg

import "strings"

// EnvOption configures Env.
type EnvOption func(*envOptions)

type envOptions struct {
	prefix string
}

// EnvPrefix filters environment entries by an exact, case-sensitive prefix
// and strips it before mapping the key.
func EnvPrefix(prefix string) EnvOption {
	return func(o *envOptions) { o.prefix = prefix }
}

// Env builds a layer named "env" from KEY=VALUE entries such as os.Environ().
// Entries without "=" are skipped, and entries outside the configured prefix
// are ignored when a prefix is set. Each kept key is lowercased with the
// prefix removed and every "_" replaced by ".", so APP_SERVER_PORT becomes
// server.port. An entry whose mapped key is empty is skipped. Values are kept
// verbatim, including empty values, and a later duplicate key wins.
func Env(environ []string, opts ...EnvOption) Layer {
	var options envOptions
	for _, opt := range opts {
		opt(&options)
	}
	values := make(map[string]string)
	for _, entry := range environ {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if options.prefix != "" {
			if !strings.HasPrefix(key, options.prefix) {
				continue
			}
			key = strings.TrimPrefix(key, options.prefix)
		}
		key = strings.ToLower(strings.ReplaceAll(key, "_", "."))
		if key == "" {
			continue
		}
		values[key] = value
	}
	return Named("env", values)
}
