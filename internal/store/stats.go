package store

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

func (s *Store) extBuckets() ([]Bucket, error) {
	rows, err := s.db.Query(`SELECT path,size FROM files WHERE extra=''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]*Bucket{}
	for rows.Next() {
		var p string
		var size int64
		if err := rows.Scan(&p, &size); err != nil {
			return nil, err
		}
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")
		b := m[ext]
		if b == nil {
			b = &Bucket{Key: ext}
			m[ext] = b
		}
		b.Count++
		b.Value += float64(size)
	}
	out := make([]Bucket, 0, len(m))
	for _, b := range m {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out, rows.Err()
}

type Bucket struct {
	Key   string  `json:"key"`
	Count int     `json:"count"`
	Value float64 `json:"value"` // bytes, hours, etc. depending on context
}

func (s *Store) buckets(q string, args ...any) ([]Bucket, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bucket
	for rows.Next() {
		var b Bucket
		if err := rows.Scan(&b.Key, &b.Count, &b.Value); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type LibraryStats struct {
	Movies        int      `json:"movies"`
	Shows         int      `json:"shows"`
	Seasons       int      `json:"seasons"`
	Episodes      int      `json:"episodes"`
	Files         int      `json:"files"`
	TotalBytes    int64    `json:"totalBytes"`
	TotalDuration float64  `json:"totalDuration"`
	Unprobed      int      `json:"unprobed"`
	ProbeErrors   int      `json:"probeErrors"`
	MetaMatched   int      `json:"metaMatched"`
	MetaMissing   int      `json:"metaMissing"`
	MetaPending   int      `json:"metaPending"`
	VideoCodecs   []Bucket `json:"videoCodecs"`
	AudioCodecs   []Bucket `json:"audioCodecs"`
	Containers    []Bucket `json:"containers"`
	Resolutions   []Bucket `json:"resolutions"`
	HDR           []Bucket `json:"hdr"`
	Libraries     []Bucket `json:"libraries"`
}

func (s *Store) LibraryStats() (*LibraryStats, error) {
	st := &LibraryStats{}
	err := s.db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM items WHERE kind='movie'),
		(SELECT COUNT(*) FROM items WHERE kind='show'),
		(SELECT COUNT(*) FROM items WHERE kind='season'),
		(SELECT COUNT(*) FROM items WHERE kind='episode'),
		(SELECT COUNT(*) FROM files WHERE extra=''),
		(SELECT COALESCE(SUM(size),0) FROM files WHERE extra=''),
		(SELECT COALESCE(SUM(duration),0) FROM files WHERE extra=''),
		(SELECT COUNT(*) FROM files WHERE extra='' AND probed_at=0),
		(SELECT COUNT(*) FROM files WHERE extra='' AND probe_error!=''),
		(SELECT COUNT(*) FROM items WHERE kind IN ('movie','show') AND meta_status IN (1,3)),
		(SELECT COUNT(*) FROM items WHERE kind IN ('movie','show') AND meta_status=2),
		(SELECT COUNT(*) FROM items WHERE meta_status=0)`).Scan(
		&st.Movies, &st.Shows, &st.Seasons, &st.Episodes, &st.Files, &st.TotalBytes, &st.TotalDuration,
		&st.Unprobed, &st.ProbeErrors, &st.MetaMatched, &st.MetaMissing, &st.MetaPending)
	if err != nil {
		return nil, err
	}
	if st.VideoCodecs, err = s.buckets(`SELECT ` + videoOf + ` v, COUNT(*), SUM(size) FROM files f WHERE f.extra='' GROUP BY v ORDER BY 2 DESC`); err != nil {
		return nil, err
	}
	// Any audio track counts (a file with English AAC and a DTS track is in
	// both), so these add up to more than the number of files.
	if st.AudioCodecs, err = s.buckets(`SELECT a.codec, COUNT(*), SUM(f.size) FROM file_audio a JOIN files f ON f.id=a.file_id
		WHERE f.extra='' GROUP BY a.codec ORDER BY 2 DESC`); err != nil {
		return nil, err
	}
	if st.Containers, err = s.extBuckets(); err != nil {
		return nil, err
	}
	if st.Resolutions, err = s.buckets(`SELECT ` + resolutionOf + ` r, COUNT(*), SUM(size) FROM files f WHERE f.extra='' GROUP BY r ORDER BY 2 DESC`); err != nil {
		return nil, err
	}
	if st.HDR, err = s.buckets(`SELECT CASE hdr WHEN '' THEN 'SDR' ELSE hdr END, COUNT(*), SUM(size) FROM files WHERE extra='' GROUP BY 1 ORDER BY 2 DESC`); err != nil {
		return nil, err
	}
	if st.Libraries, err = s.buckets(`SELECT l.name, COUNT(f.id), COALESCE(SUM(f.size),0) FROM libraries l LEFT JOIN files f ON f.library_id=l.id AND f.extra='' GROUP BY l.id ORDER BY l.id`); err != nil {
		return nil, err
	}
	return st, nil
}

