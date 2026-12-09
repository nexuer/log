package log

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
)

func TestFieldConstructorsAndString(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	errSample := errors.New("eof")

	cases := []struct {
		name  string
		field Field
		want  string
	}{
		{"String", String("k", "v"), "k=v"},
		{"Int", Int("i", -1), "i=-1"},
		{"Int64", Int64("i64", 64), "i64=64"},
		{"Uint64", Uint64("u64", 128), "u64=128"},
		{"Float64", Float64("f", 1.25), "f=1.25"},
		{"Bool", Bool("b", true), "b=true"},
		{"Time", Time("t", now), "t=2026-12-07T10:00:00Z"},
		{"FormatTime", FormatTime("ft", now, "2006/01/02"), "ft=2026/12/07"},
		{"Duration", Duration("d", 2*time.Second), "d=2s"},
		{"Err", Err(errSample), "error=eof"},
		{"NamedErr", NamedErr("cause", errSample), "cause=eof"},
		{"Any", Any("any", 99), "any=99"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.field.String(); got != tc.want {
				t.Errorf("%s Field.String() = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

func TestFieldEqual(t *testing.T) {
	t.Run("same_key_and_equivalent_value", func(t *testing.T) {
		if !String("a", "1").Equal(Any("a", "1")) {
			t.Error("String(\"a\", \"1\") should equal Any(\"a\", \"1\")")
		}
	})

	t.Run("different_keys", func(t *testing.T) {
		if String("a", "1").Equal(String("b", "1")) {
			t.Error("String(\"a\", \"1\") must not equal String(\"b\", \"1\")")
		}
	})

	t.Run("different_values", func(t *testing.T) {
		if Int("a", 1).Equal(Int("a", 2)) {
			t.Error("Int(\"a\", 1) must not equal Int(\"a\", 2)")
		}
	})
}

func TestFieldExplicitZeroValuesPreserved(t *testing.T) {
	t.Run("zero_struct_is_empty", func(t *testing.T) {
		if !(Field{}).isEmpty() {
			t.Error("Field{} should be empty")
		}
		if !Any("", nil).isEmpty() {
			t.Error("Any(\"\", nil) should be empty")
		}
	})

	zeroFields := []struct {
		name  string
		field Field
	}{
		{"empty_string", String("s", "")},
		{"zero_int", Int("i", 0)},
		{"false_bool", Bool("b", false)},
		{"nil_any", Any("n", nil)},
		{"nil_err", Err(nil)},
	}

	for _, tc := range zeroFields {
		t.Run(tc.name, func(t *testing.T) {
			if tc.field.isEmpty() {
				t.Errorf("explicit zero field %s (%+v) must not be treated as empty", tc.name, tc.field)
			}
		})
	}
}

func TestFieldGroupRules(t *testing.T) {
	t.Run("empty_group_is_marked_empty", func(t *testing.T) {
		if !Group("empty").Value.isEmptyGroup() {
			t.Error("Group(\"empty\") should be marked as empty group")
		}
	})

	t.Run("nested_empty_groups_collapse", func(t *testing.T) {
		g := GroupFields("outer",
			Group("inner1"),
			GroupFields("inner2", Group("deep")),
		)
		if !g.Value.isEmptyGroup() {
			t.Errorf("nested empty groups should collapse to empty group, got %+v", g.Value.Group())
		}
	})

	t.Run("mixed_group_strips_only_empty_children", func(t *testing.T) {
		g := GroupFields("req",
			Group("ignored1"),
			String("method", "GET"),
			Group("ignored2", Group("deep")),
			Int("status", 200),
		)
		got := g.Value.Group()
		if len(got) != 2 || got[0].Key != "method" || got[1].Key != "status" {
			t.Fatalf("GroupFields kept unexpected children: %+v", got)
		}
	})

	t.Run("anonymous_non_empty_group_preserved", func(t *testing.T) {
		anon := GroupFields("", String("k", "v"))
		if anon.Value.isEmptyGroup() {
			t.Error("non-empty anonymous group (key == \"\") must not be treated as empty")
		}
	})

	t.Run("weak_args_fallback_to_BADKEY", func(t *testing.T) {
		weak := Group("meta",
			"k1", "v1",
			12345, // 非字符串 key
			Field{Key: "f1", Value: BoolValue(true)},
			slog.Int("s1", 7),
			"dangling_key", // 缺失配对值
		)
		items := weak.Value.Group()
		if len(items) != 5 {
			t.Fatalf("len(Group) = %d, want 5; items = %+v", len(items), items)
		}
		if items[1].Key != badKey || items[1].Value.Int64() != 12345 {
			t.Errorf("non-string key fallback = %+v, want %s=12345", items[1], badKey)
		}
		if items[4].Key != badKey || items[4].Value.String() != "dangling_key" {
			t.Errorf("dangling key fallback = %+v, want %s=\"dangling_key\"", items[4], badKey)
		}
	})
}

func TestFieldDynamicAndCaller(t *testing.T) {
	t.Run("Lazy", func(t *testing.T) {
		lazy := Lazy("dyn", func(ctx context.Context) Value {
			return StringValue("resolved")
		})
		if lazy.Key != "dyn" || lazy.Value.Kind() != KindValuer {
			t.Fatalf("Lazy() = %+v, want key=\"dyn\" and KindValuer", lazy)
		}
		if got := lazy.Value.Resolve(context.Background()).String(); got != "resolved" {
			t.Fatalf("Lazy().Value.Resolve() = %q, want %q", got, "resolved")
		}
	})

	t.Run("Caller_and_FullCaller", func(t *testing.T) {
		c := Caller("caller", 1)
		fc := FullCaller("full_caller", 1)
		if c.Key != "caller" || c.Value.Kind() != KindCaller {
			t.Errorf("Caller() = %+v, want KindCaller", c)
		}
		if fc.Key != "full_caller" || fc.Value.Kind() != KindCaller {
			t.Errorf("FullCaller() = %+v, want KindCaller", fc)
		}
	})

	t.Run("Stack_and_StackN", func(t *testing.T) {
		s := Stack("stack", 1)
		sn := StackN("stack_n", 1, 5)
		if s.Key != "stack" || s.Value.Kind() != KindStack {
			t.Errorf("Stack() = %+v, want KindStack", s)
		}
		if sn.Key != "stack_n" || sn.Value.Kind() != KindStack {
			t.Errorf("StackN() = %+v, want KindStack", sn)
		}
		if skip, n := sn.Value.stackConfig(); skip != 1 || n != 5 {
			t.Errorf("StackN stackConfig() = (%d, %d), want (1, 5)", skip, n)
		}
	})
}

func TestFieldZeroAllocations(t *testing.T) {
	now := time.Now().UTC()
	allocs := testing.AllocsPerRun(100, func() {
		_ = String("k", "v")
		_ = Int("i", 1)
		_ = Bool("b", true)
		_ = Time("t", now)
		_ = Caller("c", 2)
		_ = FullCaller("fc", 2)
		_ = Stack("stack", 1)
		_ = StackN("stack_n", 1, 10)
	})
	if allocs != 0 {
		t.Errorf("Field scalar/caller constructors allocs = %v, want 0", allocs)
	}
}

func BenchmarkFieldScalarConstructors(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = String("method", "POST")
		_ = Int("status", 201)
		_ = Bool("ok", true)
	}
}

func BenchmarkFieldGroupFields(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = GroupFields("user",
			Int64("id", 1001),
			String("role", "admin"),
		)
	}
}
