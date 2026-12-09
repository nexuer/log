package logmgr

import (
	"flag"
	"fmt"
	"strings"
)

type flagValue struct {
	typ string
	set func(string) error
}

func (v flagValue) Set(s string) error { return v.set(s) }
func (v flagValue) String() string     { return "" }
func (v flagValue) Type() string       { return v.typ }

type boolFlagValue struct {
	set func(string) error
}

func (v boolFlagValue) Set(s string) error { return v.set(s) }
func (v boolFlagValue) String() string     { return "" }
func (v boolFlagValue) Type() string       { return "bool" }
func (v boolFlagValue) IsBoolFlag() bool   { return true }

type flags struct {
	config *config
	set    map[string]*config
}

func newFlags() *flags {
	return &flags{
		config: new(config),
		set:    make(map[string]*config),
	}
}

// AddFlags registers global log flags and dynamic --log-set flags.
func (f *flags) AddFlags(fs *flag.FlagSet) {
	if f.config == nil {
		f.config = &config{}
	}
	fs.Var(
		flagValue{
			typ: "level",
			set: func(s string) error { return parseConfigField(f.config, "level", s) },
		},
		"log-level",
		fmt.Sprintf("Set log `level`. One of: debug, info, warn, error, fatal (default %q)",
			strings.ToLower(defaultLevel.String())),
	)
	fs.Var(
		flagValue{
			typ: "output",
			set: func(s string) error { return parseConfigField(f.config, "output", s) },
		},
		"log-output",
		fmt.Sprintf("Set log `output`. One of: stderr, stdout, file (default %q)", defaultOutput),
	)
	fs.Var(
		flagValue{
			typ: "dir",
			set: func(s string) error { return parseConfigField(f.config, "file-dir", s) },
		},
		"log-file-dir",
		fmt.Sprintf("Directory `dir` to store log files (default %q)", defaultFileDir),
	)
	fs.Var(
		flagValue{
			typ: "format",
			set: func(s string) error { return parseConfigField(f.config, "format", s) },
		},
		"log-format",
		fmt.Sprintf("Set log `format` for all scopes. One of: text, json (default %q)", defaultFormat),
	)
	fs.Var(
		flagValue{
			typ: "MB",
			set: func(s string) error { return parseConfigField(f.config, "file-size", s) },
		},
		"log-file-size",
		fmt.Sprintf("Maximum log file size in `MB`, 0 means the default value (default %d MB)", defaultFileSize),
	)
	fs.Var(
		flagValue{
			typ: "count",
			set: func(s string) error { return parseConfigField(f.config, "file-backups", s) },
		},
		"log-file-backups",
		fmt.Sprintf("Maximum backup `count` to retain, 0 means unlimited (default %d)", defaultFileBackups),
	)
	fs.Var(
		flagValue{
			typ: "days",
			set: func(s string) error { return parseConfigField(f.config, "file-age", s) },
		},
		"log-file-age",
		"Maximum `days` to retain rotated log files, 0 means unlimited",
	)
	fs.Var(
		flagValue{
			typ: "duration",
			set: func(s string) error { return parseConfigField(f.config, "file-rotation", s) },
		},
		"log-file-rotation",
		"Time-based rotation `duration`, e.g. 24h, 0 disables time rotation",
	)
	fs.Var(
		boolFlagValue{
			set: func(s string) error { return parseConfigField(f.config, "file-compress", s) },
		},
		"log-file-compress",
		fmt.Sprintf("Enable gzip compression for rotated log files (default %t)", defaultFileCompress),
	)
	fs.Var(
		flagValue{
			typ: "key=value",
			set: func(s string) error {
				scope, key, value, err := splitSetFlag(s)
				if err != nil {
					return err
				}
				cfg := f.set[scope]
				if cfg == nil {
					cfg = &config{}
				}
				if err := parseConfigField(cfg, key, value); err != nil {
					return fmt.Errorf("invalid log-set %q: %w", s, err)
				}
				f.set[scope] = cfg
				return nil
			},
		},
		"log-set",
		"Set log config `key=value` for all scopes or `scope.key=value` for one scope. Scoped values take precedence. Example: --log-set=db.level=warn",
	)
}

func splitSetFlag(raw string) (scope, key, value string, err error) {
	left, value, ok := strings.Cut(raw, "=")
	if !ok {
		return "", "", "", fmt.Errorf("missing '='")
	}
	if i := strings.LastIndexByte(left, '.'); i >= 0 {
		scope, key = left[:i], left[i+1:]
	} else {
		key = left
	}
	if key == "" {
		return "", "", "", fmt.Errorf("want key=value or scope.key=value")
	}
	return scope, key, value, nil
}