// videoOf is a file's video codec with the bit depth of its first video
// stream, e.g. "hevc 10-bit", or just the codec when the depth is unknown.
const videoOf = `(CASE f.vcodec WHEN '' THEN 'unknown' ELSE f.vcodec || CASE WHEN f.vdepth > 0 THEN ' ' || f.vdepth || '-bit' ELSE '' END END)`

const resolutionOf = `CASE WHEN f.width>=3200 OR f.height>=2000 THEN '4K' WHEN f.width>=1800 OR f.height>=1000 THEN '1080p' WHEN f.width>=1200 OR f.height>=700 THEN '720p' WHEN f.width>0 THEN 'SD' ELSE 'unknown' END`

// LibraryTitle is a movie, or a show with its matching episodes, in a
// Library-stats category.
type LibraryTitle struct {
	ItemID int64  `json:"itemId"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Year   int    `json:"year"`
	Files  int    `json:"files"`
	Bytes  int64  `json:"bytes"`
}

// libraryDims are the Library-stats categories: each maps a bucket key to
// the files in it, using the same definitions as LibraryStats.
var libraryDims = map[string]string{
	"library":    `(SELECT name FROM libraries WHERE id=f.library_id) = ?`,
	"video":      videoOf + ` = ?`,
	"audio":      `f.id IN (SELECT file_id FROM file_audio WHERE codec = ?)`,
	"hdr":        `(CASE f.hdr WHEN '' THEN 'SDR' ELSE f.hdr END) = ?`,
	"resolution": resolutionOf + ` = ?`,
	"container":  `lower(f.path) LIKE '%.' || ? ESCAPE '\'`,
}

// LibraryTitles lists the titles with files in one Library-stats category,
// largest first; episodes are grouped under their show.
func (s *Store) LibraryTitles(dim, key string) ([]LibraryTitle, error) {
	cond, ok := libraryDims[dim]
	if !ok {
		return nil, fmt.Errorf("unknown category %q", dim)
	}
	arg := key
	if dim == "container" {
		arg = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(key))
	}
	return s.titlesWhere(cond, arg)
}

// TitlesForFiles lists the titles the given files belong to, like
// LibraryTitles.
func (s *Store) TitlesForFiles(ids []int64) ([]LibraryTitle, error) {
	if len(ids) == 0 {
		return []LibraryTitle{}, nil
	}
	return s.titlesWhere(`f.id IN (SELECT value FROM json_each(?))`, jsonString(ids))
}

