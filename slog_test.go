package log

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

type stubSlogLogValuer struct {
	called *int
	fn     func() slog.Value
}

func (v stubSlogLogValuer) LogValue() slog.Value {
	if v.called != nil {
		*v.called++
	}
	return v.fn()
}

func TestFromSlogValue(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Nanosecond)
	type customStruct struct{ ID int }
	cs := customStruct{ID: 7}

	cases := []struct {
		name string
		sv   slog.Value
		want Value
	}{
		{"String", slog.StringValue("hello"), StringValue("hello")},
		{"Int64", slog.Int64Value(-99), Int64Value(-99)},
		{"Uint64", slog.Uint64Value(99), Uint64Value(99)},
		{"Float64", slog.Float64Value(1.5), Float64Value(1.5)},
		{"Bool", slog.BoolValue(true), BoolValue(true)},
		{"Duration", slog.DurationValue(3 * time.Second), DurationValue(3 * time.Second)},
		{"Time", slog.TimeValue(now), TimeValue(now)},
		{"Any", slog.AnyValue(cs), AnyValue(cs)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FromSlogValue(tc.sv)
			if !got.Equal(tc.want) {
				t.Errorf("FromSlogValue(%v) = %v (%v), want %v (%v)", tc.sv, got, got.Kind(), tc.want, tc.want.Kind())
			}
		})
	}
}

func TestFromSlogValueLazyLogValuer(t *testing.T) {
	evalCount := 0
	lv := stubSlogLogValuer{
		called: &evalCount,
		fn: func() slog.Value {
			return slog.GroupValue(
				slog.String("token", "***"),
				slog.Int("ttl", 3600),
			)
		},
	}

	v := FromSlogValue(slog.AnyValue(lv))

	t.Run("not_evaluated_during_conversion", func(t *testing.T) {
		if v.Kind() != KindLogValuer {
			t.Fatalf("Kind() = %v, want KindLogValuer", v.Kind())
		}
		if evalCount != 0 {
			t.Fatalf("LogValuer evaluated eagerly during conversion: evalCount = %d", evalCount)
		}
	})

	t.Run("evaluated_on_Resolve", func(t *testing.T) {
		resolved := v.Resolve(context.Background())
		if evalCount != 1 {
			t.Fatalf("evalCount after Resolve = %d, want 1", evalCount)
		}
		if resolved.Kind() != KindGroup || len(resolved.Group()) != 2 {
			t.Fatalf("resolved value = %+v (kind=%v), want KindGroup with 2 fields", resolved, resolved.Kind())
		}
	})
}

func TestFromSlogRecord(t *testing.T) {
	now := time.Now().UTC()

	t.Run("metadata_and_empty_group_filtering", func(t *testing.T) {
		evalCount := 0
		lazy := stubSlogLogValuer{
			called: &evalCount,
			fn:     func() slog.Value { return slog.StringValue("lazy_ok") },
		}

		sr := slog.NewRecord(now, slog.LevelError, "slog event", 0)
		sr.AddAttrs(
			slog.String("k1", "v1"),
			slog.Group("empty1"),
			slog.Group("nested_empty", slog.Group("deep_empty")),
			slog.Group("valid_group",
				slog.Int("code", 500),
				slog.Group("sub_empty"),
			),
			slog.Any("lazy", lazy),
		)

		r := FromSlogRecord(sr)

		if r.Level != LevelError || r.Message != "slog event" {
			t.Fatalf("Record header = (level=%v, msg=%q), want (LevelError, \"slog event\")", r.Level, r.Message)
		}
		if evalCount != 0 {
			t.Fatalf("FromSlogRecord eagerly evaluated LogValuer: evalCount = %d", evalCount)
		}
		if r.NumFields() != 3 {
			t.Fatalf("NumFields() = %d, want 3", r.NumFields())
		}

		var gotKeys []string
		r.Fields(func(f Field) bool {
			gotKeys = append(gotKeys, f.Key)
			if f.Key == "valid_group" && len(f.Value.Group()) != 1 {
				t.Errorf("valid_group children len = %d, want 1", len(f.Value.Group()))
			}
			return true
		})
		if len(gotKeys) != 3 || gotKeys[0] != "k1" || gotKeys[1] != "valid_group" || gotKeys[2] != "lazy" {
			t.Fatalf("field order/keys = %v, want [k1 valid_group lazy]", gotKeys)
		}
	})

	t.Run("inline_within_5_attrs_zero_alloc", func(t *testing.T) {
		sr := slog.NewRecord(now, slog.LevelInfo, "inline", 0)
		sr.AddAttrs(
			slog.String("a", "1"),
			slog.Int("b", 2),
			slog.Bool("c", true),
			slog.Duration("d", time.Millisecond),
			slog.Time("e", now),
		)

		allocs := testing.AllocsPerRun(100, func() {
			_ = FromSlogRecord(sr)
		})
		if allocs != 0 {
			t.Errorf("FromSlogRecord (<=5 attrs) allocs = %v, want 0", allocs)
		}
	})

	t.Run("overflow_more_than_5_attrs_preserves_order", func(t *testing.T) {
		sr := slog.NewRecord(now, slog.LevelWarn, "overflow", 0)
		sr.AddAttrs(
			slog.Int("f1", 1),
			slog.Int("f2", 2),
			slog.Int("f3", 3),
			slog.Int("f4", 4),
			slog.Int("f5", 5),
			slog.Int("f6", 6),
			slog.Int("f7", 7),
		)
		rec := FromSlogRecord(sr)
		if rec.NumFields() != 7 {
			t.Fatalf("NumFields() = %d, want 7", rec.NumFields())
		}
		idx := 1
		rec.Fields(func(f Field) bool {
			if f.Value.Int64() != int64(idx) {
				t.Errorf("field #%d (%s) = %d, want %d", idx, f.Key, f.Value.Int64(), idx)
			}
			idx++
			return true
		})
	})
}

func BenchmarkFromSlogValue(b *testing.B) {
	sv := slog.StringValue("benchmark")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = FromSlogValue(sv)
	}
}

func BenchmarkFromSlogRecordInline(b *testing.B) {
	now := time.Now().UTC()
	sr := slog.NewRecord(now, slog.LevelInfo, "http request", 0)
	sr.AddAttrs(
		slog.String("method", "GET"),
		slog.String("path", "/v1/items"),
		slog.Int("status", 200),
		slog.Duration("cost", 12*time.Millisecond),
		slog.Bool("hit", true),
	)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = FromSlogRecord(sr)
	}
}

func BenchmarkFromSlogRecordOverflow(b *testing.B) {
	now := time.Now().UTC()
	sr := slog.NewRecord(now, slog.LevelInfo, "http request", 0)
	sr.AddAttrs(
		slog.String("k1", "v1"),
		slog.String("k2", "v2"),
		slog.String("k3", "v3"),
		slog.String("k4", "v4"),
		slog.String("k5", "v5"),
		slog.String("k6", "v6"),
		slog.String("k7", "v7"),
	)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = FromSlogRecord(sr)
	}
}
