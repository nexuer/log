package logmgr

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nexuer/log"
)

const bytesPerMB = 1024 * 1024

// Format controls the handler output encoding.
type Format int

func (f Format) String() string {
	switch f {
	case TextFormat:
		return "text"
	case JSONFormat:
		return "json"
	}
	return ""
}

const (
	// TextFormat writes human-readable text records.
	TextFormat Format = iota
	// JSONFormat writes JSON records.
	JSONFormat
)

// Output controls where log records are written.
type Output int

func (o Output) String() string {
	switch o {
	case StderrOutput:
		return "stderr"
	case StdoutOutput:
		return "stdout"
	case FileOutput:
		return "file"
	}
	return ""
}

const (
	// StderrOutput writes records to os.Stderr.
	StderrOutput Output = iota
	// StdoutOutput writes records to os.Stdout.
	StdoutOutput
	// FileOutput writes records to rotating log files.
	FileOutput
)

type config struct {
	Format *Format
	Level  *log.Level
	Output *Output
	Writer io.Writer
	File   fileConfig

	Replacer log.Replacer
	Fields   []log.Field
}

type fileConfig struct {
	Dir              *string
	Size             *int64 // in MB
	Backups          *int
	Age              *int // in days
	RotationInterval *time.Duration
	Compress         *bool
	Mode             *os.FileMode
}

func (c *config) handler(name string) log.Handler {
	opts := &log.HandlerOptions{LoggerName: name, Replacer: c.Replacer}
	if *c.Format == JSONFormat {
		return log.NewJSONHandler(opts)
	}
	return log.NewTextHandler(opts)
}

func (c *config) writer(name string, current io.Writer) (io.Writer, string) {
	if c.Writer != nil {
		return c.Writer, ""
	}
	switch *c.Output {
	case FileOutput:
		path := filepath.Join(*c.File.Dir, name+".log")
		maxSize := *c.File.Size * bytesPerMB
		maxBackups := *c.File.Backups
		maxAge := *c.File.Age
		rotInterval := *c.File.RotationInterval
		compress := *c.File.Compress
		mode := *c.File.Mode

		newPath := path
		if f, ok := current.(*log.FileWriter); ok && f.Filename == path {
			if f.MaxSize == maxSize &&
				f.MaxBackups == maxBackups &&
				f.MaxAge == maxAge &&
				f.RotationInterval == rotInterval &&
				f.Compress == compress &&
				f.FileMode == mode {
				return f, ""
			}
			newPath = ""
		}
		return &log.FileWriter{
			Filename:         path,
			MaxSize:          maxSize,
			MaxBackups:       maxBackups,
			MaxAge:           maxAge,
			RotationInterval: rotInterval,
			Compress:         compress,
			FileMode:         mode,
		}, newPath
	case StdoutOutput:
		if _, ok := current.(*log.FileWriter); ok {
			return os.Stdout, "stdout"
		}
		return os.Stdout, ""
	default:
		if _, ok := current.(*log.FileWriter); ok {
			return os.Stderr, "stderr"
		}
		return os.Stderr, ""
	}
}

// Option changes manager or scope configuration.
type Option struct {
	apply func(*config)
}

// WithFormat sets the output format.
func WithFormat(v Format) Option {
	return Option{apply: func(c *config) {
		c.Format = &v
	}}
}

// WithLevel sets the minimum log level.
func WithLevel(v log.Level) Option {
	return Option{apply: func(c *config) {
		c.Level = &v
	}}
}

// WithFields sets fields that are included in every record.
// The caller must not modify the field slice after passing it to WithFields.
func WithFields(v ...log.Field) Option {
	return Option{apply: func(c *config) {
		c.Fields = append([]log.Field(nil), v...)
	}}
}

// AppendFields appends fields that are included in every record.
func AppendFields(v ...log.Field) Option {
	return Option{apply: func(c *config) {
		c.Fields = append(c.Fields, v...)
	}}
}

