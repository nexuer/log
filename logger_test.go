package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func callerLine(offset int) string {
	_, file, line, _ := runtime.Caller(1)
	if idx := strings.LastIndexByte(file, '/'); idx >= 0 {
		file = file[idx+1:]
	}
	return fmt.Sprintf("%s:%d", file, line+offset)
}

func TestLoggerTextAndJSONOutput(t *testing.T) {
	t.Run("text_basic_and_groups", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(
			WithWriter(&buf),
			WithLevel(LevelDebug),
			WithHandler(NewTextHandler(&HandlerOptions{LoggerName: "app"})),
		).With("svc", "order").WithGroup("req")

		l.Infow("hello world", "id", 42, "err", errors.New("bad input"))
		got := buf.String()
		want := `[app] INFO svc=order msg="hello world" req.id=42 req.err="bad input"` + "\n"
		if got != want {
			t.Fatalf("text output =\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("json_basic_and_groups", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(
			WithWriter(&buf),
			WithHandler(NewJSONHandler(&HandlerOptions{LoggerName: "app"})),
		).With("svc", "order").WithGroup("req")

		l.Infow("done", "status", 200, "ok", true, Err(errors.New("boom")))
		var m map[string]any
		if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
			t.Fatalf("invalid json %q: %v", buf.String(), err)
		}
		if m["logger"] != "app" || m["level"] != "INFO" || m["svc"] != "order" || m["msg"] != "done" {
			t.Fatalf("unexpected top-level fields: %+v", m)
		}
		req, ok := m["req"].(map[string]any)
		if !ok || req["status"] != float64(200) || req["ok"] != true || req["error"] != "boom" {
			t.Fatalf("unexpected group req: %+v", m["req"])
		}
	})

	t.Run("plain_and_formatted_and_level_filter", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(WithWriter(&buf), WithLevel(LevelWarn), WithHandler(NewTextHandler(nil)))
		l.Debug("skip")
		l.Info("skip")
		l.Warn("hello")
		l.Errorf("code=%d", 503)

		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		if len(lines) != 2 {
			t.Fatalf("got %d lines: %q", len(lines), buf.String())
		}
		if lines[0] != "WARN msg=hello" || lines[1] != "ERROR msg=\"code=503\"" {
			t.Fatalf("unexpected lines: %q", lines)
		}
	})

	t.Run("fatal_calls_exit", func(t *testing.T) {
		var buf bytes.Buffer
		origExit := exitFunc
		exitCode := 0
		exitFunc = func(code int) { exitCode = code }
		t.Cleanup(func() { exitFunc = origExit })

		l := New(WithWriter(&buf), WithHandler(NewTextHandler(nil)))
		l.Fatalw("crash", "k", 1)
		if exitCode != 1 || !strings.Contains(buf.String(), "FATAL msg=crash k=1") {
			t.Fatalf("exitCode=%d buf=%q", exitCode, buf.String())
		}
	})
}

func TestCtxSemanticsAndDynamicValuer(t *testing.T) {
	type traceKey struct{}
	traceField := Lazy("trace", func(ctx context.Context) Value {
		if ctx == nil {
			return StringValue("none")
		}
		if v, ok := ctx.Value(traceKey{}).(string); ok {
			return StringValue(v)
		}
		return StringValue("missing")
	})

	var buf bytes.Buffer
	l := New(WithWriter(&buf), WithHandler(NewJSONHandler(nil))).WithFields(traceField)

	ctx1 := context.WithValue(context.Background(), traceKey{}, "t-1")
	ctx2 := context.WithValue(context.Background(), traceKey{}, "t-2")

	p1 := l.WithContext(ctx1)
	p2 := p1.WithContext(ctx2)
	pNil := p2.WithContext(nil)

	l.Info("base")
	p1.Info("one")
	p2.Info("two")
	pNil.Info("cleared")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	wantTraces := []string{"none", "t-1", "t-2", "none"}
	if len(lines) != len(wantTraces) {
		t.Fatalf("got %d lines, want %d", len(lines), len(wantTraces))
	}
	for i, want := range wantTraces {
		var m map[string]any
		if err := json.Unmarshal([]byte(lines[i]), &m); err != nil {
			t.Fatalf("line %d invalid json: %v", i, err)
		}
		if m["trace"] != want {
			t.Errorf("line %d trace = %v, want %q", i, m["trace"], want)
		}
	}
}

