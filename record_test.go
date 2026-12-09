package log

import (
	"log/slog"
	"testing"
)

func TestRecordInlineAndOverflow(t *testing.T) {
	r := NewRecord(LevelInfo, "request handled")

	// 前 5 个存入内联数组 front，后 2 个溢出至 back 切片
	r.AddFields(
		String("method", "GET"),
		String("path", "/api/v1/users"),
		Int("status", 200),
		Bool("cached", false),
		Int64("latency_ms", 12),
		String("region", "ap-northeast-1"),
		Int("retry", 0),
	)

	if r.NumFields() != 7 {
		t.Fatalf("NumFields() = %d, want 7", r.NumFields())
	}

	var keys []string
	r.Fields(func(f Field) bool {
		keys = append(keys, f.Key)
		return true
	})

	wantKeys := []string{"method", "path", "status", "cached", "latency_ms", "region", "retry"}
	if len(keys) != len(wantKeys) {
		t.Fatalf("iterated %d fields (%v), want %d (%v)", len(keys), keys, len(wantKeys), wantKeys)
	}
	for i := range wantKeys {
		if keys[i] != wantKeys[i] {
			t.Errorf("field[%d].Key = %q, want %q", i, keys[i], wantKeys[i])
		}
	}
}

func TestRecordFieldsEarlyStop(t *testing.T) {
	r := NewRecord(LevelWarn, "early stop")
	r.AddFields(
		Int("1", 1), Int("2", 2), Int("3", 3),
		Int("4", 4), Int("5", 5), Int("6", 6),
	)

	t.Run("stop_in_front_array", func(t *testing.T) {
		count := 0
		r.Fields(func(f Field) bool {
			count++
			return count < 3
		})
		if count != 3 {
			t.Errorf("visited %d fields before stop, want 3", count)
		}
	})

	t.Run("stop_in_back_slice", func(t *testing.T) {
		count := 0
		r.Fields(func(f Field) bool {
			count++
			return count < 6
		})
		if count != 6 {
			t.Errorf("visited %d fields before stop, want 6", count)
		}
	})
}

func TestRecordAddArgs(t *testing.T) {
	r := NewRecord(LevelInfo, "mixed args")
	r.Add(
		"k1", "v1",
		Int("k2", 42),
		slog.String("k3", "from_slog"),
		"k4", true,
		"k5", 3.14,
		"orphan_key", // 末尾孤立 key 应转换为 !BADKEY
	)

	if r.NumFields() != 6 {
		t.Fatalf("NumFields() = %d, want 6", r.NumFields())
	}

	var got []Field
	r.Fields(func(f Field) bool {
		got = append(got, f)
		return true
	})

	if got[0].Key != "k1" || got[1].Key != "k2" || got[2].Key != "k3" || got[5].Key != badKey {
		t.Errorf("parsed fields = %+v, want keys [k1 k2 k3 k4 k5 %s]", got, badKey)
	}
}

func TestRecordOmitEmptyGroups(t *testing.T) {
	t.Run("AddFields_omits_empty_and_nested_empty_groups", func(t *testing.T) {
		r := NewRecord(LevelInfo, "filter empty groups")
		r.AddFields(
			Group("empty1"),
			String("k1", "v1"),
			Group("empty2", Group("nested_empty")),
			Group("non_empty", String("sub", "val")),
		)

		if r.NumFields() != 2 {
			t.Fatalf("NumFields() = %d, want 2", r.NumFields())
		}
	})

	t.Run("Add_omits_empty_groups_without_consuming_inline_slots", func(t *testing.T) {
		r := NewRecord(LevelInfo, "filter empty args")
		r.Add(
			Group("empty_arg"),
			Group("empty_nested", Group("inner")),
			"k1", "v1",
			"k2", "v2",
			"k3", "v3",
		)
		if r.NumFields() != 3 {
			t.Fatalf("NumFields() = %d, want 3", r.NumFields())
		}
		if r.nFront != 3 || len(r.back) != 0 {
			t.Errorf("nFront=%d, len(back)=%d, want nFront=3, len(back)=0", r.nFront, len(r.back))
		}
	})
}

