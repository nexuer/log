package log

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

type ctxKey string

type stubValuer struct {
	called *int
	fn     func(ctx context.Context) Value
}

func (v stubValuer) LogValue(ctx context.Context) Value {
	if v.called != nil {
		*v.called++
	}
	return v.fn(ctx)
}

func TestSetAndDefaultTimeFormat(t *testing.T) {
	orig := DefaultTimeFormat()
	t.Cleanup(func() { SetDefaultTimeFormat(orig) })

	t.Run("initial_default_is_RFC3339", func(t *testing.T) {
		if got := DefaultTimeFormat(); got != time.RFC3339 {
			t.Fatalf("DefaultTimeFormat() = %q, want %q", got, time.RFC3339)
		}
	})

	t.Run("set_custom_layout", func(t *testing.T) {
		SetDefaultTimeFormat(time.RFC3339Nano)
		if got := DefaultTimeFormat(); got != time.RFC3339Nano {
			t.Fatalf("DefaultTimeFormat() = %q, want %q", got, time.RFC3339Nano)
		}
	})

	t.Run("empty_layout_resets_to_RFC3339", func(t *testing.T) {
		SetDefaultTimeFormat("")
		if got := DefaultTimeFormat(); got != time.RFC3339 {
			t.Fatalf("DefaultTimeFormat() after SetDefaultTimeFormat(\"\") = %q, want %q", got, time.RFC3339)
		}
	})
}

func TestValueKindAndString(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	errSample := errors.New("connection refused")

	tests := []struct {
		name     string
		val      Value
		wantKind Kind
		wantStr  string
	}{
		{"zero_nil", Value{}, KindAny, "<nil>"},
		{"string", StringValue("hello"), KindString, "hello"},
		{"empty_string", StringValue(""), KindString, ""},
		{"int", IntValue(-42), KindInt64, "-42"},
		{"int64_max", Int64Value(math.MaxInt64), KindInt64, "9223372036854775807"},
		{"uint64_max", Uint64Value(math.MaxUint64), KindUint64, "18446744073709551615"},
		{"float64", Float64Value(3.14), KindFloat64, "3.14"},
		{"bool_true", BoolValue(true), KindBool, "true"},
		{"bool_false", BoolValue(false), KindBool, "false"},
		{"duration", DurationValue(150 * time.Millisecond), KindDuration, "150ms"},
		{"time_utc", TimeValue(now), KindTime, "2026-12-07T10:00:00Z"},
		{"format_time_custom", FormatTimeValue(now, "2006-01-02"), KindTime, "2026-12-07"},
		{"time_zero", TimeValue(time.Time{}), KindTime, "0001-01-01T00:00:00Z"},
		{"time_zero_custom_layout", FormatTimeValue(time.Time{}, "2006-01-02"), KindTime, "0001-01-01"},
		{"error", ErrorValue(errSample), KindError, "connection refused"},
		{"error_nil", ErrorValue(nil), KindError, "<nil>"},
		{"kind_wrapped_as_any", AnyValue(KindString), KindAny, "5"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.val.Kind(); got != tc.wantKind {
				t.Errorf("Value.Kind() = %v, want %v", got, tc.wantKind)
			}
			if got := tc.val.String(); got != tc.wantStr {
				t.Errorf("Value.String() = %q, want %q", got, tc.wantStr)
			}
		})
	}
}

