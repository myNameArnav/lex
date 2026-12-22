package screens

import (
	"encoding/binary"
	"strings"
	"testing"
)

// answer builds a DNS answer; names are dotted, and a leading label may
// itself hold dots if given with \x00 separators.
func answer(recs ...func([]byte) []byte) []byte {
	b := []byte{0, 0, 0x84, 0, 0, 0, 0, byte(len(recs)), 0, 0, 0, 0}
	for _, r := range recs {
		b = r(b)
	}
	return b
}

func encodeName(labels ...string) []byte {
	var b []byte
	for _, l := range labels {
		b = append(append(b, byte(len(l))), l...)
	}
	return append(b, 0)
}

func rr(name []byte, typ uint16, data []byte) func([]byte) []byte {
	return func(b []byte) []byte {
		b = append(b, name...)
		b = binary.BigEndian.AppendUint16(b, typ)
		b = append(b, 0, 1, 0, 0, 0, 120)
		b = binary.BigEndian.AppendUint16(b, uint16(len(data)))
		return append(b, data...)
	}
}

func txt(kv ...string) []byte {
	var b []byte
	for _, s := range kv {
		b = append(append(b, byte(len(s))), s...)
	}
	return b
}

func TestParseAnswer(t *testing.T) {
	castInst := encodeName("Model-abc123", "_googlecast", "_tcp", "local")
	fcInst := encodeName("Den 2.0 TV", "_fcast", "_tcp", "local")
	srv := append([]byte{0, 0, 0, 0, 0x1f, 0x90}, encodeName("host", "local")...) // port 8080
	b := answer(
		rr(encodeName("_googlecast", "_tcp", "local"), typePTR, castInst),
		rr(castInst, typeTXT, txt("id=abc123", "fn=Living Room\x07 TV", "md=Chromecast")),
		rr(encodeName("_fcast", "_tcp", "local"), typePTR, fcInst),
		rr(fcInst, typeSRV, srv),
		rr(fcInst, typeTXT, txt("v=4", "fp=QvrqvvBvKimMvIvJElsiQeiviSXvefqpiZYVxKXZOWc=")),
		rr(encodeName("other", "_http", "_tcp", "local"), typeTXT, txt("fn=Printer")),
	)
	got := map[string]Device{}
	for _, d := range parseAnswer(b, "192.0.2.7") {
		got[d.Kind] = d
	}
	if d := got[Cast]; d.Name != "Living Room TV" || d.Model != "Chromecast" || d.Addr != "192.0.2.7:8009" || !strings.HasPrefix(d.ID, "cast-") {
		t.Errorf("cast = %+v", d)
	}
	if d := got[FCast]; d.Name != "Den 2.0 TV" || d.Addr != "192.0.2.7:8080" || !strings.HasPrefix(d.ID, "fcast-") || d.Key != "QvrqvvBvKimMvIvJElsiQeiviSXvefqpiZYVxKXZOWc=" {
		t.Errorf("fcast = %+v", d)
	}
	if len(got) != 2 {
		t.Errorf("%d devices", len(got))
	}
	// A question, as this package sends, isn't an answer.
	if ds := parseAnswer(query(), "192.0.2.7"); len(ds) != 0 {
		t.Errorf("query read as %v", ds)
	}
	for i := range b {
		parseAnswer(b[:i], "192.0.2.7") // must not panic
	}
}

func FuzzParseAnswer(f *testing.F) {
	f.Add(answer(rr(encodeName("a", "_fcast", "_tcp", "local"), typeTXT, txt("x=y"))))
	f.Add([]byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0xc0, 12})
	f.Fuzz(func(t *testing.T, b []byte) { parseAnswer(b, "192.0.2.7") })
}