// titlesWhere groups the files matching cond by title (episodes under their
// show), largest first.
func (s *Store) titlesWhere(cond string, args ...any) ([]LibraryTitle, error) {
	rows, err := s.db.Query(`SELECT g.id, g.kind, g.title, g.year, x.n, x.b FROM (
		SELECT CASE WHEN i.kind='episode' AND i.show_id>0 THEN i.show_id ELSE i.id END gid, COUNT(*) n, SUM(f.size) b
		FROM files f JOIN items i ON i.id=f.item_id WHERE f.extra='' AND (`+cond+`) GROUP BY gid) x
		JOIN items g ON g.id=x.gid ORDER BY x.b DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LibraryTitle{}
	for rows.Next() {
		var t LibraryTitle
		if err := rows.Scan(&t.ItemID, &t.Kind, &t.Title, &t.Year, &t.Files, &t.Bytes); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

type DayStat struct {
	Day   string  `json:"day"`
	Plays int     `json:"plays"`
	Hours float64 `json:"hours"`
	Bytes int64   `json:"bytes"`
}

type PlaybackStats struct {
	Plays          int       `json:"plays"`
	Hours          float64   `json:"hours"`
	Bytes          int64     `json:"bytes"`
	UniqueItems    int       `json:"uniqueItems"`
	RemotePlays    int       `json:"remotePlays"`
	BufferEvents   int       `json:"bufferEvents"`
	BufferSeconds  float64   `json:"bufferSeconds"`
	Methods        []Bucket  `json:"methods"`
	Users          []Bucket  `json:"users"`
	Clients        []Bucket  `json:"clients"`
	TopItems       []TopItem `json:"topItems"`
	Reasons        []Bucket  `json:"reasons"`
	BufferByMethod []Bucket  `json:"bufferByMethod"`
	Days           []DayStat `json:"days"`
	Hours24        []Bucket  `json:"hoursOfDay"`
}

// TopItem is a title in "Most watched". ID is the show or movie to link to,
// 0 when the title is no longer in the library.
type TopItem struct {
	Key   string  `json:"key"`
	Count int     `json:"count"`
	Value float64 `json:"value"` // hours
	ID    int64   `json:"id,omitempty"`
}

// topTitles groups the plays since a time by title, most played first:
// episodes count toward their show. A play whose item is gone (a rescan gave
// the file a new id, or it was deleted) joins the show or movie with the
// title it was played under, so a re-added title isn't listed twice. It
// returns every title; the caller trims the list.
func (s *Store) topTitles(since int64) ([]TopItem, error) {
	rows, err := s.db.Query(`SELECT COALESCE(sh.id, i.id, 0), COALESCE(sh.title, i.title, h.title), COUNT(*), SUM(h.watched)/3600.0
		FROM history h LEFT JOIN items i ON i.id = h.item_id LEFT JOIN items sh ON sh.id = i.show_id AND i.show_id > 0
		WHERE h.started_at >= ? GROUP BY 1, CASE WHEN i.id IS NULL THEN h.title END`, since)
	if err != nil {
		return nil, err
	}
	var live, gone []TopItem
	for rows.Next() {
		var t TopItem
		if err := rows.Scan(&t.ID, &t.Key, &t.Count, &t.Value); err != nil {
			rows.Close()
			return nil, err
		}
		if t.ID > 0 {
			live = append(live, t)
		} else {
			gone = append(gone, t)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(gone) > 0 {
		// Titles of shows and movies in the library, for the gone plays.
		byTitle := map[string]int{}
		for i, t := range live {
			if _, ok := byTitle[t.Key]; !ok {
				byTitle[t.Key] = i
			}
		}
		names := make([]any, len(gone))
		for i, t := range gone {
			names[i] = t.Key
		}
		ids := map[string]int64{}
		for chunk := range slices.Chunk(names, 500) {
			r, err := s.db.Query(`SELECT title, MIN(id) FROM items WHERE kind IN ('show','movie') AND title IN (?`+strings.Repeat(",?", len(chunk)-1)+`) GROUP BY title`, chunk...)
			if err != nil {
				return nil, err
			}
			for r.Next() {
				var title string
				var id int64
				if err := r.Scan(&title, &id); err != nil {
					r.Close()
					return nil, err
				}
				ids[title] = id
			}
			r.Close()
			if err := r.Err(); err != nil {
				return nil, err
			}
		}
		for _, t := range gone {
			if i, ok := byTitle[t.Key]; ok {
				live[i].Count += t.Count
				live[i].Value += t.Value
				continue
			}
			t.ID = ids[t.Key]
			byTitle[t.Key] = len(live)
			live = append(live, t)
		}
	}
	sort.SliceStable(live, func(a, b int) bool {
		if live[a].Count != live[b].Count {
			return live[a].Count > live[b].Count
		}
		return live[a].Value > live[b].Value
	})
	return live, nil
}

// PlaybackStats summarises the last days of history. tzMinutes is the
// viewer's offset east of UTC, so days and hours of day are their local ones
// (the server often runs in UTC, e.g. in a container).
func (s *Store) PlaybackStats(days, tzMinutes int) (*PlaybackStats, error) {
	since := time.Now().AddDate(0, 0, -days).Unix()
	tz := fmt.Sprintf("%+d minutes", tzMinutes)
	st := &PlaybackStats{}
	err := s.db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(watched),0)/3600.0,COALESCE(SUM(bytes),0),COALESCE(SUM(remote),0),
		COALESCE(SUM(buffer_events),0),COALESCE(SUM(buffer_seconds),0) FROM history WHERE started_at>=?`, since).
		Scan(&st.Plays, &st.Hours, &st.Bytes, &st.RemotePlays, &st.BufferEvents, &st.BufferSeconds)
	if err != nil {
		return nil, err
	}
	if st.Methods, err = s.buckets(`SELECT method, COUNT(*), SUM(watched)/3600.0 FROM history WHERE started_at>=? GROUP BY method ORDER BY 2 DESC`, since); err != nil {
		return nil, err
	}
	if st.Users, err = s.buckets(`SELECT user_name, COUNT(*), SUM(watched)/3600.0 FROM history WHERE started_at>=? GROUP BY user_id ORDER BY 3 DESC LIMIT 20`, since); err != nil {
		return nil, err
	}
	if st.Clients, err = s.buckets(`SELECT client, COUNT(*), SUM(watched)/3600.0 FROM history WHERE started_at>=? GROUP BY client ORDER BY 2 DESC LIMIT 20`, since); err != nil {
		return nil, err
	}
	if st.TopItems, err = s.topTitles(since); err != nil {
		return nil, err
	}
	st.UniqueItems = len(st.TopItems)
	st.TopItems = st.TopItems[:min(len(st.TopItems), 15)]
	if st.Reasons, err = s.reasonBuckets(since); err != nil {
		return nil, err
	}
	if st.BufferByMethod, err = s.buckets(`SELECT method, SUM(buffer_events), CASE WHEN SUM(watched)>0 THEN SUM(buffer_seconds)*100.0/SUM(watched) ELSE 0 END FROM history WHERE started_at>=? GROUP BY method`, since); err != nil {
		return nil, err
	}
	if st.Hours24, err = s.buckets(`SELECT strftime('%H', started_at, 'unixepoch', ?), COUNT(*), SUM(watched)/3600.0 FROM history WHERE started_at>=? GROUP BY 1 ORDER BY 1`, tz, since); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT date(started_at,'unixepoch',?) d, COUNT(*), SUM(watched)/3600.0, SUM(bytes) FROM history WHERE started_at>=? GROUP BY d ORDER BY d`, tz, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d DayStat
		if err := rows.Scan(&d.Day, &d.Plays, &d.Hours, &d.Bytes); err != nil {
			return nil, err
		}
		st.Days = append(st.Days, d)
	}
	return st, rows.Err()
}

// bitrateReason matches decide.go's "bitrate 12000 kbps over 8000 kbps limit".
var bitrateReason = regexp.MustCompile(`^bitrate \d+ kbps over \d+ kbps limit$`)

// reasonBuckets counts each conversion reason on its own: history keeps a
// play's reasons joined with "; ", and a play counts once toward each of its
// reasons. Numbers are dropped so bitrate reasons group together.
func (s *Store) reasonBuckets(since int64) ([]Bucket, error) {
	rows, err := s.buckets(`SELECT reasons, COUNT(*), SUM(watched)/3600.0 FROM history WHERE started_at>=? AND reasons!='' GROUP BY reasons`, since)
	if err != nil {
		return nil, err
	}
	m := map[string]*Bucket{}
	for _, r := range rows {
		seen := map[string]bool{}
		for _, k := range strings.Split(r.Key, "; ") {
			k = strings.TrimSpace(k)
			if bitrateReason.MatchString(k) {
				k = "bitrate over the limit"
			}
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			b := m[k]
			if b == nil {
				b = &Bucket{Key: k}
				m[k] = b
			}
			b.Count += r.Count
			b.Value += r.Value
		}
	}
	out := make([]Bucket, 0, len(m))
	for _, b := range m {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	if len(out) > 15 {
		out = out[:15]
	}
	return out, nil
}

// UnmatchedTitle is a movie or show with no metadata match: not found by any
// provider, or shown only with local artwork.
type UnmatchedTitle struct {
	ItemID     int64  `json:"itemId"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Year       int    `json:"year"`
	Path       string `json:"path"` // the folder the title was parsed from, or the file for titles named by their file
	Library    string `json:"library"`
	MetaStatus int    `json:"metaStatus"`
}

