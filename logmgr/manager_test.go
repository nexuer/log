package logmgr

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nexuer/log"
)

type ctxKey string

func callerLine(offset int) string {
	_, file, line, _ := runtime.Caller(1)
	if idx := strings.LastIndexByte(file, '/'); idx >= 0 {
		file = file[idx+1:]
	}
	return fmt.Sprintf("%s:%d", file, line+offset)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

type closeSpyWriter struct {
	syncBuffer
	closed int
}

func (w *closeSpyWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed++
	return nil
}

func (w *closeSpyWriter) closeCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func resetGlobalState(t *testing.T) {
	t.Helper()
	origDefault := log.Default()
	t.Cleanup(func() {
		defaultManager.Store(nil)
		defaultFlags = newFlags()
		log.SetDefault(origDefault)
	})
	defaultManager.Store(nil)
	defaultFlags = newFlags()
}

func TestPrinterBasicContextAndCallerLine(t *testing.T) {
	var buf syncBuffer
	reqIDField := log.Lazy("req_id", func(ctx context.Context) log.Value {
		if ctx == nil {
			return log.StringValue("-")
		}
		if v, ok := ctx.Value(ctxKey("req_id")).(string); ok {
			return log.StringValue(v)
		}
		return log.StringValue("-")
	})

	base := log.New(
		log.WithLevel(log.LevelDebug),
		log.WithWriter(&buf),
		log.WithHandler(log.NewTextHandler(&log.HandlerOptions{LoggerName: "svc"})),
	).WithFields(reqIDField, log.Caller("caller", 0))

	p := NewPrinter(base)
	wantLine1 := callerLine(1)
	p.Info("plain")

	ctx1 := context.WithValue(context.Background(), ctxKey("req_id"), "r1")
	ctx2 := context.WithValue(context.Background(), ctxKey("req_id"), "r2")
	p1 := p.WithContext(ctx1)
	p2 := p.WithContext(ctx2)

	wantLine2 := callerLine(1)
	p1.Infof("one %d", 1)
	wantLine3 := callerLine(1)
	p2.Debug("two")
	p2.Debugf("two %d", 2)
	p2.Warn("warn")
	p2.Warnf("warn %d", 1)
	p2.Error("err")
	p2.Errorf("err %d", 1)
	p.WithContext(nil).Info("cleared")

	// Direct Printer methods across all levels.
	p.Debug("pd")
	p.Debugf("pd%d", 1)
	p.Infof("pi%d", 1)
	p.Warn("pw")
	p.Warnf("pw%d", 1)
	p.Error("pe")
	p.Errorf("pe%d", 1)

	// Zero-value Printer and its contextView are no-op and never panic.
	var zero Printer
	if !zero.IsZero() || p.IsZero() {
		t.Fatalf("IsZero mismatch: zero=%v, p=%v", zero.IsZero(), p.IsZero())
	}
	zero.Info("ignored")
	zero.WithContext(ctx1).Info("ignored")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 16 {
		t.Fatalf("got %d lines, want 16:\n%s", len(lines), buf.String())
	}
	if !strings.Contains(lines[0], "req_id=-") || !strings.Contains(lines[0], "caller="+wantLine1) {
		t.Errorf("line 0 = %q, want req_id=- and caller=%s", lines[0], wantLine1)
	}
	if !strings.Contains(lines[1], "req_id=r1") || !strings.Contains(lines[1], "caller="+wantLine2) {
		t.Errorf("line 1 = %q, want req_id=r1 and caller=%s", lines[1], wantLine2)
	}
	if !strings.Contains(lines[2], "req_id=r2") || !strings.Contains(lines[2], "caller="+wantLine3) {
		t.Errorf("line 2 = %q, want req_id=r2 and caller=%s", lines[2], wantLine3)
	}
	if !strings.Contains(lines[8], "req_id=-") || !strings.Contains(lines[8], "msg=cleared") {
		t.Errorf("line 8 = %q, want req_id=- and msg=cleared", lines[8])
	}

	// NewPrinter(nil) falls back to log.Default() without panicking.
	orig := log.Default()
	t.Cleanup(func() { log.SetDefault(orig) })
	var defBuf syncBuffer
	log.SetDefault(log.New(log.WithWriter(&defBuf), log.WithHandler(log.NewTextHandler(nil))))
	NewPrinter(nil).Info("via_default")
	if !strings.Contains(defBuf.String(), "msg=via_default") {
		t.Fatalf("NewPrinter(nil) output = %q", defBuf.String())
	}
}

func TestManagerScopesHotReloadAndContextSync(t *testing.T) {
	var buf syncBuffer
	traceField := log.Lazy("trace", func(ctx context.Context) log.Value {
		if ctx == nil {
			return log.Value{}
		}
		if v, ok := ctx.Value(ctxKey("trace")).(string); ok {
			return log.StringValue(v)
		}
		return log.Value{}
	})

	m, err := newManager("app", nil, false,
		WithWriter(&buf),
		WithFormat(JSONFormat),
		WithLevel(log.LevelInfo),
		WithFields(traceField),
		AppendKeyValues("env", "prod"),
	)
	if err != nil {
		t.Fatalf("newManager: %v", err)
	}
	defer m.close()

	// Empty / duplicate scope validation.
	if _, err := newManager("", nil, false); err == nil {
		t.Fatal("expected error for empty manager name")
	}
	if _, err := m.registerScope(""); err == nil {
		t.Fatal("expected error for empty scope name")
	}
	if _, err := m.registerScope("app"); err == nil {
		t.Fatal("expected error for duplicate default scope")
	}

	dbScope, err := m.registerScope("db", AppendFields(log.String("component", "mysql")))
	if err != nil {
		t.Fatalf("registerScope db: %v", err)
	}
	if dbScope.Name() != "db" {
		t.Fatalf("dbScope.Name() = %q", dbScope.Name())
	}
	if _, ok := m.lookupScope("db"); !ok {
		t.Fatal("lookupScope(db) = false")
	}
	if _, ok := m.lookupScope("missing"); ok {
		t.Fatal("lookupScope(missing) = true")
	}
	scopes := m.listScopes()
	if len(scopes) != 2 || scopes[0].Name() != "app" || scopes[1].Name() != "db" {
		t.Fatalf("unexpected listScopes() order: %+v", scopes)
	}

	// Obtain a Printer and derive a context-bound Printer BEFORE Apply.
	orderLog := m.logger("order")
	reqCtx := context.WithValue(context.Background(), ctxKey("trace"), "t-123")
	reqLog := orderLog.WithContext(reqCtx)

	reqLog.Debug("hidden before apply")
	reqLog.Info("before apply")

	// Hot reload via Scope.Apply: level -> Debug, add Replacer renaming "logger" -> "svc".
	appScope, err := m.getScope()
	if err != nil {
		t.Fatalf("getScope default: %v", err)
	}
	appScope.Apply(
		WithLevel(log.LevelDebug),
		WithReplacer(func(_ context.Context, groups []string, a log.Field) log.Field {
			if len(groups) == 0 && a.Key == log.NameKey {
				a.Key = "svc"
			}
			return a
		}),
	)

	// Already-derived reqLog must see both the new Debug level and the new Replacer!
	reqLog.Debug("visible after apply")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSON lines, got %d:\n%s", len(lines), buf.String())
	}
	var m1, m2 map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &m1); err != nil {
		t.Fatalf("unmarshal line 0: %v", err)
	}
	if m1["logger"] != "app.order" || m1["trace"] != "t-123" || m1["env"] != "prod" {
		t.Errorf("line 0 = %+v", m1)
	}
	if err := json.Unmarshal([]byte(lines[1]), &m2); err != nil {
		t.Fatalf("unmarshal line 1: %v", err)
	}
	if m2["svc"] != "app.order" || m2["level"] != "DEBUG" || m2["trace"] != "t-123" {
		t.Errorf("line 1 = %+v", m2)
	}
}

