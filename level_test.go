package log

import (
	"math"
	"strconv"
	"testing"
)

func TestLevelStringAndParse(t *testing.T) {
	tests := []struct {
		level Level
		want  string
	}{
		{LevelDebug, "DEBUG"},
		{LevelInfo, "INFO"},
		{LevelWarn, "WARN"},
		{LevelError, "ERROR"},
		{LevelFatal, "FATAL"},
		{LevelDebug - 1, "DEBUG-1"},
		{LevelDebug + 2, "DEBUG+2"},
		{LevelInfo + 1, "INFO+1"},
		{LevelWarn + 3, "WARN+3"},
		{LevelError + 2, "ERROR+2"},
		{LevelFatal + 10, "FATAL+10"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := tt.level.String()
			if got != tt.want {
				t.Errorf("Level(%d).String() = %q, want %q", tt.level, got, tt.want)
			}

			if parsed := ParseLevel(got); parsed != tt.level {
				t.Errorf("ParseLevel(%q) = %d, want %d", got, parsed, tt.level)
			}

			buf := tt.level.appendTo(nil)
			if string(buf) != tt.want {
				t.Errorf("Level(%d).appendTo() = %q, want %q", tt.level, string(buf), tt.want)
			}
		})
	}
}

func TestParseLevelEdgeCases(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  Level
	}{
		{"lowercase", "debug", LevelDebug},
		{"trimmed_spaces", "  info  ", LevelInfo},
		{"mixed_case_newline", "Warn+2\n", LevelWarn + 2},
		{"tab_negative_offset", "\terror-1", LevelError - 1},
		{"plus_zero", "FATAL+0", LevelFatal},
		{"minus_zero", "info-0", LevelInfo},
		{"empty_fallback", "", LevelInfo},
		{"spaces_fallback", "   ", LevelInfo},
		{"unknown_fallback", "UNKNOWN", LevelInfo},
		{"trailing_plus_fallback", "INFO+", LevelInfo},
		{"trailing_minus_fallback", "INFO-", LevelInfo},
		{"invalid_offset_fallback", "INFO+abc", LevelInfo},
		{"missing_base_fallback", "+2", LevelInfo},
		{"overflow_positive_max_int", "FATAL+" + strconv.Itoa(math.MaxInt), LevelInfo},
		{"overflow_negative_max_int", "DEBUG-" + strconv.Itoa(math.MaxInt), LevelInfo},
		{"overflow_huge_number", "INFO+99999999999999999999999", LevelInfo},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseLevel(tt.input); got != tt.want {
				t.Errorf("ParseLevel(%q) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}

func TestLevelEnable(t *testing.T) {
	t.Run("same_level_enabled", func(t *testing.T) {
		if !LevelInfo.Enabled(LevelInfo) {
			t.Fatal("LevelInfo.Enabled(LevelInfo) = false, want true")
		}
	})

	t.Run("higher_level_enabled", func(t *testing.T) {
		if !LevelInfo.Enabled(LevelWarn) {
			t.Fatal("LevelInfo.Enabled(LevelWarn) = false, want true")
		}
	})

	t.Run("lower_level_disabled", func(t *testing.T) {
		if LevelInfo.Enabled(LevelDebug) {
			t.Fatal("LevelInfo.Enabled(LevelDebug) = true, want false")
		}
	})
}

func TestLevelZeroAllocations(t *testing.T) {
	t.Run("standard_String", func(t *testing.T) {
		allocs := testing.AllocsPerRun(100, func() {
			_ = LevelInfo.String()
			_ = LevelError.String()
		})
		if allocs != 0 {
			t.Errorf("Level.String() standard level allocs = %v, want 0", allocs)
		}
	})

	t.Run("appendTo_with_reused_buffer", func(t *testing.T) {
		buf := make([]byte, 0, 64)
		allocs := testing.AllocsPerRun(100, func() {
			b := buf[:0]
			b = LevelInfo.appendTo(b)
			_ = (LevelWarn + 2).appendTo(b)
		})
		if allocs != 0 {
			t.Errorf("Level.appendTo() allocs = %v, want 0", allocs)
		}
	})

	t.Run("ParseLevel", func(t *testing.T) {
		allocs := testing.AllocsPerRun(100, func() {
			_ = ParseLevel("warn+2")
			_ = ParseLevel("  error  ")
		})
		if allocs != 0 {
			t.Errorf("ParseLevel() allocs = %v, want 0", allocs)
		}
	})
}

func BenchmarkLevelStringStandard(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = LevelInfo.String()
	}
}

func BenchmarkLevelStringOffset(b *testing.B) {
	l := LevelInfo + 2
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = l.String()
	}
}

func BenchmarkLevelAppendToStandard(b *testing.B) {
	buf := make([]byte, 0, 64)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buf = LevelInfo.appendTo(buf[:0])
	}
}

func BenchmarkLevelAppendToOffset(b *testing.B) {
	buf := make([]byte, 0, 64)
	l := LevelWarn + 1
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buf = l.appendTo(buf[:0])
	}
}

func BenchmarkParseLevel(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = ParseLevel("warn+2")
	}
}