// UnmatchedTitles lists the movies and shows without a metadata match,
// alphabetically: the ones Settings → Metadata's "Retry unmatched" retries.
func (s *Store) UnmatchedTitles() ([]UnmatchedTitle, error) {
	// file is the title's first file (a show's first episode file). Titles
	// named by their file have a grouping key, not a folder, in items.path.
	rows, err := s.db.Query(`SELECT i.id,i.kind,i.title,i.year,i.path,COALESCE(l.name,''),i.meta_status,
			COALESCE((SELECT MIN(f.path) FROM files f WHERE f.item_id=i.id),
				(SELECT MIN(f.path) FROM files f JOIN items e ON e.id=f.item_id WHERE e.show_id=i.id),'')
		FROM items i LEFT JOIN libraries l ON l.id=i.library_id
		WHERE i.kind IN ('movie','show') AND i.meta_status IN (?,?) ORDER BY i.sort_title LIMIT 1000`, MetaNotFound, MetaLocal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UnmatchedTitle{}
	for rows.Next() {
		var t UnmatchedTitle
		var file string
		if err := rows.Scan(&t.ItemID, &t.Kind, &t.Title, &t.Year, &t.Path, &t.Library, &t.MetaStatus, &file); err != nil {
			return nil, err
		}
		if file != "" && !strings.HasPrefix(file, t.Path+string(filepath.Separator)) {
			t.Path = file
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// UnreadableFile is a file ffprobe could not read, with its error.
type UnreadableFile struct {
	FileID   int64  `json:"fileId"`
	ItemID   int64  `json:"itemId"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Show     string `json:"show,omitempty"`
	Season   int    `json:"season,omitempty"`
	Episode  int    `json:"episode,omitempty"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Error    string `json:"error"`
	ProbedAt int64  `json:"probedAt"`
	Attempts int    `json:"attempts"`
}

// UnreadableFiles lists the files whose last probe failed, most recent first.
func (s *Store) UnreadableFiles() ([]UnreadableFile, error) {
	rows, err := s.db.Query(`SELECT f.id,i.id,i.kind,i.title,COALESCE(sh.title,''),i.season,i.episode,f.path,f.size,f.probe_error,f.probed_at,f.probe_attempts
		FROM files f JOIN items i ON i.id=f.item_id LEFT JOIN items sh ON sh.id=i.show_id AND i.show_id>0
		WHERE f.probe_error<>'' ORDER BY f.probed_at DESC LIMIT 1000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UnreadableFile{}
	for rows.Next() {
		var u UnreadableFile
		if err := rows.Scan(&u.FileID, &u.ItemID, &u.Kind, &u.Title, &u.Show, &u.Season, &u.Episode, &u.Path, &u.Size, &u.Error, &u.ProbedAt, &u.Attempts); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