func TestManagerFileOutputReuseRemoveAndClose(t *testing.T) {
	dir := t.TempDir()
	spy := &closeSpyWriter{}

	m, err := newManager("app", nil, false,
		WithWriter(spy),
		WithFormat(TextFormat),
		WithFileDir(dir),
		WithFileSize(2),
		WithFileBackups(3),
		WithFileAge(7),
		WithFileRotation(time.Hour),
		WithFileCompress(true),
		WithFileMode(0o600),
	)
	if err != nil {
		t.Fatalf("newManager: %v", err)
	}

	appScope, _ := m.getScope()
	p := appScope.Logger("worker")
	p.Info("on spy")

	// Switch to FileOutput: should emit redirect notice on spy, close spy, and write to file.
	appScope.Apply(WithOutput(FileOutput))
	if spy.closeCount() == 0 {
		t.Fatal("expected previous custom writer to be closed on switch to FileOutput")
	}
	if !strings.Contains(spy.String(), "log output redirected to") {
		t.Fatalf("expected redirect notice on previous writer, got %q", spy.String())
	}
	p.Info("on file")

	// Capture pointer to FileWriter and Apply an unrelated option (Level): FileWriter must be reused.
	ml := appScope.getOrCreate("worker")
	fwBefore, ok := ml.load().Writer().(*log.FileWriter)
	if !ok {
		t.Fatalf("expected *log.FileWriter, got %T", ml.load().Writer())
	}
	if fwBefore.MaxSize != 2*bytesPerMB || fwBefore.MaxBackups != 3 ||
		fwBefore.MaxAge != 7 || fwBefore.RotationInterval != time.Hour ||
		!fwBefore.Compress || fwBefore.FileMode != 0o600 {
		t.Fatalf("unexpected FileWriter config: %+v", fwBefore)
	}

	appScope.Apply(WithLevel(log.LevelDebug))
	fwAfter := ml.load().Writer().(*log.FileWriter)
	if fwBefore != fwAfter {
		t.Fatal("expected FileWriter to be reused when file config is unchanged")
	}

	// Change file backups: should replace FileWriter with a new instance.
	appScope.Apply(WithFileBackups(5))
	fwReplaced := ml.load().Writer().(*log.FileWriter)
	if fwReplaced == fwBefore || fwReplaced.MaxBackups != 5 {
		t.Fatalf("expected new FileWriter with MaxBackups=5, got %+v", fwReplaced)
	}

	// Verify log file was created with expected content.
	data, err := os.ReadFile(filepath.Join(dir, "app.worker.log"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "msg=\"on file\"") {
		t.Fatalf("file content = %q", string(data))
	}

	// Default scope cannot be removed, default logger cannot be removed, named logger can be removed.
	if err := m.remove("app"); err == nil {
		t.Fatal("expected error removing default scope")
	}
	if err := m.remove("app", "worker"); err != nil {
		t.Fatalf("remove worker: %v", err)
	}
	if err := m.remove("nonexistent"); err != nil {
		t.Fatalf("remove nonexistent: %v", err)
	}

	// Custom scope removal + Close idempotency + post-Close Register error.
	if _, err := m.registerScope("tmp"); err != nil {
		t.Fatalf("registerScope tmp: %v", err)
	}
	if err := m.remove("tmp"); err != nil {
		t.Fatalf("remove tmp: %v", err)
	}
	if _, ok := m.lookupScope("tmp"); ok {
		t.Fatal("tmp scope should have been removed")
	}
	if err := m.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := m.close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := m.registerScope("after_close"); err == nil {
		t.Fatal("expected error registering after close")
	}
}

func TestGlobalInitFlagsAndDefaultSync(t *testing.T) {
	resetGlobalState(t)

	if Initialized() {
		t.Fatal("expected Initialized() == false before Init")
	}

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	AddFlags(fs)

	dir := t.TempDir()
	args := []string{
		"--log-level=warn",
		"--log-format=json",
		"--log-output=file",
		"--log-file-dir=" + dir,
		"--log-file-size=64",
		"--log-file-backups=4",
		"--log-file-age=7",
		"--log-file-rotation=12h",
		"--log-file-compress=true",
		"--log-set=level=info",
		"--log-set=db.level=debug",
		"--log-set=db.format=text",
	}
	if err := fs.Parse(args); err != nil {
		t.Fatalf("flag parse: %v", err)
	}

	Init("app", WithLevel(log.LevelError), WithFields(log.Caller("caller", 0)))
	if !Initialized() {
		t.Fatal("expected Initialized() == true")
	}

	// Verify global Init synced log.Default() with calibrated caller line (skip=0).
	var defBuf syncBuffer
	Get().Apply(WithWriter(&defBuf))
	if _, ok := Lookup("app"); !ok {
		t.Fatal("Lookup(app) = false")
	}
	if len(Scopes()) != 1 {
		t.Fatalf("Scopes() len = %d, want 1", len(Scopes()))
	}
	// Note: flags override WithOutput, not WithWriter unless output flag set.
	// Since --log-output=file was parsed, Get().Apply re-applies flags -> still FileOutput.
	// Verify file output & scope flag precedence instead.
	dbScope := Register("db")
	dbLog := dbScope.Logger()
	dbLog.Debug("db debug msg")

	appLog := Logger()
	wantAppLine := callerLine(1)
	appLog.Info("app info msg")

	wantDefLine := callerLine(1)
	log.Info("via global log")

	if err := Remove("db"); err != nil {
		t.Fatalf("Remove(db): %v", err)
	}
	if _, ok := Lookup("db"); ok {
		t.Fatal("db scope should have been removed")
	}

	if err := Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	appBytes, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("read app.log: %v", err)
	}
	appOut := string(appBytes)
	if !strings.Contains(appOut, `"caller":"`+wantAppLine+`"`) {
		t.Errorf("app.log missing expected printer caller %s:\n%s", wantAppLine, appOut)
	}
	if !strings.Contains(appOut, `"caller":"`+wantDefLine+`"`) {
		t.Errorf("app.log missing expected global log.Info caller %s:\n%s", wantDefLine, appOut)
	}

	dbBytes, err := os.ReadFile(filepath.Join(dir, "db.log"))
	if err != nil {
		t.Fatalf("read db.log: %v", err)
	}
	if !strings.Contains(string(dbBytes), "[db] DEBUG") || !strings.Contains(string(dbBytes), "db debug msg") {
		t.Errorf("db.log unexpected content:\n%s", string(dbBytes))
	}
}

