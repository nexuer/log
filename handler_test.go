package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"
)

type sampleTextAppender string

func (s sampleTextAppender) AppendText(b []byte) ([]byte, error) {
	if s == "fail" {
		return nil, errors.New("append failed")
	}
	return append(b, "app:"+string(s)...), nil
}

type sampleTextMarshaler string

func (s sampleTextMarshaler) MarshalText() ([]byte, error) {
	if s == "fail" {
		return nil, errors.New("marshal failed")
	}
	return []byte("tm:" + string(s)), nil
}

type sampleJSONMarshaler struct {
	OK   bool
	Fail bool
}

func (s sampleJSONMarshaler) MarshalJSON() ([]byte, error) {
	if s.Fail {
		return nil, errors.New("json fail")
	}
	return []byte(`{"custom":true}`), nil
}

type panicMarshaler struct {
	nilPtr bool
}

func (p *panicMarshaler) MarshalText() ([]byte, error) {
	if p == nil {
		// 触发 nil pointer dereference
		_ = p.nilPtr
	}
	panic("boom panic")
}

type customBytes []byte

func TestBuiltinHandlersPublicHandle(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 20, 30, 0, time.UTC)

	t.Run("json_public_handle_and_types", func(t *testing.T) {
		var buf bytes.Buffer
		h := NewJSONHandler(&HandlerOptions{LoggerName: "svc"}).
			WithGroup("g").
			WithFields(String("pre", "1"))

		r := NewRecord(LevelWarn, "public handle")
		r.AddFields(
			Int64("i64", -5),
			Uint64("u64", 9),
			Float64("f64", 1.5),
			Float64("nan", math.NaN()),
			Bool("b", true),
			Duration("d", 2*time.Second),
			FormatTime("ft", now, "2006/01/02"),
			FormatTime("ft_quote", now, `2006"01`),
			Any("ints", []int{1, 2}),
			Any("nil_ints", ([]int)(nil)),
			Any("strs", []string{"a", "b"}),
			Any("nil_strs", ([]string)(nil)),
			Any("times", []time.Time{now, now.Add(time.Second)}),
			Any("nil_times", ([]time.Time)(nil)),
			Any("struct", struct{ X int }{X: 3}),
			Any("jm", sampleJSONMarshaler{OK: true}),
			Any("jm_err", sampleJSONMarshaler{Fail: true}),
			String("esc", "a\"b\\c\nd\re\tf\x01\u2028\u2029\xff"),
			NamedErr("err_jm", nil),
		)

		if err := h.Handle(context.Background(), &buf, r); err != nil {
			t.Fatalf("Handle failed: %v", err)
		}

		var m map[string]any
		if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
			t.Fatalf("invalid json %q: %v", buf.String(), err)
		}
		g := m["g"].(map[string]any)
		if g["pre"] != "1" || g["i64"] != float64(-5) || g["u64"] != float64(9) || g["f64"] != 1.5 {
			t.Errorf("unexpected scalar json fields: %+v", g)
		}
		if !strings.Contains(g["nan"].(string), "!ERROR:") || !strings.Contains(g["jm_err"].(string), "!ERROR:") {
			t.Errorf("expected !ERROR for NaN and failing json.Marshaler: %+v", g)
		}
		if g["nil_ints"] != nil || g["nil_strs"] != nil || g["nil_times"] != nil {
			t.Errorf("expected nil slices to marshal as null: %+v", g)
		}
		if g["ft"] != "2006/01/02" && g["ft"] != "2026/12/08" {
			t.Errorf("ft = %v, want 2026/12/08", g["ft"])
		}
	})

	t.Run("text_public_handle_and_types", func(t *testing.T) {
		var buf bytes.Buffer
		h := NewTextHandler(&HandlerOptions{LoggerName: "svc"}).
			WithGroup("g").
			WithFields(String("pre", "1"))

		var nilPanic *panicMarshaler
		r := NewRecord(LevelInfo, "text handle")
		r.AddFields(
			FormatTime("ft", now, "2006 01 02"),
			Time("t", now),
			Any("ta", sampleTextAppender("ok")),
			Any("ta_err", sampleTextAppender("fail")),
			Any("tm", sampleTextMarshaler("ok")),
			Any("tm_err", sampleTextMarshaler("fail")),
			Any("bytes", []byte("hi")),
			Any("cbytes", customBytes("yo")),
			Any("ints", []int{1, 2}),
			Any("i64s", []int64{3, 4}),
			Any("u64s", []uint64{5, 6}),
			Any("f64s", []float64{1.5, 2.5}),
			Any("bools", []bool{true, false}),
			Any("strs", []string{"x", "y"}),
			Any("times", []time.Time{now, now}),
			Any("struct", struct{ A int }{A: 7}),
			Any("nil_panic", nilPanic),
			Any("real_panic", &panicMarshaler{}),
			String("key with space", "val\u00a0unicode"),
		)

		if err := h.Handle(context.Background(), &buf, r); err != nil {
			t.Fatalf("Handle failed: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			`[svc] INFO g.pre=1 msg="text handle"`,
			`g.ft="2026 12 08"`,
			`g.ta=app:ok`,
			`g.ta_err="!ERROR:append failed"`,
			`g.tm=tm:ok`,
			`g.tm_err="!ERROR:marshal failed"`,
			`g.bytes="hi"`,
			`g.cbytes="yo"`,
			`g.ints="[1 2]"`,
			`g.i64s="[3 4]"`,
			`g.u64s="[5 6]"`,
			`g.f64s="[1.5 2.5]"`,
			`g.bools="[true false]"`,
			`g.strs="[x y]"`,
			`g.struct={A:7}`,
			`g.nil_panic=<nil>`,
			`g.real_panic="!PANIC: boom panic"`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("text output missing %q\nfull output:\n%s", want, out)
			}
		}
	})

	t.Run("json_time_out_of_range_fallback", func(t *testing.T) {
		var buf bytes.Buffer
		badTime := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
		l := New(WithWriter(&buf), WithHandler(NewJSONHandler(nil)))
		l.Infow("bad times", "ts", []time.Time{badTime})
		if !strings.Contains(buf.String(), "!ERROR:") {
			t.Errorf("expected !ERROR for out-of-range time slice, got %q", buf.String())
		}
	})
}