func TestCallerAndStackAcrossEntries(t *testing.T) {
	parseJSON := func(t *testing.T, raw string) map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &m); err != nil {
			t.Fatalf("invalid json %q: %v", raw, err)
		}
		return m
	}

	t.Run("logger_ctx_global_printer_same_line", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(WithWriter(&buf), WithHandler(NewJSONHandler(nil))).WithFields(Caller("caller", 0))

		want := callerLine(1)
		l.Info("direct")
		if got := parseJSON(t, buf.String())["caller"]; got != want {
			t.Errorf("Logger.Info caller = %v, want %q", got, want)
		}

		buf.Reset()
		want = callerLine(1)
		l.Infow("directw", "k", 1)
		if got := parseJSON(t, buf.String())["caller"]; got != want {
			t.Errorf("Logger.Infow caller = %v, want %q", got, want)
		}

		buf.Reset()
		want = callerLine(1)
		l.WithContext(context.Background()).Info("ctx")
		if got := parseJSON(t, buf.String())["caller"]; got != want {
			t.Errorf("WithContext.Info caller = %v, want %q", got, want)
		}

		origDefault := Default()
		t.Cleanup(func() { SetDefault(origDefault) })
		SetDefault(l)
		buf.Reset()
		want = callerLine(1)
		Info("global")
		if got := parseJSON(t, buf.String())["caller"]; got != want {
			t.Errorf("global Info caller = %v, want %q", got, want)
		}
	})

	t.Run("multi_caller_and_stack_and_group_and_skip", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(
			WithWriter(&buf),
			WithHandler(NewJSONHandler(nil)),
			WithCallerSkip(1),
		).WithFields(
			GroupFields("meta", Caller("caller", 0), Caller("parent", 1)),
			StackN("stack", 0, 3),
		)

		var wantInner, wantOuter string
		wrapper := func(msg string) {
			l.Info(msg)
		}
		inner := func() {
			wantInner = callerLine(1)
			wrapper("from inner")
		}
		wantOuter = callerLine(1)
		inner()

		m := parseJSON(t, buf.String())
		meta, ok := m["meta"].(map[string]any)
		if !ok {
			t.Fatalf("missing meta group: %+v", m)
		}
		if meta["caller"] != wantInner {
			t.Errorf("meta.caller = %v, want %q", meta["caller"], wantInner)
		}
		if meta["parent"] != wantOuter {
			t.Errorf("meta.parent = %v, want %q", meta["parent"], wantOuter)
		}
		stackStr, _ := m["stack"].(string)
		if !strings.Contains(stackStr, wantInner) || !strings.Contains(stackStr, wantOuter) {
			t.Errorf("stack = %q, want both %q and %q", stackStr, wantInner, wantOuter)
		}
	})

	t.Run("callsite_field_passed_inline_to_Infow", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(WithWriter(&buf), WithHandler(NewJSONHandler(nil)))
		want := callerLine(1)
		l.Infow("inline caller", Caller("c", 0), StackN("s", 0, 2))

		m := parseJSON(t, buf.String())
		if m["c"] != want {
			t.Errorf("inline c = %v, want %q", m["c"], want)
		}
		if s, _ := m["s"].(string); !strings.Contains(s, want) {
			t.Errorf("inline s = %q, want to contain %q", s, want)
		}

		// Text 模式下 Stack 直接换行原样输出，不加双引号、不转义 \n\t。
		buf.Reset()
		lt := New(WithWriter(&buf), WithHandler(NewTextHandler(nil)))
		wantText := callerLine(1)
		lt.Infow("text stack", StackN("s", 0, 2), "k2", "v2")
		got := buf.String()
		if !strings.Contains(got, "s=\n") || !strings.Contains(got, "\n\t") || !strings.Contains(got, wantText) || !strings.HasSuffix(got, " k2=v2\n") {
			t.Errorf("unexpected text stack output:\n%q", got)
		}
	})
}