func TestFlagsValidationErrors(t *testing.T) {
	badCases := [][]string{
		{"--log-level=bogus"},
		{"--log-format=xml"},
		{"--log-output=kafka"},
		{"--log-file-size=-1"},
		{"--log-file-backups=-2"},
		{"--log-file-age=-3"},
		{"--log-file-rotation=-5s"},
		{"--log-file-compress=maybe"},
		{"--log-set=noequals"},
		{"--log-set=db.=info"},
		{"--log-set=db.unknown=1"},
	}
	for _, args := range badCases {
		fs := flag.NewFlagSet("bad", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		f := newFlags()
		f.AddFlags(fs)
		if err := fs.Parse(args); err == nil {
			t.Errorf("expected parse error for %v", args)
		}
	}

	if got := TextFormat.String(); got != "text" {
		t.Errorf("TextFormat.String() = %q", got)
	}
	if got := JSONFormat.String(); got != "json" {
		t.Errorf("JSONFormat.String() = %q", got)
	}
	if got := StderrOutput.String(); got != "stderr" {
		t.Errorf("StderrOutput.String() = %q", got)
	}
	if got := StdoutOutput.String(); got != "stdout" {
		t.Errorf("StdoutOutput.String() = %q", got)
	}
	if got := FileOutput.String(); got != "file" {
		t.Errorf("FileOutput.String() = %q", got)
	}
	if got := (flagValue{typ: "level"}).Type(); got != "level" {
		t.Errorf("flagValue.Type() = %q", got)
	}
	if got := (boolFlagValue{}).Type(); got != "bool" {
		t.Errorf("boolFlagValue.Type() = %q", got)
	}
}

func TestGlobalPanics(t *testing.T) {
	resetGlobalState(t)

	assertPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic", name)
			}
		}()
		fn()
	}

	assertPanic("Get before Init", func() { Get() })
	assertPanic("Init empty name", func() { Init("") })

	Init("app", WithWriter(io.Discard))
	assertPanic("Init twice", func() { Init("app") })
	assertPanic("Get missing", func() { Get("missing") })
	assertPanic("Register duplicate", func() { Register("app") })
}

