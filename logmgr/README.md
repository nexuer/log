# logmgr

[English](./README.md) · [简体中文](./README.zh-CN.md) · [Core `log`](../README.md)

Application-level logger management for [`github.com/nexuer/log`](../README.md): scoped configuration, CLI flags, runtime hot-reloading, and file lifecycle management.

---

## Quick Start

```go
package main

import (
	"context"
	"flag"

	"github.com/nexuer/log"
	"github.com/nexuer/log/logmgr"
)

func main() {
	logmgr.AddFlags(flag.CommandLine)
	flag.Parse()

	logmgr.Init("app",
		logmgr.WithLevel(log.LevelInfo),
		logmgr.WithFormat(logmgr.TextFormat),
		logmgr.WithFields(log.DefaultFields()...),
	)
	defer logmgr.Close()

	// Register a domain scope (inherits Init options)
	db := logmgr.Register("db", logmgr.WithLevel(log.LevelWarn))

	// Get loggers by name
	orderLog := logmgr.Logger("order") // name: "app.order"
	dbLog := db.Logger("mysql")        // name: "db.mysql"

	orderLog.Info("service ready")
	orderLog.WithContext(context.Background()).Infof("order %d created", 42)
	dbLog.Warn("slow query")

	// Update scope config at runtime (all existing loggers update immediately)
	logmgr.Get().Apply(logmgr.WithLevel(log.LevelDebug))
}
```

## Configuration

```go
logmgr.Init("app",
	logmgr.WithLevel(log.LevelInfo),
	logmgr.WithFormat(logmgr.JSONFormat),          // TextFormat | JSONFormat
	logmgr.WithOutput(logmgr.FileOutput),          // StderrOutput | StdoutOutput | FileOutput
	logmgr.WithFileDir("logs"),                    // writes to <dir>/<name>.log
	logmgr.WithFileSize(100),                      // MB (default 512)
	logmgr.WithFileBackups(10),                    // max rotated files
	logmgr.WithFileAge(7),                         // max retention days
	logmgr.WithFileRotation(24*time.Hour), // time-based rotation
	logmgr.WithFileCompress(true),                 // gzip rotated files
	logmgr.WithFileMode(0o644),                    // file permission mode
	logmgr.WithFields(log.Timestamp("ts")),        // or AppendFields / WithKeyValues / AppendKeyValues
	logmgr.WithReplacer(replacer),
)
```

- Use `WithWriter(w)` to write to a custom `io.Writer` (e.g., in tests).
- Use `logmgr.Get(name...)` / `logmgr.Lookup(name)` / `logmgr.Scopes()` to inspect or update registered scopes.
- Use `logmgr.Remove(scope, loggers...)` to remove loggers or scopes and close their file outputs; call `logmgr.Close()` on shutdown.

## CLI Flags

Register flags with `logmgr.AddFlags(fs)` and parse before `Init`:

```sh
./app \
  --log-level=info \
  --log-format=json \
  --log-output=file \
  --log-file-dir=/var/log/app \
  --log-file-size=100 \
  --log-file-backups=10 \
  --log-file-age=7 \
  --log-file-rotation=24h \
  --log-file-compress \
  --log-set=db.level=debug \
  --log-set=db.format=text
```

**Precedence**: `Defaults < Init < Register < Global Flags < --log-set (global) < --log-set (scope)`

## Performance

```sh
go test -bench=. -benchmem -run='^$' ./logmgr
```

Log a message with a timestamp and a context-extracted `req_id` field:

| Scenario | Time | Objects Allocated |
| :--- | ---: | ---: |
| Look up a cached logger (`Scope.Logger`) | 15.56 ns/op | **0 allocs/op** |
| Text · `p.Info(...)` | 414.4 ns/op | **0 allocs/op** |
| Text · `p.WithContext(ctx).Info(...)` | 435.1 ns/op | **0 allocs/op** |
| Text · concurrent `bound.Info(...)` | 110.9 ns/op | **0 allocs/op** |
| JSON · `p.Info(...)` | 386.1 ns/op | **0 allocs/op** |
| JSON · `bound.Info(...)` | 398.1 ns/op | **0 allocs/op** |
| JSON · concurrent `bound.Info(...)` | 70.65 ns/op | **0 allocs/op** |