type captureHandler struct {
	mu      sync.Mutex
	records []Record
}

func (h *captureHandler) WithFields(fields ...Field) Handler { return h }
func (h *captureHandler) WithGroup(name string) Handler      { return h }
func (h *captureHandler) Handle(_ context.Context, _ io.Writer, r Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}

func TestCustomHandlerAndNoCallerCapture(t *testing.T) {
	ch := &captureHandler{}
	l := New(WithHandler(ch))

	l.Infow("no caller", "a", 1)
	l.Infow("with caller", Caller("c", 0), Caller("p", 1))

	if len(ch.records) != 2 {
		t.Fatalf("got %d records, want 2", len(ch.records))
	}
	if pcs := ch.records[0].Callers(); len(pcs) != 0 {
		t.Errorf("record without caller should not capture PCs, got %v", pcs)
	}
	if pc0, ok := ch.records[1].CallerPC(0); !ok || pc0 == 0 {
		t.Errorf("record with caller missing pc0")
	}
	if pc1, ok := ch.records[1].CallerPC(1); !ok || pc1 == 0 {
		t.Errorf("record with parent caller missing pc1")
	}
}

func TestReplacerAndTimestamp(t *testing.T) {
	var buf bytes.Buffer
	l := New(
		WithWriter(&buf),
		WithHandler(NewJSONHandler(&HandlerOptions{
			Replacer: func(_ context.Context, groups []string, a Field) Field {
				if a.Key == "secret" {
					return String(a.Key, "[redacted]")
				}
				if a.Key == LevelKey {
					return String("lvl", strings.ToLower(a.Value.String()))
				}
				return a
			},
		})),
	).WithFields(Timestamp("ts"))

	l.Infow("ok", "secret", "xyz")
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("invalid json %q: %v", buf.String(), err)
	}
	if m["lvl"] != "info" || m["secret"] != "[redacted]" || m["ts"] == "" {
		t.Fatalf("unexpected json: %+v", m)
	}
}

func TestNewSlogHandler(t *testing.T) {
	t.Run("builtin_json_caller_and_slog_logvaluer", func(t *testing.T) {
		var buf bytes.Buffer
		evals := 0
		lv := stubSlogLogValuer{
			called: &evals,
			fn:     func() slog.Value { return slog.StringValue("pre-" + strconv.Itoa(evals)) },
		}

		native := New(WithWriter(&buf), WithHandler(NewJSONHandler(nil))).WithFields(Caller("caller", 0))
		// 与标准库 log/slog 一致：With 中的 slog.LogValuer 在构造时预编码一次，后续打印复用静态字节。
		sl := slog.New(NewSlogHandler(native)).With(slog.Any("dyn", lv)).WithGroup("g")
		if evals != 1 {
			t.Fatalf("LogValuer evals in With = %d, want 1", evals)
		}

		want := callerLine(1)
		sl.Info("from slog", "k", 7)
		if evals != 1 {
			t.Fatalf("LogValuer should be preformatted once, got %d evals", evals)
		}

		var m map[string]any
		if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
			t.Fatalf("invalid json %q: %v", buf.String(), err)
		}
		if m["caller"] != want || m["dyn"] != "pre-1" || m["msg"] != "from slog" {
			t.Fatalf("unexpected slog json: %+v (want caller %q)", m, want)
		}
		g, ok := m["g"].(map[string]any)
		if !ok || g["k"] != float64(7) {
			t.Fatalf("unexpected group g: %+v", m["g"])
		}
	})

	t.Run("builtin_slog_multi_skip_and_stack", func(t *testing.T) {
		var buf bytes.Buffer
		native := New(WithWriter(&buf), WithHandler(NewJSONHandler(nil))).WithFields(
			Caller("caller", 0),
			Caller("parent", 1),
			StackN("stack", 0, 3),
		)
		sl := slog.New(NewSlogHandler(native))

		var wantInner, wantOuter string
		inner := func() {
			wantInner = callerLine(1)
			sl.Info("nested slog")
		}
		wantOuter = callerLine(1)
		inner()

		var m map[string]any
		if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
			t.Fatalf("invalid json %q: %v", buf.String(), err)
		}
		if m["caller"] != wantInner {
			t.Errorf("slog caller = %v, want %q", m["caller"], wantInner)
		}
		if m["parent"] != wantOuter {
			t.Errorf("slog parent = %v, want %q", m["parent"], wantOuter)
		}
		if s, _ := m["stack"].(string); !strings.Contains(s, wantInner) || !strings.Contains(s, wantOuter) {
			t.Errorf("slog stack = %q, want both %q and %q", s, wantInner, wantOuter)
		}
	})

	t.Run("custom_handler_via_slog", func(t *testing.T) {
		ch := &captureHandler{}
		sl := slog.New(NewSlogHandler(New(WithHandler(ch))))
		sl.Info("custom", "x", 1)
		if len(ch.records) != 1 || ch.records[0].Message != "custom" {
			t.Fatalf("unexpected custom records: %+v", ch.records)
		}
	})
}

