package flat

import (
	"testing"
)

func TestRoundTrip(t *testing.T) {
	b := Encode(Table{uint8(7), Table{nil, uint64(1 << 40), "héllo", true, []Table{{uint32(5), "a"}, {}, {nil, "c"}}, uint32(9), float32(1), uint16(3), ""}})
	r := Decode(b).Table(1)
	if Decode(b).Uint8(0) != 7 || r.Has(0) || r.Uint64(1) != 1<<40 || r.String(2) != "héllo" || !r.Bool(3) || r.Uint32(5) != 9 || r.Float32(6) != 1 || !r.Has(8) || r.Has(20) {
		t.Errorf("%x", b)
	}
	if l := r.Tables(4); len(l) != 3 || l[0].Uint32(0) != 5 || l[0].String(1) != "a" || l[1].Has(0) || l[2].String(1) != "c" {
		t.Errorf("list %v", l)
	}
}

func TestStrings(t *testing.T) {
	r := Decode(Encode(Table{nil, []string{"h264", "", "hdr10+"}, "x"}))
	if l := r.Strings(1); len(l) != 3 || l[0] != "h264" || l[1] != "" || l[2] != "hdr10+" || r.String(2) != "x" || len(r.Strings(0)) != 0 {
		t.Errorf("%q", l)
	}
}

// Whatever a TV sends, reading it doesn't panic or run away.
func FuzzDecode(f *testing.F) {
	f.Add(Encode(Table{uint8(13), Table{[]Table{{uint32(5), "a"}}, "x", uint64(3)}}))
	f.Fuzz(func(t *testing.T, b []byte) {
		r := Decode(b)
		for range 3 {
			for n := range 5 {
				r.Has(n)
				r.Bool(n)
				r.Uint32(n)
				r.Uint64(n)
				r.String(n)
				r.Strings(n)
				for _, x := range r.Tables(n) {
					x.String(1)
				}
			}
			r = r.Table(1)
		}
	})
}