func TestSlogAllAttrTypesAndCustomHandler(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name string
		h    Handler
	}{
		{"json", NewJSONHandler(nil)},
		{"text", NewTextHandler(nil)},
		{"json_replacer", NewJSONHandler(&HandlerOptions{
			Replacer: func(_ context.Context, _ []string, a Field) Field {
				if a.Key == "drop" {
					return Field{}
				}
				return a
			},
		})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			native := New(WithWriter(&buf), WithHandler(tc.h), WithLevel(LevelDebug))
			sl := slog.New(NewSlogHandler(native))

			sl.LogAttrs(context.Background(), slog.LevelInfo, "slog attrs",
				slog.String("s", "v"),
				slog.Int64("i", -1),
				slog.Uint64("u", 2),
				slog.Float64("f", 3.5),
				slog.Bool("b", true),
				slog.Duration("d", time.Second),
				slog.Time("t", now),
				slog.Any("a", []int{1, 2}),
				slog.String("drop", "bye"),
				slog.Group("empty"),
				slog.Group("", slog.String("anon", "ok")),
				slog.Group("nested", slog.String("k", "v")),
				slog.Group("all_dropped", slog.String("drop", "bye")),
			)

			out := buf.String()
			if !strings.Contains(out, "anon") || !strings.Contains(out, "nested") {
				t.Errorf("unexpected slog output: %q", out)
			}
			if strings.Contains(out, "empty") {
				t.Errorf("empty group should be omitted: %q", out)
			}
		})
	}

	t.Run("slog_caller_skip_and_custom_handler_with", func(t *testing.T) {
		var buf bytes.Buffer
		native := New(
			WithWriter(&buf),
			WithHandler(NewJSONHandler(nil)),
			WithCallerSkip(1),
		).WithFields(Caller("caller", 0))
		sl := slog.New(NewSlogHandler(native))

		var want string
		wrap := func() { sl.Info("wrapped") }
		want = callerLine(1)
		wrap()

		var m map[string]any
		if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
			t.Fatalf("invalid json %q: %v", buf.String(), err)
		}
		if m["caller"] != want {
			t.Errorf("slog WithCallerSkip caller = %v, want %q", m["caller"], want)
		}

		// customSlogHandler WithAttrs & WithGroup
		ch := &captureHandler{}
		csl := slog.New(NewSlogHandler(New(WithHandler(ch)))).
			With(slog.String("k", "v")).
			WithGroup("grp")
		csl.Info("custom with")
		if len(ch.records) != 1 || ch.records[0].Message != "custom with" {
			t.Fatalf("unexpected customSlogHandler records: %+v", ch.records)
		}
	})
}