func TestConcurrentHotReloadAndLogging(t *testing.T) {
	m, err := newManager("app", nil, false, WithWriter(io.Discard), WithFormat(JSONFormat), WithKeyValues("k", "v"))
	if err != nil {
		t.Fatalf("newManager: %v", err)
	}
	defer m.close()

	scope, _ := m.getScope()
	p := scope.Logger("hot")
	ctx := context.WithValue(context.Background(), ctxKey("id"), "42")

	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				p.WithContext(ctx).Infof("worker %d iter %d", id, i)
				_ = scope.Logger("hot")
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			if i%2 == 0 {
				scope.Apply(WithLevel(log.LevelDebug), WithFormat(TextFormat))
			} else {
				scope.Apply(WithLevel(log.LevelInfo), WithFormat(JSONFormat))
			}
		}
	}()
	wg.Wait()
}

func TestInitialFileOutputRedirectNoticeToStderr(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	origStderr := os.Stderr
	os.Stderr = w
	t.Cleanup(func() {
		os.Stderr = origStderr
		_ = w.Close()
		_ = r.Close()
	})

	dir := t.TempDir()
	m, err := newManager("app", nil, false,
		WithLevel(log.LevelError),
		WithOutput(FileOutput),
		WithFileDir(dir),
	)
	if err != nil {
		t.Fatalf("newManager: %v", err)
	}
	defer m.close()

	_ = w.Close()
	os.Stderr = origStderr

	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	want := "log output redirected to " + filepath.Join(dir, "app.log")
	if !strings.Contains(string(out), want) {
		t.Fatalf("stderr = %q, want substring %q", string(out), want)
	}

	// Switch file A -> file B: notice written to file A.
	dir2 := t.TempDir()
	scope, _ := m.getScope()
	scope.Apply(WithFileDir(dir2))
	fileABytes, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("read file A: %v", err)
	}
	wantB := "log output redirected to " + filepath.Join(dir2, "app.log")
	if !strings.Contains(string(fileABytes), wantB) {
		t.Fatalf("file A = %q, want substring %q", string(fileABytes), wantB)
	}

	// Switch file B -> stderr: notice written to file B.
	scope.Apply(WithOutput(StderrOutput))
	fileBBytes, err := os.ReadFile(filepath.Join(dir2, "app.log"))
	if err != nil {
		t.Fatalf("read file B: %v", err)
	}
	if !strings.Contains(string(fileBBytes), "log output redirected to stderr") {
		t.Fatalf("file B = %q, want redirect to stderr notice", string(fileBBytes))
	}

	// Switch stderr -> stdout: no redirect notice should be emitted to stderr.
	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = w2
	scope.Apply(WithOutput(StdoutOutput))
	_ = w2.Close()
	os.Stderr = origStderr
	stderrOut, err := io.ReadAll(r2)
	_ = r2.Close()
	if err != nil {
		t.Fatalf("ReadAll stderr: %v", err)
	}
	if len(stderrOut) != 0 {
		t.Fatalf("expected no redirect notice on stderr->stdout, got %q", string(stderrOut))
	}

	// Switch file C -> stdout: notice written to file C.
	dir3 := t.TempDir()
	scope.Apply(WithOutput(FileOutput), WithFileDir(dir3))
	scope.Apply(WithOutput(StdoutOutput))
	fileCBytes, err := os.ReadFile(filepath.Join(dir3, "app.log"))
	if err != nil {
		t.Fatalf("read file C: %v", err)
	}
	if !strings.Contains(string(fileCBytes), "log output redirected to stdout") {
		t.Fatalf("file C = %q, want redirect to stdout notice", string(fileCBytes))
	}
}
