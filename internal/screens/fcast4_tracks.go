package screens

import (
	"strconv"
	"time"

	"lex/internal/flat"
)

// The tracks of an FCast v4 player. It numbers them itself, lists only what
// it can play, and may number them anew when a subtitle file is added. So
// which of them is which track of the file is worked out from their order.

const (
	// tracksIn is how long a player may take to list the tracks. The list
	// comes about when the video starts.
	tracksIn = 2 * time.Second
	// tracksSettle is how long it may take to report a change of track.
	// Until then what it reports is from before.
	tracksSettle = 5 * time.Second
)

// tracks4 is what is known of them, for one Load.
type tracks4 struct {
	media  Media
	added  map[int]string // subtitle files sent, by ID, and what they are called there
	sentAs map[uint32]int // their IDs by packet number
	listed bool
	list   []track4
	sel    [3]selected4 // by MediaTrackType
	asked  [3]asked4
}

type track4 struct {
	id    uint32
	kind  uint8 // MediaTrackType
	title string
}

type selected4 struct {
	known, none bool
	id          uint32
}

// asked4 is a change asked for: to a track, to the file sent as name, or to none.
type asked4 struct {
	to    selected4
	name  string
	until time.Time
}

func (k *fcast4Conn) Formats() Formats {
	k.wait(k.hello, 2*time.Second)
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.formats
}

func (k *fcast4Conn) listLocked(m flat.Reader) {
	k.listed, k.list, k.sel = true, nil, [3]selected4{}
	for _, t := range m.Tables(0) {
		if kind := t.Uint8(3); kind == trackMetaAudio || kind == trackMetaSubtitle {
			k.list = append(k.list, track4{t.Uint32(0), kind - 1, t.String(2)})
		}
	}
}

// inFileLocked is the TV's number for the ith track of a kind in the file.
func (k *fcast4Conn) inFileLocked(kind uint8, i int) (uint32, bool) {
	file, plays := k.media.Audio, k.formats.PlaysAudio
	if kind == trackSubtitle {
		file, plays = k.media.Subs, k.formats.ShowsSubtitle
	}
	if i < 0 || i >= len(file) {
		return 0, false
	}
	var there []track4
	for _, t := range k.list {
		if t.kind == kind {
			there = append(there, t)
		}
	}
	if kind == trackSubtitle {
		// Files that were sent come after the video's own.
		for range k.added {
			n := len(there) - 1
			if n < 0 || !k.isAddedLocked(there[n].title) {
				break
			}
			there = there[:n]
		}
	}
	if len(there) == len(file) {
		return there[i].id, true
	}
	// It leaves out what it can't play.
	at, count := -1, 0
	for j, t := range file {
		if plays(t.Codec) {
			if j == i {
				at = count
			}
			count++
		}
	}
	if len(there) == count && at >= 0 {
		return there[at].id, true
	}
	title := file[i].Title
	same := 0
	for _, t := range file {
		if t.Title == title {
			same++
		}
	}
	var found []track4
	for _, t := range there {
		if t.title == title {
			found = append(found, t)
		}
	}
	if title != "" && same == 1 && len(found) == 1 {
		return found[0].id, true
	}
	return 0, false
}

func (k *fcast4Conn) isAddedLocked(title string) bool {
	for _, name := range k.added {
		if name == title {
			return true
		}
	}
	return false
}

// waitTracks waits for the list of tracks and reports whether it came.
func (k *fcast4Conn) waitTracks() bool {
	for end := time.Now().Add(tracksIn); ; time.Sleep(50 * time.Millisecond) {
		k.mu.Lock()
		listed, started := k.listed, k.started
		k.mu.Unlock()
		if listed || !started || time.Now().After(end) {
			return listed
		}
	}
}

func (k *fcast4Conn) selectTrack(kind uint8, to selected4) error {
	k.mu.Lock()
	k.asked[kind] = asked4{to: to, until: time.Now().Add(tracksSettle)}
	k.mu.Unlock()
	if to.none {
		return k.command(m4ChangeTrack, flat.Table{nil, kind})
	}
	return k.command(m4ChangeTrack, flat.Table{to.id, kind})
}

