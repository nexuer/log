package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nexuer/log/internal/buffer"
)

type jsonHandler struct {
	handler *commonHandler
}

// NewJSONHandler returns a [Handler] that writes JSON records.
func NewJSONHandler(opts *HandlerOptions) Handler {
	return &jsonHandler{
		handler: newCommonHandler(opts, appendJSONMarshal),
	}
}

func (h *jsonHandler) common() *commonHandler {
	return h.handler
}

func (h *jsonHandler) WithFields(fields ...Field) Handler {
	return &jsonHandler{
		handler: h.handler.withFields(fields),
	}
}

func (h *jsonHandler) WithGroup(name string) Handler {
	return &jsonHandler{
		handler: h.handler.withGroup(name),
	}
}

func (h *jsonHandler) Handle(ctx context.Context, w io.Writer, r Record) error {
	return h.handler.handle(ctx, w, r)
}

func appendJSONValue(s *handleState, v Value, k Kind) error {
	switch k {
	case KindString:
		s.appendString(v.str())
	case KindInt64:
		*s.buf = strconv.AppendInt(*s.buf, int64(v.num), 10)
	case KindUint64:
		*s.buf = strconv.AppendUint(*s.buf, v.num, 10)
	case KindFloat64:
		f := v.float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return s.h.appendJSONMarshal(s.buf, f)
		}
		*s.buf = strconv.AppendFloat(*s.buf, f, 'g', -1, 64)
	case KindBool:
		*s.buf = strconv.AppendBool(*s.buf, v.bool())
	case KindDuration:
		*s.buf = strconv.AppendInt(*s.buf, int64(v.duration()), 10)
	case KindTime:
		s.appendTime(v)
	case KindCaller:
		s.appendCaller(v)
	case KindStack:
		s.appendStack(v)
	case KindError:
		err := v.error()
		if err == nil {
			_, _ = s.buf.WriteString("null")
			return nil
		}
		if _, jm := err.(json.Marshaler); !jm {
			s.appendString(err.Error())
			return nil
		}
		return s.h.appendJSONMarshal(s.buf, err)
	case KindAny:
		a := v.Any()
		if a == nil {
			_, _ = s.buf.WriteString("null")
			return nil
		}
		if appendJSONSlice(s, a) {
			return nil
		}
		return s.h.appendJSONMarshal(s.buf, a)
	default:
		panic(fmt.Sprintf("bad kind: %s", k))
	}
	return nil
}

func appendJSONTime(s *handleState, t time.Time) {
	if y := t.Year(); y < 0 || y >= 10000 {
		s.appendError(errors.New("time.Time year outside of range [0,9999]"))
		return
	}
	if _, offset := t.Zone(); offset <= -24*60*60 || offset >= 24*60*60 {
		s.appendError(errors.New("time.Time zone offset outside of range [-24h,24h)"))
		return
	}
	_ = s.buf.WriteByte('"')
	*s.buf = t.AppendFormat(*s.buf, time.RFC3339Nano)
	_ = s.buf.WriteByte('"')
}

func appendJSONSlice(s *handleState, value any) bool {
	switch values := value.(type) {
	case []int:
		if values == nil {
			_, _ = s.buf.WriteString("null")
			return true
		}
		_ = s.buf.WriteByte('[')
		for i, val := range values {
			if i > 0 {
				_ = s.buf.WriteByte(',')
			}
			*s.buf = strconv.AppendInt(*s.buf, int64(val), 10)
		}
		_ = s.buf.WriteByte(']')
		return true
	case []string:
		if values == nil {
			_, _ = s.buf.WriteString("null")
			return true
		}
		_ = s.buf.WriteByte('[')
		for i, val := range values {
			if i > 0 {
				_ = s.buf.WriteByte(',')
			}
			s.appendString(val)
		}
		_ = s.buf.WriteByte(']')
		return true
	case []time.Time:
		if values == nil {
			_, _ = s.buf.WriteString("null")
			return true
		}
		for _, val := range values {
			if year := val.Year(); year < 0 || year >= 10000 {
				return false
			}
			_, offset := val.Zone()
			if offset <= -24*60*60 || offset >= 24*60*60 {
				return false
			}
		}
		_ = s.buf.WriteByte('[')
		for i, val := range values {
			if i > 0 {
				_ = s.buf.WriteByte(',')
			}
			appendJSONTime(s, val)
		}
		_ = s.buf.WriteByte(']')
		return true
	default:
		return false
	}
}