func TestValueTypedAccessors(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Nanosecond)
	errSample := errors.New("boom")

	t.Run("Int64", func(t *testing.T) {
		if got := IntValue(-7).Int64(); got != -7 {
			t.Errorf("IntValue(-7).Int64() = %d, want -7", got)
		}
	})
	t.Run("Uint64", func(t *testing.T) {
		if got := Uint64Value(7).Uint64(); got != 7 {
			t.Errorf("Uint64Value(7).Uint64() = %d, want 7", got)
		}
	})
	t.Run("Float64", func(t *testing.T) {
		if got := Float64Value(2.5).Float64(); got != 2.5 {
			t.Errorf("Float64Value(2.5).Float64() = %v, want 2.5", got)
		}
	})
	t.Run("Bool", func(t *testing.T) {
		if got := BoolValue(true).Bool(); !got {
			t.Errorf("BoolValue(true).Bool() = %v, want true", got)
		}
	})
	t.Run("Duration", func(t *testing.T) {
		if got := DurationValue(time.Minute).Duration(); got != time.Minute {
			t.Errorf("DurationValue(1m).Duration() = %v, want 1m", got)
		}
	})
	t.Run("Time", func(t *testing.T) {
		if got := TimeValue(now).Time(); !got.Equal(now) {
			t.Errorf("TimeValue(%v).Time() = %v, want %v", now, got, now)
		}
	})
	t.Run("Error", func(t *testing.T) {
		if got := ErrorValue(errSample).Error(); got != errSample {
			t.Errorf("ErrorValue(%v).Error() = %v, want %v", errSample, got, errSample)
		}
		if got := ErrorValue(nil).Error(); got != nil {
			t.Errorf("ErrorValue(nil).Error() = %v, want nil", got)
		}
		if got := ErrorValue(nil).Any(); got != nil {
			t.Errorf("ErrorValue(nil).Any() = %v, want nil", got)
		}
	})
	t.Run("Any_unwraps_Kind", func(t *testing.T) {
		if got := AnyValue(KindBool).Any(); got != KindBool {
			t.Errorf("AnyValue(KindBool).Any() = %v (%T), want KindBool", got, got)
		}
	})
}

func TestAnyValueConversions(t *testing.T) {
	now := time.Now().UTC()
	errSample := errors.New("boom")

	cases := []struct {
		name string
		in   any
		want Value
	}{
		{"string", "abc", StringValue("abc")},
		{"int", int(1), Int64Value(1)},
		{"int8", int8(2), Int64Value(2)},
		{"int16", int16(3), Int64Value(3)},
		{"int32", int32(4), Int64Value(4)},
		{"int64", int64(5), Int64Value(5)},
		{"uint", uint(6), Uint64Value(6)},
		{"uint8", uint8(7), Uint64Value(7)},
		{"uint16", uint16(8), Uint64Value(8)},
		{"uint32", uint32(9), Uint64Value(9)},
		{"uint64", uint64(10), Uint64Value(10)},
		{"uintptr", uintptr(11), Uint64Value(11)},
		{"float32", float32(1.5), Float64Value(1.5)},
		{"float64", float64(2.5), Float64Value(2.5)},
		{"bool", true, BoolValue(true)},
		{"duration", time.Second, DurationValue(time.Second)},
		{"time", now, TimeValue(now)},
		{"error", errSample, ErrorValue(errSample)},
		{"already_Value", StringValue("wrapped"), StringValue("wrapped")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := AnyValue(tc.in)
			if !got.Equal(tc.want) {
				t.Errorf("AnyValue(%#v) = %v (%v), want %v (%v)", tc.in, got, got.Kind(), tc.want, tc.want.Kind())
			}
		})
	}
}

func TestValueAccessorMismatchPanics(t *testing.T) {
	v := StringValue("not-a-number")
	cases := []struct {
		name string
		call func()
	}{
		{"Int64", func() { _ = v.Int64() }},
		{"Uint64", func() { _ = v.Uint64() }},
		{"Float64", func() { _ = v.Float64() }},
		{"Bool", func() { _ = v.Bool() }},
		{"Duration", func() { _ = v.Duration() }},
		{"Time", func() { _ = v.Time() }},
		{"Group", func() { _ = v.Group() }},
		{"Error", func() { _ = v.Error() }},
		{"Caller", func() { _ = v.Caller(0) }},
		{"Stack", func() { _ = v.Stack() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("StringValue.%s() did not panic", tc.name)
				}
			}()
			tc.call()
		})
	}
}

