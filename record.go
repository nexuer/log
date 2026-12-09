package log

import (
	"log/slog"
	"slices"
)

const nFieldsInline = 5

type Record struct {
	// Message is the log message.
	Message string

	// Level is the severity level of the log event.
	Level Level

	// Unexported callsite PCs captured at the logging entry point.
	// pc0 holds the single-frame fast path (skip == 0) without slice escape;
	// pcs holds a multi-frame window (pcs[0] corresponds to skip == 0) when
	// skip > 0 callers or stack traces are requested.
	pc0 uintptr
	pcs []uintptr

	// Inline storage for the first nFieldsInline fields (allocated on the stack).
	front  [nFieldsInline]Field
	nFront int

	// Overflow storage when more than nFieldsInline fields are added.
	back []Field
}

// NewRecord creates a [Record] from the given level and message.
// Callers may add fields afterwards using [Record.AddFields] or [Record.Add].
func NewRecord(level Level, msg string) Record {

	return Record{
		Level:   level,
		Message: msg,
	}
}

// Clone returns a copy of the record with no shared slice state.
func (r Record) Clone() Record {
	r.back = slices.Clip(r.back)
	if len(r.pcs) > 0 {
		r.pcs = slices.Clone(r.pcs)
	}
	return r
}

// CallerPC returns the captured program counter at the given skip offset
// relative to the log call site (skip == 0 is the direct caller).
func (r Record) CallerPC(skip int) (uintptr, bool) {
	if skip < 0 {
		return 0, false
	}
	if len(r.pcs) > 0 {
		if skip < len(r.pcs) {
			return r.pcs[skip], true
		}
		return 0, false
	}
	if skip == 0 && r.pc0 != 0 {
		return r.pc0, true
	}
	return 0, false
}

// Callers returns the captured program counters starting at the log call site,
// or nil if no callsite PCs were captured.
func (r Record) Callers() []uintptr {
	if len(r.pcs) > 0 {
		return r.pcs
	}
	if r.pc0 != 0 {
		return []uintptr{r.pc0}
	}
	return nil
}

func (r *Record) setPC(pc uintptr) {
	r.pc0 = pc
	r.pcs = nil
}

func (r *Record) setPCs(pcs []uintptr) {
	r.pcs = pcs
	if len(pcs) > 0 {
		r.pc0 = pcs[0]
	} else {
		r.pc0 = 0
	}
}

// NumFields returns the number of fields in the record.
func (r Record) NumFields() int {
	return r.nFront + len(r.back)
}

// Fields calls f on each field in the record in order.
// Iteration stops if f returns false.
func (r Record) Fields(f func(Field) bool) {
	for i := 0; i < r.nFront; i++ {
		if !f(r.front[i]) {
			return
		}
	}
	for _, field := range r.back {
		if !f(field) {
			return
		}
	}
}

// AddFields appends the given [Field]s to the record.
func (r *Record) AddFields(fields ...Field) {
	var i int
	for i = 0; i < len(fields) && r.nFront < len(r.front); i++ {
		f := fields[i]
		if f.Value.isEmptyGroup() {
			continue
		}
		r.front[r.nFront] = f
		r.nFront++
	}
	// Guard against unsafe concurrent append on a shallow-copied Record.
	if cap(r.back) > len(r.back) {
		end := r.back[:len(r.back)+1][len(r.back)]
		if !end.isEmpty() {
			r.back = slices.Clip(r.back)
			r.back = append(r.back, String("!BUG", "AddFields unsafely called on copy of Record made without using Record.Clone"))
		}
	}
	ne := countEmptyGroups(fields[i:])
	r.back = slices.Grow(r.back, len(fields[i:])-ne)
	for _, f := range fields[i:] {
		if !f.Value.isEmptyGroup() {
			r.back = append(r.back, f)
		}
	}
}

// Add converts the given alternating key-value pairs (or [Field] / [slog.Attr])
// into [Field]s and appends them to the record, omitting empty groups.
func (r *Record) Add(args ...any) {
	var f Field
	for len(args) > 0 {
		f, args = argsToField(args)
		if f.Value.isEmptyGroup() {
			continue
		}
		if r.nFront < len(r.front) {
			r.front[r.nFront] = f
			r.nFront++
		} else {
			if r.back == nil {
				r.back = make([]Field, 0, countFields(args)+1)
			}
			r.back = append(r.back, f)
		}
	}
}

// countFields returns the number of Fields that would be created from args.
func countFields(args []any) int {
	n := 0
	for i := 0; i < len(args); i++ {
		n++
		if _, ok := args[i].(string); ok {
			i++
		}
	}
	return n
}

func argsToField(args []any) (Field, []any) {
	switch x := args[0].(type) {
	case string:
		if len(args) == 1 {
			return String(badKey, x), nil
		}
		return Any(x, args[1]), args[2:]

	case Field:
		return x, args[1:]

	case slog.Attr:
		return FromSlogAttr(x), args[1:]

	default:
		return Any(badKey, x), args[1:]
	}
}