// WithKeyValues sets fields from key-value pairs that are included in every record.
func WithKeyValues(v ...any) Option {
	return WithFields(log.Fields(v...)...)
}

// AppendKeyValues appends fields from key-value pairs that are included in every record.
func AppendKeyValues(v ...any) Option {
	return AppendFields(log.Fields(v...)...)
}

// WithOutput sets the output target and clears any custom writer set via [WithWriter].
func WithOutput(v Output) Option {
	return Option{apply: func(c *config) {
		c.Writer = nil
		c.Output = &v
	}}
}

// WithWriter sets a custom output writer directly.
// A nil writer clears the custom writer and falls back to [WithOutput].
func WithWriter(w io.Writer) Option {
	return Option{apply: func(c *config) {
		c.Writer = w
	}}
}

// WithFileDir sets the file output directory.
func WithFileDir(v string) Option {
	return Option{apply: func(c *config) {
		c.File.Dir = &v
	}}
}

// WithFileSize sets the file rotation size in MB.
func WithFileSize(v int64) Option {
	return Option{apply: func(c *config) {
		c.File.Size = &v
	}}
}

// WithFileBackups sets the number of retained rotated files.
func WithFileBackups(v int) Option {
	return Option{apply: func(c *config) {
		c.File.Backups = &v
	}}
}

// WithFileAge sets the maximum number of days to retain rotated files.
func WithFileAge(days int) Option {
	return Option{apply: func(c *config) {
		c.File.Age = &days
	}}
}

// WithFileRotation sets the time-based rotation interval.
func WithFileRotation(v time.Duration) Option {
	return Option{apply: func(c *config) {
		c.File.RotationInterval = &v
	}}
}

// WithFileCompress sets whether rotated files are compressed with gzip.
func WithFileCompress(v bool) Option {
	return Option{apply: func(c *config) {
		c.File.Compress = &v
	}}
}

// WithFileMode sets the permission mode for newly created log files.
func WithFileMode(v os.FileMode) Option {
	return Option{apply: func(c *config) {
		c.File.Mode = &v
	}}
}

// WithReplacer sets the field replacer.
func WithReplacer(v log.Replacer) Option {
	return Option{apply: func(c *config) {
		c.Replacer = v
	}}
}

func applyConfig(next *config, opts []Option, flagsConfigs ...*config) *config {
	if next == nil {
		next = &config{
			Level:  &defaultLevel,
			Format: &defaultFormat,
			Output: &defaultOutput,
			File: fileConfig{
				Dir:              &defaultFileDir,
				Size:             &defaultFileSize,
				Backups:          &defaultFileBackups,
				Age:              &defaultFileAge,
				RotationInterval: &defaultFileRotationInterval,
				Compress:         &defaultFileCompress,
				Mode:             &defaultFileMode,
			},
		}
	}

	for _, opt := range opts {
		if opt.apply != nil {
			opt.apply(next)
		}
	}

	for _, flagsConfig := range flagsConfigs {
		mergeConfig(next, flagsConfig)
	}
	if *next.File.Size <= 0 {
		next.File.Size = &defaultFileSize
	}
	return next
}

func mergeConfig(next *config, flagsConfig *config) {
	if flagsConfig == nil {
		return
	}
	if flagsConfig.Format != nil {
		next.Format = flagsConfig.Format
	}
	if flagsConfig.Level != nil {
		next.Level = flagsConfig.Level
	}
	if flagsConfig.Output != nil {
		next.Writer = nil
		next.Output = flagsConfig.Output
	}
	if flagsConfig.File.Dir != nil {
		next.File.Dir = flagsConfig.File.Dir
	}
	if flagsConfig.File.Size != nil {
		next.File.Size = flagsConfig.File.Size
	}
	if flagsConfig.File.Backups != nil {
		next.File.Backups = flagsConfig.File.Backups
	}
	if flagsConfig.File.Age != nil {
		next.File.Age = flagsConfig.File.Age
	}
	if flagsConfig.File.RotationInterval != nil {
		next.File.RotationInterval = flagsConfig.File.RotationInterval
	}
	if flagsConfig.File.Compress != nil {
		next.File.Compress = flagsConfig.File.Compress
	}
	if flagsConfig.File.Mode != nil {
		next.File.Mode = flagsConfig.File.Mode
	}
	if flagsConfig.Replacer != nil {
		next.Replacer = flagsConfig.Replacer
	}
	if len(flagsConfig.Fields) > 0 {
		next.Fields = append(next.Fields, flagsConfig.Fields...)
	}
}

