// Package flat reads and writes FlatBuffers (https://flatbuffers.dev), the
// little of them that FCast v4 needs, without a schema compiler: fields are
// named by their number in the schema.
package flat

import (
	"encoding/binary"
	"math"
)

var le = binary.LittleEndian

// Table is a table to write: its fields by number, nil where absent. A
// field is a bool, uint8, uint16, uint32, uint64 (also a struct of one),
// float32, string, []string, Table or []Table. A union takes two: its type (uint8)
// and its Table.
type Table []any

// Encode writes t as the root of a buffer.
func Encode(t Table) []byte {
	b := make([]byte, 4, 256)
	b, at := t.write(b)
	le.PutUint32(b, uint32(at))
	return b
}

func pad(b []byte, to int) []byte {
	for len(b)%to != 0 {
		b = append(b, 0)
	}
	return b
}

func size(v any) int {
	switch v.(type) {
	case nil:
		return 0
	case bool, uint8:
		return 1
	case uint16:
		return 2
	case uint64:
		return 8
	}
	return 4
}

// write appends t and what it refers to, and returns its position. What a
// table refers to comes after it, as those offsets are unsigned.
func (t Table) write(b []byte) ([]byte, int) {
	vt := 4 + 2*len(t)
	// The table starts on a multiple of 8, so aligning a field within it
	// aligns it in the buffer.
	for (len(b)+vt)%8 != 0 {
		b = append(b, 0)
	}
	vtAt := len(b)
	b = append(b, make([]byte, vt)...)
	at := len(b)
	b = le.AppendUint32(b, uint32(vt))
	where := make([]int, len(t))
	for i, v := range t {
		n := size(v)
		if n == 0 {
			continue
		}
		b = pad(b, n)
		where[i] = len(b)
		le.PutUint16(b[vtAt+4+2*i:], uint16(len(b)-at))
		switch v := v.(type) {
		case bool:
			if v {
				b = append(b, 1)
			} else {
				b = append(b, 0)
			}
		case uint8:
			b = append(b, v)
		case uint16:
			b = le.AppendUint16(b, v)
		case uint32:
			b = le.AppendUint32(b, v)
		case uint64:
			b = le.AppendUint64(b, v)
		case float32:
			b = le.AppendUint32(b, math.Float32bits(v))
		default:
			b = append(b, 0, 0, 0, 0) // an offset, set below
		}
	}
	le.PutUint16(b[vtAt:], uint16(vt))
	le.PutUint16(b[vtAt+2:], uint16(len(b)-at))
	for i, v := range t {
		var to int
		switch v := v.(type) {
		case string:
			b = pad(b, 4)
			to = len(b)
			b = append(append(le.AppendUint32(b, uint32(len(v))), v...), 0)
		case []string:
			b = pad(b, 4)
			to = len(b)
			b = le.AppendUint32(b, uint32(len(v)))
			b = append(b, make([]byte, 4*len(v))...)
			for j, e := range v {
				b = pad(b, 4)
				slot := to + 4 + 4*j
				le.PutUint32(b[slot:], uint32(len(b)-slot))
				b = append(append(le.AppendUint32(b, uint32(len(e))), e...), 0)
			}
		case Table:
			b, to = v.write(b)
		case []Table:
			b = pad(b, 4)
			to = len(b)
			b = le.AppendUint32(b, uint32(len(v)))
			b = append(b, make([]byte, 4*len(v))...)
			for j, e := range v {
				var p int
				b, p = e.write(b)
				slot := to + 4 + 4*j
				le.PutUint32(b[slot:], uint32(p-slot))
			}
		default:
			continue
		}
		le.PutUint32(b[where[i]:], uint32(to-where[i]))
	}
	return b, at
}

// Reader is a table being read. Whatever is absent, or points outside the
// buffer, reads as zero, so a reader needs no error checks.
type Reader struct {
	b  []byte
	at int
}

// Decode returns the root table of b.
func Decode(b []byte) Reader {
	r := Reader{b: b}
	return r.follow(0)
}

func (r Reader) u16(i int) int {
	if i < 0 || i+2 > len(r.b) {
		return 0
	}
	return int(le.Uint16(r.b[i:]))
}

func (r Reader) u32(i int) uint32 {
	if i < 0 || i+4 > len(r.b) {
		return 0
	}
	return le.Uint32(r.b[i:])
}

// follow returns the table that the offset at i points to.
func (r Reader) follow(i int) Reader {
	if n := int(r.u32(i)); n > 0 && n <= len(r.b)-i-4 {
		return Reader{r.b, i + n}
	}
	return Reader{}
}

// field returns where field n is, or -1.
func (r Reader) field(n int) int {
	if r.at <= 0 {
		return -1
	}
	vt := r.at - int(int32(r.u32(r.at)))
	if vt < 0 || 4+2*n+2 > r.u16(vt) {
		return -1
	}
	if o := r.u16(vt + 4 + 2*n); o > 0 {
		return r.at + o
	}
	return -1
}

// Has reports whether field n is present.
func (r Reader) Has(n int) bool { return r.field(n) >= 0 }

func (r Reader) Uint8(n int) uint8 {
	if i := r.field(n); i >= 0 && i < len(r.b) {
		return r.b[i]
	}
	return 0
}

func (r Reader) Bool(n int) bool       { return r.Uint8(n) != 0 }
func (r Reader) Uint32(n int) uint32   { return r.u32(r.field(n)) }
func (r Reader) Float32(n int) float32 { return math.Float32frombits(r.Uint32(n)) }

func (r Reader) Uint64(n int) uint64 {
	if i := r.field(n); i >= 0 && i+8 <= len(r.b) {
		return le.Uint64(r.b[i:])
	}
	return 0
}

func (r Reader) String(n int) string {
	if i := r.field(n); i >= 0 {
		return r.follow(i).text()
	}
	return ""
}

// text reads r as a string.
func (r Reader) text() string {
	if l := int(r.u32(r.at)); r.at > 0 && l <= len(r.b)-r.at-4 {
		return string(r.b[r.at+4 : r.at+4+l])
	}
	return ""
}

// Strings returns the strings listed in field n.
func (r Reader) Strings(n int) []string {
	l := r.Tables(n)
	out := make([]string, len(l))
	for i, s := range l {
		out[i] = s.text()
	}
	return out
}

// Table returns the table in field n; its fields are absent if it is.
func (r Reader) Table(n int) Reader {
	if i := r.field(n); i >= 0 {
		return r.follow(i)
	}
	return Reader{}
}

// Tables returns the tables listed in field n.
func (r Reader) Tables(n int) []Reader {
	v := r.Table(n)
	l := int(r.u32(v.at))
	if v.at <= 0 || l > (len(r.b)-v.at-4)/4 {
		return nil
	}
	out := make([]Reader, l)
	for j := range out {
		out[j] = r.follow(v.at + 4 + 4*j)
	}
	return out
}