// nameLocked is what the subtitle file t is called on the TV, which tells
// files apart by name.
func (k *fcast4Conn) nameLocked(id int) (t *Track, name string) {
	names := map[string]int{}
	for i := range k.media.Tracks {
		n := k.media.Tracks[i].Name
		if names[n]++; names[n] > 1 {
			n += " (" + strconv.Itoa(names[n]) + ")"
		}
		if k.media.Tracks[i].ID == id {
			t, name = &k.media.Tracks[i], n
		}
	}
	return t, name
}

// addedLocked is the TV's number for a file it was sent. Those come last, so
// they win over a namesake.
func (k *fcast4Conn) addedLocked(name string) (id uint32, ok bool) {
	for _, t := range k.list {
		if t.kind == trackSubtitle && t.title == name {
			id, ok = t.id, true
		}
	}
	return id, ok
}

// SetTrack uses the track inside the video if the TV can show that: it keeps
// its looks, and the video doesn't stop to load. Otherwise it sends the
// subtitle file the first time it is chosen, as the TV fetches each one it
// is given.
func (k *fcast4Conn) SetTrack(id int) error {
	if id == 0 {
		return k.selectTrack(trackSubtitle, selected4{known: true, none: true})
	}
	k.mu.Lock()
	t, name := k.nameLocked(id)
	k.mu.Unlock()
	if t == nil {
		return ErrTracks
	}
	if t.InFile > 0 && k.waitTracks() {
		k.mu.Lock()
		there, ok := k.inFileLocked(trackSubtitle, t.InFile-1)
		k.mu.Unlock()
		if ok {
			return k.selectTrack(trackSubtitle, selected4{known: true, id: there})
		}
	}
	k.mu.Lock()
	_, sent := k.added[id]
	there, ok := k.addedLocked(name)
	subs, started := k.subs, k.started
	k.mu.Unlock()
	switch {
	case !subs || t.URL == "":
		return ErrTracks
	case sent && ok:
		return k.selectTrack(trackSubtitle, selected4{known: true, id: there})
	case !started:
		return errStarting
	}
	n, err := k.message(m4AddSubtitle, flat.Table{t.URL, true, name})
	if err != nil {
		return err
	}
	k.mu.Lock()
	k.added[id], k.sentAs[n] = name, id
	k.asked[trackSubtitle] = asked4{name: name, until: time.Now().Add(tracksSettle)}
	k.mu.Unlock()
	return nil
}

func (k *fcast4Conn) SetAudio(n int) error {
	k.waitTracks()
	k.mu.Lock()
	id, ok := k.inFileLocked(trackAudio, n)
	k.mu.Unlock()
	if !ok {
		return ErrTracks
	}
	return k.selectTrack(trackAudio, selected4{known: true, id: id})
}

// settledLocked is the track of a kind that plays, unless a change is still
// on its way.
func (k *fcast4Conn) settledLocked(kind uint8) (selected4, bool) {
	s, a := k.sel[kind], &k.asked[kind]
	if !k.started || !s.known {
		return s, false
	}
	if time.Now().After(a.until) {
		return s, true
	}
	want := a.to
	if a.name != "" {
		id, ok := k.addedLocked(a.name)
		want = selected4{known: ok, id: id}
	}
	if s != want {
		return s, false
	}
	a.until = time.Time{}
	return s, true
}

func (k *fcast4Conn) Selected() (audio, subtitle int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	audio, subtitle = -1, -1
	if s, ok := k.settledLocked(trackAudio); ok && !s.none {
		for i := range k.media.Audio {
			if id, ok := k.inFileLocked(trackAudio, i); ok && id == s.id {
				audio = i
			}
		}
	}
	s, ok := k.settledLocked(trackSubtitle)
	if !ok {
		return audio, -1
	}
	if s.none {
		return audio, 0
	}
	for _, t := range k.media.Tracks {
		if t.InFile > 0 {
			if id, ok := k.inFileLocked(trackSubtitle, t.InFile-1); ok && id == s.id {
				subtitle = t.ID
			}
		}
		if name, ok := k.added[t.ID]; ok {
			if id, ok := k.addedLocked(name); ok && id == s.id {
				subtitle = t.ID
			}
		}
	}
	return audio, subtitle
}
