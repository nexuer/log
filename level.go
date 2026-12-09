package log

import (
	"math"
	"strconv"
	"strings"
)

// Level is a logger level.
type Level int

const (
	LevelDebug Level = -4
	LevelInfo  Level = 0
	LevelWarn  Level = 4
	LevelError Level = 8
	LevelFatal Level = 12
)

func (l Level) Enabled(level Level) bool {
	return level >= l
}

func (l Level) appendTo(dst []byte) []byte {
	if s := l.exactName(); s != "" {
		return append(dst, s...)
	}
	return l.appendOffsetTo(dst)
}

func (l Level) appendOffsetTo(dst []byte) []byte {
	var base string
	var offset Level
	switch {
	case l < LevelInfo:
		base, offset = "DEBUG", l-LevelDebug
	case l < LevelWarn:
		base, offset = "INFO", l-LevelInfo
	case l < LevelError:
		base, offset = "WARN", l-LevelWarn
	case l < LevelFatal:
		base, offset = "ERROR", l-LevelError
	default:
		base, offset = "FATAL", l-LevelFatal
	}
	dst = append(dst, base...)
	if offset > 0 {
		dst = append(dst, '+')
	}
	return strconv.AppendInt(dst, int64(offset), 10)
}

func (l Level) exactName() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	case LevelFatal:
		return "FATAL"
	default:
		return ""
	}
}

func (l Level) String() string {
	if s := l.exactName(); s != "" {
		return s
	}
	// 非标准偏移级别：栈上预留 24 字节小数组，避免多次扩容，最后只做 1 次 string 分配
	var buf [32]byte
	return string(l.appendOffsetTo(buf[:0]))
}

// ParseLevel parses a level name with an optional signed offset. Invalid input
// falls back to [LevelInfo].
func ParseLevel(s string) Level {
	s = strings.TrimSpace(s)
	offset := 0
	if i := strings.IndexAny(s, "+-"); i >= 0 {
		var err error
		offset, err = strconv.Atoi(s[i:])
		if err != nil {
			return LevelInfo
		}
		s = s[:i]
	}
	var l Level
	switch {
	case strings.EqualFold(s, "DEBUG"):
		l = LevelDebug
	case strings.EqualFold(s, "INFO"):
		l = LevelInfo
	case strings.EqualFold(s, "WARN"):
		l = LevelWarn
	case strings.EqualFold(s, "ERROR"):
		l = LevelError
	case strings.EqualFold(s, "FATAL"):
		l = LevelFatal
	default:
		return LevelInfo
	}
	if offset > 0 && l > math.MaxInt-Level(offset) || offset < 0 && l < math.MinInt-Level(offset) {
		return LevelInfo
	}
	return l + Level(offset)
}