func TestValueCaller(t *testing.T) {
	t.Run("pack_short_caller", func(t *testing.T) {
		v := callerValue(0)
		if v.Kind() != KindCaller {
			t.Fatalf("Kind() = %v, want KindCaller", v.Kind())
		}
		skip, full := v.caller()
		if skip != 0 || full {
			t.Fatalf("caller() = (%d, %v), want (0, false)", skip, full)
		}
	})

	t.Run("pack_full_caller", func(t *testing.T) {
		v := fullCallerValue(3)
		skip, full := v.caller()
		if skip != 3 || !full {
			t.Fatalf("caller() = (%d, %v), want (3, true)", skip, full)
		}
	})

	t.Run("negative_skip_clamped_to_zero", func(t *testing.T) {
		v := fullCallerValue(-5)
		skip, full := v.caller()
		if skip != 0 || !full {
			t.Fatalf("caller() = (%d, %v), want (0, true)", skip, full)
		}
	})

	t.Run("format_short_filename", func(t *testing.T) {
		// Value.String() 内部经过 Value.append() 多一层调用栈，需 skip=1 指向当前测试文件
		got := callerValue(2).String()
		if !strings.HasPrefix(got, "value_test.go:") {
			t.Errorf("callerValue(1).String() = %q, want prefix %q", got, "value_test.go:")
		}
	})

	t.Run("format_full_filename", func(t *testing.T) {
		got := fullCallerValue(2).String()
		if !strings.Contains(got, "/value_test.go:") {
			t.Errorf("fullCallerValue(1).String() = %q, want path containing %q", got, "/value_test.go:")
		}
	})

	t.Run("equal", func(t *testing.T) {
		if !callerValue(2).Equal(callerValue(2)) {
			t.Error("callerValue(2) should equal callerValue(2)")
		}
		if callerValue(2).Equal(fullCallerValue(2)) {
			t.Error("callerValue(2) must not equal fullCallerValue(2)")
		}
	})
}

func TestValueStack(t *testing.T) {
	t.Run("pack_skip_and_nFrames", func(t *testing.T) {
		v := stackValue(2, 10)
		if v.Kind() != KindStack {
			t.Fatalf("Kind() = %v, want KindStack", v.Kind())
		}
		skip, nFrames := v.stackConfig()
		if skip != 2 || nFrames != 10 {
			t.Fatalf("stackConfig() = (%d, %d), want (2, 10)", skip, nFrames)
		}
	})

	t.Run("negative_inputs_clamped_to_zero", func(t *testing.T) {
		v := stackValue(-3, -5)
		skip, nFrames := v.stackConfig()
		if skip != 0 || nFrames != 0 {
			t.Fatalf("stackConfig() = (%d, %d), want (0, 0)", skip, nFrames)
		}
	})

	t.Run("capture_frames_and_limit_nFrames", func(t *testing.T) {
		frames := stackValue(0, 2).Stack()
		if len(frames) == 0 || len(frames) > 2 {
			t.Fatalf("len(stackValue(0, 2).Stack()) = %d, want 1..2", len(frames))
		}
		if !strings.HasSuffix(frames[0].File, "value_test.go") {
			t.Errorf("top frame file = %q, want suffix %q", frames[0].File, "value_test.go")
		}
	})

	t.Run("skip_advances_top_frame", func(t *testing.T) {
		helper := func() []string {
			f0 := stackValue(0, 1).Stack()
			f1 := stackValue(1, 1).Stack()
			return []string{f0[0].Function, f1[0].Function}
		}
		fns := helper()
		if fns[0] == fns[1] {
			t.Errorf("skip=1 top frame (%q) should differ from skip=0 (%q)", fns[1], fns[0])
		}
		if !strings.Contains(fns[1], "TestValueStack") {
			t.Errorf("skip=1 top frame = %q, want function containing TestValueStack", fns[1])
		}
	})

	t.Run("string_format_and_equal", func(t *testing.T) {
		s := stackValue(0, 2).String()
		if !strings.Contains(s, "value_test.go:") || strings.HasSuffix(s, "\n") {
			t.Errorf("StackValue.String() = %q, want 'func\\n\\tfile:line' without trailing newline", s)
		}
		if !stackValue(1, 5).Equal(stackValue(1, 5)) {
			t.Error("stackValue(1, 5) should equal stackValue(1, 5)")
		}
		if stackValue(1, 5).Equal(stackValue(1, 6)) {
			t.Error("stackValue(1, 5) must not equal stackValue(1, 6)")
		}
	})
}