func TestConcurrentLoggingAndZeroAllocs(t *testing.T) {
	t.Run("concurrent_race", func(t *testing.T) {
		l := New(WithWriter(io.Discard), WithHandler(NewJSONHandler(nil))).WithFields(
			Timestamp("ts"),
			Caller("caller", 0),
			StackN("stack", 0, 4),
		)
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 50; i++ {
					l.SetLevel(LevelInfo)
					l.WithContext(context.Background()).Infow("concurrent", "i", i)
				}
			}()
		}
		wg.Wait()
	})

	t.Run("hot_path_zero_allocs", func(t *testing.T) {
		l := New(WithWriter(io.Discard), WithHandler(NewJSONHandler(nil))).With("svc", "api")
		ctx := context.Background()
		if allocs := testing.AllocsPerRun(100, func() {
			l.Infow("hello")
		}); allocs != 0 {
			t.Errorf("JSON Infow allocs = %v, want 0", allocs)
		}
		if allocs := testing.AllocsPerRun(100, func() {
			l.WithContext(ctx).Infow("hello")
		}); allocs != 0 {
			t.Errorf("JSON WithContext(ctx).Infow allocs = %v, want 0", allocs)
		}
		lt := New(WithWriter(io.Discard), WithHandler(NewJSONHandler(nil))).WithFields(Timestamp("ts"))
		if allocs := testing.AllocsPerRun(100, func() {
			lt.Infow("hello")
		}); allocs != 0 {
			t.Errorf("JSON Timestamp Infow allocs = %v, want 0", allocs)
		}
	})
}