var (
	defaultLevel                = log.LevelInfo
	defaultFormat               = TextFormat
	defaultOutput               = StderrOutput
	defaultFileDir              = "log"
	defaultFileSize             = int64(512) // MB
	defaultFileBackups          = 0
	defaultFileAge              = 0
	defaultFileRotationInterval = time.Duration(0)
	defaultFileCompress         = false
	defaultFileMode             = os.FileMode(0)
)

// ParseFormat parses a log output format.
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "text":
		return TextFormat, nil
	case "json":
		return JSONFormat, nil
	default:
		return TextFormat, fmt.Errorf("unknown log format %q", s)
	}
}

// ParseOutput parses a log output target.
func ParseOutput(s string) (Output, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "stderr":
		return StderrOutput, nil
	case "stdout":
		return StdoutOutput, nil
	case "file":
		return FileOutput, nil
	default:
		return StderrOutput, fmt.Errorf("unknown log output %q", s)
	}
}

func parseLevelStrict(s string) (log.Level, error) {
	trimmed := strings.TrimSpace(s)
	base := trimmed
	if i := strings.IndexAny(trimmed, "+-"); i >= 0 {
		if _, err := strconv.Atoi(trimmed[i:]); err != nil {
			return log.LevelInfo, fmt.Errorf("unknown log level %q", s)
		}
		base = trimmed[:i]
	}
	switch {
	case strings.EqualFold(base, "debug"),
		strings.EqualFold(base, "info"),
		strings.EqualFold(base, "warn"),
		strings.EqualFold(base, "error"),
		strings.EqualFold(base, "fatal"):
		return log.ParseLevel(trimmed), nil
	default:
		return log.LevelInfo, fmt.Errorf("unknown log level %q", s)
	}
}

func parseConfigField(cfg *config, key, value string) error {
	switch key {
	case "level":
		v, err := parseLevelStrict(value)
		if err != nil {
			return err
		}
		cfg.Level = &v
	case "format":
		v, err := ParseFormat(value)
		if err != nil {
			return err
		}
		cfg.Format = &v
	case "output":
		v, err := ParseOutput(value)
		if err != nil {
			return err
		}
		cfg.Output = &v
	case "file-dir":
		cfg.File.Dir = &value
	case "file-size":
		v, err := strconv.ParseInt(value, 10, 64)
		if err != nil || v < 0 {
			return fmt.Errorf("invalid log file size %q", value)
		}
		cfg.File.Size = &v
	case "file-backups":
		v, err := strconv.Atoi(value)
		if err != nil || v < 0 {
			return fmt.Errorf("invalid log file backups %q", value)
		}
		cfg.File.Backups = &v
	case "file-age":
		v, err := strconv.Atoi(value)
		if err != nil || v < 0 {
			return fmt.Errorf("invalid log file age %q", value)
		}
		cfg.File.Age = &v
	case "file-rotation":
		v, err := time.ParseDuration(value)
		if err != nil || v < 0 {
			return fmt.Errorf("invalid log file rotation %q", value)
		}
		cfg.File.RotationInterval = &v
	case "file-compress":
		v, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("invalid log file compress %q: %w", value, err)
		}
		cfg.File.Compress = &v
	default:
		return fmt.Errorf("unknown log config key %q", key)
	}
	return nil
}