func TestValueResolve(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxKey("req_id"), "req-1001")
	t.Run("chained_valuers_propagate_context", func(t *testing.T) {
		calls := 0
		v := ValuerValue(stubValuer{
			called: &calls,
			fn: func(c context.Context) Value {
				return ValuerValue(ValuerFunc(func(c context.Context) Value {
					calls++
					return StringValue(c.Value(ctxKey("req_id")).(string))
				}))
			},
		})
		got := v.Resolve(ctx)
		if calls != 2 || got.Kind() != KindString || got.String() != "req-1001" {
			t.Fatalf("Resolve() = %q (kind=%v, calls=%d), want \"req-1001\" (KindString, calls=2)", got.String(), got.Kind(), calls)
		}
	})

	t.Run("nil_valuer_returns_nil_value", func(t *testing.T) {
		got := ValuerValue(nil).Resolve(ctx)
		if got.Kind() != KindAny || got.Any() != nil {
			t.Fatalf("ValuerValue(nil).Resolve() = %v, want nil Value", got)
		}
	})

	t.Run("panic_recovered_as_KindError", func(t *testing.T) {
		panicVal := ValuerValue(ValuerFunc(func(context.Context) Value {
			panic("valuer exploded")
		}))
		got := panicVal.Resolve(ctx)
		if got.Kind() != KindError || !strings.Contains(got.Error().Error(), "LogValue panicked") {
			t.Fatalf("Resolve() on panic = %v (kind=%v), want KindError with panic stack", got, got.Kind())
		}
	})

	t.Run("infinite_recursion_stopped_at_maxLogValues", func(t *testing.T) {
		var loop Value
		loop = ValuerValue(ValuerFunc(func(context.Context) Value {
			return loop
		}))
		got := loop.Resolve(ctx)
		if got.Kind() != KindError || !strings.Contains(got.Error().Error(), "too many times") {
			t.Fatalf("Resolve() on infinite loop = %v (kind=%v), want KindError", got, got.Kind())
		}
	})
}

func TestValueZeroAllocations(t *testing.T) {
	now := time.Now().UTC()

	t.Run("scalar_and_caller_constructors", func(t *testing.T) {
		allocs := testing.AllocsPerRun(100, func() {
			_ = StringValue("hello")
			_ = IntValue(42)
			_ = Int64Value(42)
			_ = Uint64Value(42)
			_ = Float64Value(3.14)
			_ = BoolValue(true)
			_ = DurationValue(time.Second)
			_ = TimeValue(now)
			_ = callerValue(2)
			_ = fullCallerValue(2)
			_ = stackValue(1, 8)
		})
		if allocs != 0 {
			t.Errorf("constructors allocs = %v, want 0", allocs)
		}
	})

	t.Run("appendCaller_no_extra_alloc_beyond_runtime_Caller", func(t *testing.T) {
		buf := make([]byte, 0, 128)
		cVal := callerValue(0)
		allocs := testing.AllocsPerRun(100, func() {
			_ = cVal.appendCaller(buf[:0], 0)
		})
		// Go 标准库 runtime.Caller 内部固定有 2 次分配（rpc 切片 + Frames），appendCaller 本身 0 额外分配
		if allocs > 2 {
			t.Errorf("appendCaller allocs = %v, want <= 2", allocs)
		}
	})

	t.Run("appendTime_zero_alloc", func(t *testing.T) {
		buf := make([]byte, 0, 128)
		tVal := TimeValue(now)
		allocs := testing.AllocsPerRun(100, func() {
			ts, layout := tVal.timestamp()
			_ = ts.AppendFormat(buf[:0], layout)
		})
		if allocs != 0 {
			t.Errorf("appendTime allocs = %v, want 0", allocs)
		}
	})
}

func BenchmarkValueConstructors(b *testing.B) {
	now := time.Now().UTC()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = StringValue("service-auth")
		_ = Int64Value(200)
		_ = BoolValue(true)
		_ = TimeValue(now)
		_ = callerValue(2)
	}
}

func BenchmarkValueAppendTime(b *testing.B) {
	v := TimeValue(time.Now().UTC())
	buf := make([]byte, 0, 64)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buf = v.append(buf[:0])
	}
}

func BenchmarkValueAppendCaller(b *testing.B) {
	v := callerValue(0)
	buf := make([]byte, 0, 64)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buf = v.appendCaller(buf[:0], 0)
	}
}

func BenchmarkValueStack(b *testing.B) {
	v := stackValue(0, 16)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = v.Stack()
	}
}