func TestFieldRetentionAndDiscardRules(t *testing.T) {
	emptyGroupFn := func(context.Context) Value {
		return GroupValue()
	}
	anonGroupFn := func(context.Context) Value {
		return GroupValue(String("inlined", "yes"), Int("n", 0))
	}
	namedGroupFn := func(context.Context) Value {
		return GroupValue(String("k", "v"))
	}

	t.Run("json_all_four_rules", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(WithWriter(&buf), WithHandler(NewJSONHandler(nil))).
			WithFields(
				String("empty_str", ""),
				Int("zero_int", 0),
				Bool("false_bool", false),
				Err(nil),
				Lazy("drop_me", emptyGroupFn),
				Lazy("", anonGroupFn),
				Lazy("nested", namedGroupFn),
			).
			WithGroup("req").
			WithFields(
				Lazy("drop_first", emptyGroupFn),
				String("after_drop", "ok"),
			)

		l.Infow("check", Group("empty_callsite"), Group("", String("flat", "1")), "orphan")

		var m map[string]any
		if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
			t.Fatalf("invalid json %q: %v", buf.String(), err)
		}
		if m["empty_str"] != "" || m["zero_int"] != float64(0) || m["false_bool"] != false {
			t.Errorf("explicit zero values lost: %+v", m)
		}
		if _, exists := m["error"]; !exists || m["error"] != nil {
			t.Errorf("Err(nil) should be preserved as null: %+v", m)
		}
		if _, exists := m["drop_me"]; exists {
			t.Errorf("empty group from WithFields Dynamic should be dropped: %+v", m)
		}
		if m["inlined"] != "yes" || m["n"] != float64(0) {
			t.Errorf("anonymous group from WithFields Dynamic not inlined: %+v", m)
		}
		nested, ok := m["nested"].(map[string]any)
		if !ok || nested["k"] != "v" {
			t.Errorf("named group from WithFields Dynamic = %+v, want {k:v}", m["nested"])
		}
		req, ok := m["req"].(map[string]any)
		if !ok {
			t.Fatalf("missing req group: %+v", m)
		}
		if _, exists := req["drop_first"]; exists {
			t.Errorf("req.drop_first should be dropped: %+v", req)
		}
		if req["after_drop"] != "ok" || req["flat"] != "1" || req["!BADKEY"] != "orphan" {
			t.Errorf("unexpected req group fields: %+v", req)
		}
		if _, exists := req["empty_callsite"]; exists {
			t.Errorf("empty callsite group should be dropped: %+v", req)
		}
	})

	t.Run("text_all_four_rules", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(WithWriter(&buf), WithHandler(NewTextHandler(nil))).
			WithFields(
				String("s", ""),
				Int("i", 0),
				Bool("b", false),
				Err(nil),
				Lazy("drop_me", emptyGroupFn),
				Lazy("", anonGroupFn),
				Lazy("nested", namedGroupFn),
			).
			WithGroup("req").
			WithFields(
				Lazy("drop_first", emptyGroupFn),
				String("after_drop", "ok"),
			)

		l.Infow("check", Group("empty_callsite"), Group("", String("flat", "1")), "orphan")
		got := buf.String()
		want := `INFO s="" i=0 b=false error=<nil> inlined=yes n=0 nested.k=v req.after_drop=ok msg=check req.flat=1 req.!BADKEY=orphan` + "\n"
		if got != want {
			t.Fatalf("text output =\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("withGroup_without_emitted_fields_omitted", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(WithWriter(&buf), WithHandler(NewJSONHandler(nil))).WithGroup("unused")
		l.Infow("only msg", Group("empty"))
		want := `{"level":"INFO","msg":"only msg"}` + "\n"
		if buf.String() != want {
			t.Fatalf("got %q, want %q", buf.String(), want)
		}
	})
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestLoggerAllMethodsContextAndGlobal(t *testing.T) {
	origExit := exitFunc
	origDefault := Default()
	t.Cleanup(func() {
		exitFunc = origExit
		SetDefault(origDefault)
	})

	var exitCalls int
	exitFunc = func(int) { exitCalls++ }

	t.Run("logger_all_levels_and_options", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(
			WithLevel(LevelDebug),
			WithWriter(&buf),
			WithHandler(NewTextHandler(nil)),
		)
		if l.Writer() != &buf {
			t.Fatalf("Writer() = %v, want &buf", l.Writer())
		}
		if l.WithGroup("") != l || l.WithFields() != l || l.With() != l || l.WithCallerSkip(0) != l {
			t.Fatal("no-op With* helpers should return receiver")
		}

		// Silent logger when WithHandler(nil) and default fallback when WithWriter(nil).
		silent := New(WithWriter(nil), WithHandler(nil))
		silent.Info("dropped")

		l.Debug("d1")
		l.Debugf("d%d", 2)
		l.Debugw("d3", "k", 1)
		l.Info("i1")
		l.Infof("i%d", 2)
		l.Infow("i3", "k", 2)
		l.Warn("w1")
		l.Warnf("w%d", 2)
		l.Warnw("w3", "k", 3)
		l.Error("e1")
		l.Errorf("e%d", 2)
		l.Errorw("e3", "k", 4)
		l.Fatal("f1")
		l.Fatalf("f%d", 2)
		l.Fatalw("f3", "k", 5)
		l.Log(context.Background(), LevelInfo, "raw_log", String("a", "b"))

		if exitCalls != 3 {
			t.Fatalf("exitCalls = %d, want 3", exitCalls)
		}
		out := buf.String()
		for _, want := range []string{"d1", "d2", "d3", "i1", "i2", "i3", "w1", "w2", "w3", "e1", "e2", "e3", "f1", "f2", "f3", "raw_log"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("ctx_view_all_levels", func(t *testing.T) {
		exitCalls = 0
		var buf bytes.Buffer
		l := New(WithLevel(LevelDebug), WithWriter(&buf), WithHandler(NewTextHandler(nil)))
		cv := l.WithContext(context.Background())

		cv.Debug("cd1")
		cv.Debugf("cd%d", 2)
		cv.Debugw("cd3", "k", 1)
		cv.Info("ci1")
		cv.Infof("ci%d", 2)
		cv.Infow("ci3", "k", 2)
		cv.Warn("cw1")
		cv.Warnf("cw%d", 2)
		cv.Warnw("cw3", "k", 3)
		cv.Error("ce1")
		cv.Errorf("ce%d", 2)
		cv.Errorw("ce3", "k", 4)
		cv.Fatal("cf1")
		cv.Fatalf("cf%d", 2)
		cv.Fatalw("cf3", "k", 5)

		if exitCalls != 3 {
			t.Fatalf("ctxView exitCalls = %d, want 3", exitCalls)
		}
		out := buf.String()
		for _, want := range []string{"cd1", "cd2", "cd3", "ci1", "ci2", "ci3", "cw1", "cw2", "cw3", "ce1", "ce2", "ce3", "cf1", "cf2", "cf3"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in ctxView output:\n%s", want, out)
			}
		}
	})

	t.Run("global_package_functions", func(t *testing.T) {
		exitCalls = 0
		var buf bytes.Buffer
		g := New(WithLevel(LevelDebug), WithWriter(&buf), WithHandler(NewTextHandler(nil)))
		SetDefault(nil) // ignored
		SetDefault(g)
		if Default() != g {
			t.Fatal("Default() did not return newly set logger")
		}

		Debug("gd1")
		Debugf("gd%d", 2)
		Debugw("gd3", "k", 1)
		Info("gi1")
		Infof("gi%d", 2)
		Infow("gi3", "k", 2)
		Warn("gw1")
		Warnf("gw%d", 2)
		Warnw("gw3", "k", 3)
		Error("ge1")
		Errorf("ge%d", 2)
		Errorw("ge3", "k", 4)
		Fatal("gf1")
		Fatalf("gf%d", 2)
		Fatalw("gf3", "k", 5)
		WithContext(context.Background()).Info("gctx")

		if exitCalls != 3 {
			t.Fatalf("global exitCalls = %d, want 3", exitCalls)
		}
		out := buf.String()
		for _, want := range []string{"gd1", "gd2", "gd3", "gi1", "gi2", "gi3", "gw1", "gw2", "gw3", "ge1", "ge2", "ge3", "gf1", "gf2", "gf3", "gctx"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in global output:\n%s", want, out)
			}
		}
	})

	t.Run("error_handler_and_full_stack_and_caller_skip", func(t *testing.T) {
		origErrHandler := ErrorHandler
		t.Cleanup(func() { ErrorHandler = origErrHandler })

		var gotErr error
		ErrorHandler = func(err error) { gotErr = err }
		l := New(
			WithWriter(failingWriter{err: errors.New("disk full")}),
			WithHandler(NewJSONHandler(nil)),
		)
		l.Info("fail")
		if gotErr == nil || gotErr.Error() != "disk full" {
			t.Fatalf("ErrorHandler got %v, want disk full", gotErr)
		}

		var buf bytes.Buffer
		ls := New(WithWriter(&buf), WithHandler(NewTextHandler(nil))).
			WithFields(Timestamp("ts", time.RFC3339), Lazy("nil_lazy", nil), Stack("stack", 0))
		helper := func(msg string) {
			ls.WithCallerSkip(1).Infow(msg, Caller("caller", 0))
		}
		helper("with_full_stack")
		out := buf.String()
		if !strings.Contains(out, "stack=\n") || !strings.Contains(out, "logger_test.go:") {
			t.Fatalf("expected full stack and caller in output:\n%s", out)
		}
	})
}

func TestValueHelpersAndRecordCallers(t *testing.T) {
	now := time.Date(2026, 4, 10, 12, 30, 0, 0, time.UTC)
	tv := FormatTimeValue(now, time.RFC3339)
	gotTime, gotLayout := tv.FormatTime()
	if !gotTime.Equal(now) || gotLayout != time.RFC3339 {
		t.Fatalf("FormatTime() = (%v, %q)", gotTime, gotLayout)
	}

	pc, _, _, _ := runtime.Caller(0)
	if src := callerValue(0).Caller(pc); !strings.Contains(src.File, "logger_test.go") || src.Line == 0 {
		t.Fatalf("callerValue(0).Caller(pc) = %+v", src)
	}
	if src := fullCallerValue(0).Caller(pc); !strings.Contains(src.File, "logger_test.go") || src.Line == 0 {
		t.Fatalf("fullCallerValue(0).Caller(pc) = %+v", src)
	}
	if src := callerValue(999).Caller(0); src.File != "???" || src.Line != 0 {
		t.Fatalf("out-of-range Caller = %+v", src)
	}

	// Exercise Value.Any(), Value.String(), and Value.Equal() across kinds.
	vals := []Value{
		{},
		Int64Value(-5),
		Uint64Value(7),
		Float64Value(1.5),
		BoolValue(true),
		StringValue("hi"),
		DurationValue(time.Second),
		TimeValue(now),
		ErrorValue(errors.New("boom")),
		ErrorValue(nil),
		GroupValue(String("k", "v")),
		AnyValue(struct{ N int }{1}),
		callerValue(0),
		fullCallerValue(0),
		stackValue(0, 2),
	}
	for _, v := range vals {
		_ = v.Any()
		_ = v.String()
		if !v.Equal(v) && v.Kind() != KindValuer {
			t.Errorf("value %v should equal itself", v)
		}
	}

	// Record CallerPC and Callers with multi-frame slice.
	r := NewRecord(LevelInfo, "msg")
	r.setPCs([]uintptr{pc, pc + 1})
	p0, ok0 := r.CallerPC(0)
	p1, ok1 := r.CallerPC(1)
	_, ok2 := r.CallerPC(2)
	_, okNeg := r.CallerPC(-1)
	if !ok0 || p0 != pc || !ok1 || p1 != pc+1 || ok2 || okNeg {
		t.Fatalf("unexpected CallerPC results: (%x,%v) (%x,%v) %v %v", p0, ok0, p1, ok1, ok2, okNeg)
	}
	if got := r.Callers(); len(got) != 2 || got[0] != pc || got[1] != pc+1 {
		t.Fatalf("Callers() = %v", got)
	}
	if cp1, ok := r.Clone().CallerPC(1); !ok || cp1 != pc+1 {
		t.Fatal("Clone() did not preserve multi-frame pcs")
	}
}

func TestLoggerWriteAndFieldsHelper(t *testing.T) {
	var buf bytes.Buffer
	l := New(WithWriter(&buf), WithHandler(NewTextHandler(nil)))

	// Verify io.Writer compatibility and trailing \n / \r\n trimming.
	var w io.Writer = l
	n, err := w.Write([]byte("from stdlog\r\n"))
	if err != nil || n != len("from stdlog\r\n") {
		t.Fatalf("Write() = (%d, %v)", n, err)
	}
	if got := buf.String(); got != "INFO msg=\"from stdlog\"\n" {
		t.Fatalf("Write output = %q", got)
	}

	// Verify Write propagates underlying write errors.
	bad := New(WithWriter(failingWriter{err: errors.New("broken")}), WithHandler(NewTextHandler(nil)))
	if n, err := bad.Write([]byte("x\n")); err == nil || n != 0 {
		t.Fatalf("failing Write() = (%d, %v), want (0, error)", n, err)
	}

	// Verify Fields helper matches Logger.With rules.
	if got := Fields(); len(got) != 0 {
		t.Fatalf("Fields() = %v, want empty", got)
	}
	fs := Fields("k", 1, String("s", "v"), slog.Bool("b", true), "orphan")
	if len(fs) != 4 || fs[0].Key != "k" || fs[1].Key != "s" || fs[2].Key != "b" || fs[3].Key != badKey {
		t.Fatalf("unexpected Fields(): %+v", fs)
	}
}
