package stream

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"lex/internal/store"
)

// Cue is one subtitle line: when it's on screen and what it says, as plain
// text (tags stripped, lines joined).
type Cue struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// ParseVTT reads the cues of a WebVTT file. Repeats of the previous line
// (roll-up captions, karaoke) are dropped.
func ParseVTT(b []byte) []Cue {
	var out []Cue
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	var cur *Cue
	var lines []string
	flush := func() {
		if cur != nil {
			if t := cleanCue(strings.Join(lines, " ")); t != "" && (len(out) == 0 || out[len(out)-1].Text != t) {
				cur.Text = t
				out = append(out, *cur)
			}
		}
		cur, lines = nil, nil
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if i := strings.Index(line, "-->"); i >= 0 {
			flush()
			start, err1 := parseVTTTime(line[:i])
			rest := strings.Fields(line[i+3:])
			if len(rest) == 0 || err1 != nil {
				continue
			}
			end, err2 := parseVTTTime(rest[0])
			if err2 != nil {
				continue
			}
			cur = &Cue{Start: start, End: end}
			continue
		}
		if cur != nil {
			lines = append(lines, line)
		}
	}
	flush()
	return out
}

func parseVTTTime(s string) (float64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	parts := strings.Split(s, ":")
	var t float64
	for _, p := range parts {
		var v float64
		if _, err := fmt.Sscanf(p, "%g", &v); err != nil {
			return 0, err
		}
		t = t*60 + v
	}
	return t, nil
}

// cleanCue strips markup (<i>, <c.x>, {\an8}) and collapses whitespace.
func cleanCue(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '<' || r == '{':
			depth++
		case (r == '>' || r == '}') && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	t := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&nbsp;", " ", `\N`, " ", `\n`, " ").Replace(b.String())
	return strings.Join(strings.Fields(t), " ")
}

// Matcher finds a query in subtitle text, ignoring case, punctuation and
// apostrophes: "dont you" finds "Don't... you".
type Matcher struct{ q []rune }

// NewMatcher returns nil when q has nothing to search for.
func NewMatcher(q string) *Matcher {
	n, _ := fold(q)
	if len(n) == 0 {
		return nil
	}
	return &Matcher{q: n}
}

// Find returns the [start, end) rune offsets of the first match in text.
func (m *Matcher) Find(text string) (int, int, bool) {
	n, pos := fold(text)
	i := indexRunes(n, m.q)
	if i < 0 {
		return 0, 0, false
	}
	return pos[i], pos[i+len(m.q)-1] + 1, true
}

// fold lowercases letters and digits, turns runs of anything else into one
// space and drops apostrophes. pos maps each folded rune to its rune offset
// in s.
func fold(s string) (out []rune, pos []int) {
	i := 0
	space := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && len(out) > 0 {
				out = append(out, ' ')
				pos = append(pos, i-1)
			}
			space = false
			out = append(out, unicode.ToLower(r))
			pos = append(pos, i)
		case r == '\'' || r == '’' || r == '‘' || r == 'ʼ':
		default:
			space = true
		}
		i++
	}
	return out, pos
}

func indexRunes(s, sub []rune) int {
outer:
	for i := 0; i+len(sub) <= len(s); i++ {
		for j := range sub {
			if s[i+j] != sub[j] {
				continue outer
			}
		}
		return i
	}
	return -1
}

// Extracted reports whether embedded track idx of f has been extracted, so
// reading it is cheap.
func (s *Subs) Extracted(f *store.File, idx int) bool {
	if exists(s.cachePath(f, idx)) {
		return true
	}
	return exists(s.cachePathExt(f, idx, "ass"))
}

// Index extracts the embedded text subtitles of files one at a time in the
// background (for searching a whole show). While something is playing it
// only reads files from the SSD cache, like trickplay, so the hard drive
// stays free for playback.
func (s *Subs) Index(files []*store.File) {
	s.mu.Lock()
	if s.indexQ == nil {
		s.indexQ = map[int64]*store.File{}
	}
	for _, f := range files {
		if _, ok := s.indexQ[f.ID]; !ok {
			s.indexQ[f.ID] = f
			s.indexOrder = append(s.indexOrder, f.ID)
		}
	}
	start := !s.indexing && len(s.indexQ) > 0
	s.indexing = s.indexing || start
	s.mu.Unlock()
	if start {
		go s.indexLoop()
	}
}

// Indexing reports whether f is waiting for (or in) background extraction.
func (s *Subs) Indexing(fileID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.indexQ[fileID]
	return ok
}

func (s *Subs) indexLoop() {
	for {
		s.mu.Lock()
		var f *store.File
		for len(s.indexOrder) > 0 && f == nil {
			f = s.indexQ[s.indexOrder[0]]
			s.indexOrder = s.indexOrder[1:]
		}
		if f == nil {
			s.indexing = false
			s.indexQ = nil
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		for s.Busy != nil && s.Busy() && (s.Resolve == nil || s.Resolve(f) == f.Path) {
			time.Sleep(15 * time.Second)
		}
		if err := s.run(context.Background(), fmt.Sprintf("emb-%d", f.ID), func() error { return s.extractAll(f) }); err != nil {
			s.log.Errorf("subtitle index %d: %v", f.ID, err)
		}
		s.mu.Lock()
		delete(s.indexQ, f.ID)
		s.mu.Unlock()
	}
}