func TestRecordCloneAndBugGuard(t *testing.T) {
	base := NewRecord(LevelInfo, "base")
	base.Add("1", 1, "2", 2, "3", 3, "4", 4, "5", 5)
	// 手动制造 cap > len 的场景（模拟多次 AddFields 后仍有剩余容量）
	base.back = make([]Field, 1, 4)
	base.back[0] = Int("6", 6)

	t.Run("cloned_records_do_not_overwrite_each_other", func(t *testing.T) {
		c1 := base.Clone()
		c2 := base.Clone()
		c1.AddFields(String("from", "c1"))
		c2.AddFields(String("from", "c2"))

		if c1.NumFields() != 7 || c2.NumFields() != 7 {
			t.Fatalf("NumFields = (%d, %d), want (7, 7)", c1.NumFields(), c2.NumFields())
		}
		if c1.back[1].Value.String() != "c1" || c2.back[1].Value.String() != "c2" {
			t.Errorf("cloned records interfered: c1.back[1]=%v, c2.back[1]=%v", c1.back[1], c2.back[1])
		}
	})

	t.Run("uncloned_shallow_copy_triggers_BUG_guard", func(t *testing.T) {
		shallow1 := base
		shallow2 := base
		shallow1.AddFields(String("a", "1"))
		shallow2.AddFields(String("b", "2"))

		hasBugField := false
		shallow2.Fields(func(f Field) bool {
			if f.Key == "!BUG" {
				hasBugField = true
				return false
			}
			return true
		})
		if !hasBugField {
			t.Errorf("expected !BUG guard field when appending to uncloned shallow copy")
		}
	})
}

func TestRecordZeroAllocations(t *testing.T) {
	t.Run("inline_AddFields_5_fields", func(t *testing.T) {
		allocs := testing.AllocsPerRun(100, func() {
			r := NewRecord(LevelInfo, "hot path fields")
			r.AddFields(
				String("k1", "v1"),
				Int("k2", 42),
				Bool("k3", true),
				Int64("k4", 100),
				String("k5", "v5"),
			)
			r.Fields(func(f Field) bool { return true })
		})
		if allocs != 0 {
			t.Errorf("Record inline AddFields allocs = %v, want 0", allocs)
		}
	})

	t.Run("inline_Add_known_scalar_KV", func(t *testing.T) {
		allocs := testing.AllocsPerRun(100, func() {
			r := NewRecord(LevelInfo, "hot path kv")
			r.Add(
				"k1", "v1",
				"k2", "v2",
				"k3", true,
			)
		})
		if allocs != 0 {
			t.Errorf("Record inline Add allocs = %v, want 0", allocs)
		}
	})
}

func BenchmarkRecordInline5Fields(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r := NewRecord(LevelInfo, "user login")
		r.AddFields(
			String("user_id", "u_123456"),
			String("ip", "192.168.1.10"),
			Int("status", 200),
			Bool("mfa", true),
			Int64("cost_us", 350),
		)
		r.Fields(func(f Field) bool { return true })
	}
}

func BenchmarkRecordInline3KV(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r := NewRecord(LevelInfo, "user login")
		r.Add(
			"user_id", "u_123456",
			"ip", "192.168.1.10",
			"mfa", true,
		)
		r.Fields(func(f Field) bool { return true })
	}
}

func BenchmarkRecordOverflow10Fields(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r := NewRecord(LevelInfo, "complex event")
		r.AddFields(
			String("f1", "v1"), String("f2", "v2"), String("f3", "v3"),
			String("f4", "v4"), String("f5", "v5"), String("f6", "v6"),
			String("f7", "v7"), String("f8", "v8"), String("f9", "v9"),
			String("f10", "v10"),
		)
		r.Fields(func(f Field) bool { return true })
	}
}

func BenchmarkRecordOverflow10KV(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r := NewRecord(LevelInfo, "complex event")
		r.Add(
			"f1", "v1", "f2", "v2", "f3", "v3",
			"f4", "v4", "f5", "v5", "f6", "v6",
			"f7", "v7", "f8", "v8", "f9", "v9",
			"f10", "v10",
		)
		r.Fields(func(f Field) bool { return true })
	}
}