type jsonEncoder struct {
	buf  *bytes.Buffer
	json *json.Encoder
}

var jsonEncoderPool = sync.Pool{
	New: func() any {
		enc := &jsonEncoder{
			buf: new(bytes.Buffer),
		}
		enc.json = json.NewEncoder(enc.buf)
		enc.json.SetEscapeHTML(false)
		return enc
	},
}

func appendJSONMarshal(buf *buffer.Buffer, v any) error {
	j := jsonEncoderPool.Get().(*jsonEncoder)
	defer func() {
		const maxBufferSize = 16 << 10
		if j.buf.Cap() > maxBufferSize {
			return
		}
		j.buf.Reset()
		jsonEncoderPool.Put(j)
	}()

	if err := j.json.Encode(v); err != nil {
		return err
	}
	bs := j.buf.Bytes()
	_, _ = buf.Write(bs[:len(bs)-1]) // remove Encoder.Encode's final newline
	return nil
}

// appendEscapedJSONString escapes s for JSON and appends it to buf.
// It does not surround the string in quotation marks.
//
// Modified from encoding/json/encode.go:encodeState.string,
// with escapeHTML set to false.
func appendEscapedJSONString(buf []byte, s string) []byte {
	char := func(b byte) { buf = append(buf, b) }
	str := func(s string) { buf = append(buf, s...) }

	start := 0
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if safeSet[b] {
				i++
				continue
			}
			if start < i {
				str(s[start:i])
			}
			char('\\')
			switch b {
			case '\\', '"':
				char(b)
			case '\n':
				char('n')
			case '\r':
				char('r')
			case '\t':
				char('t')
			default:
				// This encodes bytes < 0x20 except for \t, \n and \r.
				str(`u00`)
				char(hex[b>>4])
				char(hex[b&0xF])
			}
			i++
			start = i
			continue
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		if c == utf8.RuneError && size == 1 {
			if start < i {
				str(s[start:i])
			}
			str(`\ufffd`)
			i += size
			start = i
			continue
		}
		// U+2028 is LINE SEPARATOR.
		// U+2029 is PARAGRAPH SEPARATOR.
		if c == '\u2028' || c == '\u2029' {
			if start < i {
				str(s[start:i])
			}
			str(`\u202`)
			char(hex[c&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		str(s[start:])
	}
	return buf
}

const hex = "0123456789abcdef"

// Copied from encoding/json/tables.go.
var safeSet = [utf8.RuneSelf]bool{
	' ':      true,
	'!':      true,
	'"':      false,
	'#':      true,
	'$':      true,
	'%':      true,
	'&':      true,
	'\'':     true,
	'(':      true,
	')':      true,
	'*':      true,
	'+':      true,
	',':      true,
	'-':      true,
	'.':      true,
	'/':      true,
	'0':      true,
	'1':      true,
	'2':      true,
	'3':      true,
	'4':      true,
	'5':      true,
	'6':      true,
	'7':      true,
	'8':      true,
	'9':      true,
	':':      true,
	';':      true,
	'<':      true,
	'=':      true,
	'>':      true,
	'?':      true,
	'@':      true,
	'A':      true,
	'B':      true,
	'C':      true,
	'D':      true,
	'E':      true,
	'F':      true,
	'G':      true,
	'H':      true,
	'I':      true,
	'J':      true,
	'K':      true,
	'L':      true,
	'M':      true,
	'N':      true,
	'O':      true,
	'P':      true,
	'Q':      true,
	'R':      true,
	'S':      true,
	'T':      true,
	'U':      true,
	'V':      true,
	'W':      true,
	'X':      true,
	'Y':      true,
	'Z':      true,
	'[':      true,
	'\\':     false,
	']':      true,
	'^':      true,
	'_':      true,
	'`':      true,
	'a':      true,
	'b':      true,
	'c':      true,
	'd':      true,
	'e':      true,
	'f':      true,
	'g':      true,
	'h':      true,
	'i':      true,
	'j':      true,
	'k':      true,
	'l':      true,
	'm':      true,
	'n':      true,
	'o':      true,
	'p':      true,
	'q':      true,
	'r':      true,
	's':      true,
	't':      true,
	'u':      true,
	'v':      true,
	'w':      true,
	'x':      true,
	'y':      true,
	'z':      true,
	'{':      true,
	'|':      true,
	'}':      true,
	'~':      true,
	'\u007f': true,
}
