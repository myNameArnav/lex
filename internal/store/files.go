package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Stream describes one elementary stream of a media file.
type Stream struct {
	Index         int     `json:"index"`
	Type          string  `json:"type"` // video | audio | subtitle
	Codec         string  `json:"codec"`
	Profile       string  `json:"profile,omitempty"`
	Level         int     `json:"level,omitempty"`
	PixFmt        string  `json:"pixFmt,omitempty"`
	BitDepth      int     `json:"bitDepth,omitempty"`
	Width         int     `json:"width,omitempty"`
	Height        int     `json:"height,omitempty"`
	FrameRate     float64 `json:"frameRate,omitempty"`
	HDR           string  `json:"hdr,omitempty"`
	DVProfile     int     `json:"dvProfile,omitempty"`
	DVCompat      int     `json:"dvCompat,omitempty"`
	Channels      int     `json:"channels,omitempty"`
	ChannelLayout string  `json:"channelLayout,omitempty"`
	SampleRate    int     `json:"sampleRate,omitempty"`
	Bitrate       int64   `json:"bitrate,omitempty"`
	Language      string  `json:"language,omitempty"`
	Title         string  `json:"title,omitempty"`
	Default       bool    `json:"default,omitempty"`
	Forced        bool    `json:"forced,omitempty"`
	TextSub       bool    `json:"textSub,omitempty"`
	External      bool    `json:"external,omitempty"`
	Downloaded    bool    `json:"downloaded,omitempty"`
	DownloadedBy  int64   `json:"downloadedBy,omitempty"` // user who downloaded it; they or an admin may remove it
	ExternalPath  string  `json:"-"`
	CodecString   string  `json:"codecString,omitempty"` // RFC 6381 codec id for MSE
}

// MediaInfo is the probe summary stored per file.
type MediaInfo struct {
	Format    string    `json:"format"`
	Duration  float64   `json:"duration"`
	StartTime float64   `json:"startTime"`
	Bitrate   int64     `json:"bitrate"`
	Streams   []Stream  `json:"streams"`
	Chapters  []Chapter `json:"chapters,omitempty"`
}

type Chapter struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Title string  `json:"title,omitempty"`
}

func (m *MediaInfo) Video() *Stream {
	for i := range m.Streams {
		if m.Streams[i].Type == "video" {
			return &m.Streams[i]
		}
	}
	return nil
}

func (m *MediaInfo) StreamByIndex(idx int) *Stream {
	for i := range m.Streams {
		if m.Streams[i].Index == idx {
			return &m.Streams[i]
		}
	}
	return nil
}

func (m *MediaInfo) Audio() []Stream {
	var out []Stream
	for _, s := range m.Streams {
		if s.Type == "audio" {
			out = append(out, s)
		}
	}
	return out
}

type File struct {
	ID         int64      `json:"id"`
	ItemID     int64      `json:"itemId"`
	LibraryID  int64      `json:"libraryId"`
	Path       string     `json:"path"`
	Size       int64      `json:"size"`
	Mtime      int64      `json:"mtime"`
	Container  string     `json:"container"`
	Duration   float64    `json:"duration"`
	Bitrate    int64      `json:"bitrate"`
	Width      int        `json:"width"`
	Height     int        `json:"height"`
	VCodec     string     `json:"vcodec"`
	ACodec     string     `json:"acodec"`
	HDR        string     `json:"hdr,omitempty"`
	Info       *MediaInfo `json:"info,omitempty"`
	ProbedAt   int64      `json:"probedAt"`
	ProbeError string     `json:"probeError,omitempty"`
	AddedAt    int64      `json:"addedAt"`
	// Extra is a local extra's type (trailer, featurette, ...; see
	// library.ExtraTypes), "" for the title's own video. Extras belong to
	// the movie or show they came with but aren't one of its versions:
	// ItemFiles, stats and seek previews leave them out, and playing one
	// saves no progress or history.
	Extra string `json:"extra,omitempty"`
}

// Source says where background work (subtitle extraction, seek previews,
// intro fingerprints) reads a file from, and whether it may now.
type Source struct {
	// Resolve maps a file to the path to read (e.g. an SSD cache copy);
	// nil reads the file itself.
	Resolve func(*File) string
	// Busy reports playback in progress. Background work then only reads
	// files Resolve finds elsewhere, leaving the hard drive to playback.
	Busy func() bool
}

// Path is the path to read f from.
func (s Source) Path(f *File) string {
	if s.Resolve != nil {
		return s.Resolve(f)
	}
	return f.Path
}

// CanRun reports whether background work may read f now.
func (s Source) CanRun(f *File) bool {
	return s.Busy == nil || !s.Busy() || s.Path(f) != f.Path
}

// Unreadable reports that ffprobe couldn't read the file and it has no media
// info from an earlier probe: it can't play until a probe succeeds.
func (f *File) Unreadable() bool { return f.ProbeError != "" && f.Info == nil }

const fileCols = `id,item_id,library_id,path,size,mtime,container,duration,bitrate,width,height,vcodec,acodec,hdr,info,probed_at,probe_error,added_at,extra`

// fileColsNoInfo is fileCols without the probe JSON (Info stays nil), for
// lists that don't need the streams: decoding it for every file is most of
// the cost of reading a big library.
const fileColsNoInfo = `id,item_id,library_id,path,size,mtime,container,duration,bitrate,width,height,vcodec,acodec,hdr,'',probed_at,probe_error,added_at,extra`

func scanFile(r scanner) (*File, error) {
	f := &File{}
	var info string
	if err := r.Scan(&f.ID, &f.ItemID, &f.LibraryID, &f.Path, &f.Size, &f.Mtime, &f.Container, &f.Duration, &f.Bitrate, &f.Width, &f.Height,
		&f.VCodec, &f.ACodec, &f.HDR, &info, &f.ProbedAt, &f.ProbeError, &f.AddedAt, &f.Extra); err != nil {
		return nil, err
	}
	if info != "" {
		f.Info = &MediaInfo{}
		jsonInto(info, f.Info)
	}
	return f, nil
}

func (s *Store) queryFiles(q string, args ...any) ([]*File, error) {
	return queryAll(s.db, scanFile, q, args...)
}

func (s *Store) File(id int64) (*File, error) {
	f, err := scanFile(s.db.QueryRow(`SELECT `+fileCols+` FROM files WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return f, err
}

// ItemFiles returns an item's versions, best first (not its extras).
func (s *Store) ItemFiles(itemID int64) ([]*File, error) {
	return s.queryFiles(`SELECT `+fileCols+` FROM files WHERE item_id=? AND extra='' ORDER BY height DESC, size DESC`, itemID)
}

// FirstEpisodeFile returns a file of a show's first episode (specials
// last), for artwork grabbed from the video. nil when it has none.
func (s *Store) FirstEpisodeFile(showID int64) (*File, error) {
	fs, err := s.queryFiles(`SELECT `+fileCols+` FROM files WHERE extra='' AND item_id=(
		SELECT e.id FROM items e WHERE e.show_id=? AND e.kind='episode'
			AND EXISTS (SELECT 1 FROM files f WHERE f.item_id=e.id AND f.extra='')
		ORDER BY e.season=0, e.season, e.episode, e.id LIMIT 1)
		ORDER BY height DESC, size DESC LIMIT 1`, showID)
	if err != nil || len(fs) == 0 {
		return nil, err
	}
	return fs[0], nil
}

// ItemExtras returns the local extras (trailers, featurettes, ...) of a
// movie or show, by type and then name.
func (s *Store) ItemExtras(itemID int64) ([]*File, error) {
	return s.queryFiles(`SELECT `+fileCols+` FROM files WHERE item_id=? AND extra<>'' ORDER BY extra, path`, itemID)
}

// SetExtra attaches an existing extra file to a (possibly different) owner
// item and type.
func (s *Store) SetExtra(fileID, itemID int64, kind string) error {
	_, err := s.db.Exec(`UPDATE files SET item_id=?, extra=? WHERE id=?`, itemID, kind, fileID)
	return err
}

// LibraryFiles returns a library's files, without their Info.
func (s *Store) LibraryFiles(libID int64) ([]*File, error) {
	return s.queryFiles(`SELECT `+fileColsNoInfo+` FROM files WHERE library_id=?`, libID)
}

// FolderFiles uses the path index to avoid loading unrelated titles.
func (s *Store) FolderFiles(libID int64, folder string) ([]*File, error) {
	return s.queryFiles(`SELECT `+fileColsNoInfo+` FROM files WHERE library_id=? AND path>? AND path<?`, libID, folder+"/", folder+"0")
}

// OtherLibraryFiles maps the paths of files inside roots that belong to a
// library other than libID to that library's name. A file can only be in
// one library, so these are the files a nested (or enclosing) library
// never gets.
func (s *Store) OtherLibraryFiles(libID int64, roots []string) (map[string]string, error) {
	out := map[string]string{}
	for _, root := range roots {
		// Paths under root sort between "root/" and "root0" ('0' follows
		// '/'), so the files.path index finds them.
		dir := strings.TrimSuffix(root, "/")
		err := queryEach(s.db, `SELECT f.path, l.name FROM files f JOIN libraries l ON l.id=f.library_id
			WHERE f.library_id<>? AND f.path>? AND f.path<?`, []any{libID, dir + "/", dir + "0"}, func(r *sql.Rows) error {
			var p, name string
			if err := r.Scan(&p, &name); err != nil {
				return err
			}
			out[p] = name
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AllFiles returns every title's files (not extras).
func (s *Store) AllFiles() ([]*File, error) {
	return s.queryFiles(`SELECT ` + fileCols + ` FROM files WHERE extra=''`)
}

// VideoPage returns the probed title files (not extras) at least
// minDuration seconds long that have a video stream, without their Info
// (File loads it).
func (s *Store) VideoPage(minDuration float64, after int64, limit int) ([]*File, error) {
	// vcodec is the first video stream's codec, so the JSON is only read
	// for files without one (audio only, or a codec ffprobe can't name).
	return s.queryFiles(`SELECT `+fileColsNoInfo+` FROM files WHERE id>? AND extra='' AND probed_at>0 AND info<>'' AND duration>=?
		AND (vcodec<>'' OR EXISTS(SELECT 1 FROM json_each(CASE WHEN json_valid(info) THEN info ELSE '{}' END, '$.streams') s
			WHERE json_extract(s.value, '$.type')='video')) ORDER BY id LIMIT ?`, after, minDuration, limit)
}

// Failed probes are retried with a growing delay (1h, 2h, 4h, ... up to a
// week): a network share timing out once shouldn't leave a file without
// duration and codecs forever, but a corrupt file mustn't be probed in a loop.
const (
	probeRetryBase = 3600
	probeRetryMax  = 7 * 24 * 3600
)

const needsProbe = `probed_at=0 OR (probe_error<>'' AND probed_at <= ? - MIN(?, ? << MIN(MAX(probe_attempts-1, 0), 20)))`

func (s *Store) ProbeCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM files WHERE `+needsProbe, now(), probeRetryMax, probeRetryBase).Scan(&n)
	return n, err
}

// ProbePage walks newest IDs first. Successful probes disappear from the
// queue, so OFFSET would skip rows. Close each page before workers write.
func (s *Store) ProbePage(before int64, limit int) ([]*File, error) {
	q := `SELECT ` + fileColsNoInfo + ` FROM files WHERE (` + needsProbe + `)`
	args := []any{now(), probeRetryMax, probeRetryBase}
	if before > 0 {
		q += " AND id<?"
		args = append(args, before)
	}
	return s.queryFiles(q+" ORDER BY id DESC LIMIT ?", append(args, limit)...)
}

func (s *Store) InsertFile(f *File) (int64, error) {
	if f.AddedAt == 0 {
		f.AddedAt = now()
	}
	res, err := s.db.Exec(`INSERT INTO files(item_id,library_id,path,size,mtime,added_at,extra) VALUES(?,?,?,?,?,?,?)`,
		f.ItemID, f.LibraryID, f.Path, f.Size, f.Mtime, f.AddedAt, f.Extra)
	if err != nil {
		return 0, err
	}
	f.ID, _ = res.LastInsertId()
	return f.ID, nil
}

// MarkFileChanged records a new size/mtime and queues a re-probe.
func (s *Store) MarkFileChanged(id, size, mtime int64) error {
	return s.Tx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE files SET size=?,mtime=?,probed_at=0,probe_attempts=0 WHERE id=?`, size, mtime, id); err != nil {
			return err
		}
		// Artwork URLs carry the item's updated_at: bumping it makes clients
		// fetch the thumbnail again, which is regenerated from the new file.
		_, err := tx.Exec(`UPDATE items SET updated_at=? WHERE id=(SELECT item_id FROM files WHERE id=?)`, time.Now().Unix(), id)
		return err
	})
}

// FileMtimes maps every file id to its mtime (what derived files such as
// subtitle conversions and seek previews are keyed on).
func (s *Store) FileMtimes() (map[int64]int64, error) {
	out := map[int64]int64{}
	err := queryEach(s.db, `SELECT id,mtime FROM files`, nil, func(r *sql.Rows) error {
		var id, mtime int64
		if err := r.Scan(&id, &mtime); err != nil {
			return err
		}
		out[id] = mtime
		return nil
	})
	return out, err
}

// ItemIDs returns the ids of all items.
func (s *Store) ItemIDs() (map[int64]bool, error) {
	out := map[int64]bool{}
	err := queryEach(s.db, `SELECT id FROM items`, nil, func(r *sql.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		out[id] = true
		return nil
	})
	return out, err
}

// MoveFile re-points a file at another item (its name or folder now parses
// differently) and carries the old item's watch state, intro segments,
// history and manual match over, so they survive the old item being pruned.
func (s *Store) MoveFile(id, oldItem, newItem int64) error {
	return s.Tx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE files SET item_id=? WHERE id=?`, newItem, id); err != nil {
			return err
		}
		if oldItem == newItem {
			return nil
		}
		return carryOver(tx, id, oldItem, newItem)
	})
}

func (s *Store) SaveProbe(id int64, info *MediaInfo, probeErr string) error {
	if info == nil {
		_, err := s.db.Exec(`UPDATE files SET probed_at=?,probe_error=?,probe_attempts=probe_attempts+1 WHERE id=?`, now(), probeErr, id)
		return err
	}
	var w, h int
	var vc, ac, hdr string
	if v := info.Video(); v != nil {
		w, h, vc, hdr = v.Width, v.Height, v.Codec, v.HDR
	}
	for _, a := range info.Audio() {
		if a.Default || ac == "" {
			ac = a.Codec
			if a.Default {
				break
			}
		}
	}
	_, err := s.db.Exec(`UPDATE files SET container=?,duration=?,bitrate=?,width=?,height=?,vcodec=?,acodec=?,hdr=?,info=?,probed_at=?,probe_error='',probe_attempts=0 WHERE id=?`,
		info.Format, info.Duration, info.Bitrate, w, h, vc, ac, hdr, jsonString(info), now(), id)
	return err
}

// RelocateFile records that a file was moved/renamed, keeping its probe
// data, and carries watch state, intro segments, history and a manual match
// over to the new item when the file changed item.
func (s *Store) RelocateFile(id int64, newPath string, oldItem, newItem int64) error {
	return s.Tx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE files SET path=?, item_id=? WHERE id=?`, newPath, newItem, id); err != nil {
			return err
		}
		if oldItem == newItem {
			return nil
		}
		return carryOver(tx, id, oldItem, newItem)
	})
}

// carryOver copies what users and the matcher attached to oldItem onto
// newItem after file fileID moved between them. Watch state is merged (the
// most recent position wins, played/favorite stick); history of the moved
// file follows it, and all history does once oldItem has no files left.
// A movie's manual match (or a match the new item lacks) is copied too.
func carryOver(tx *sql.Tx, fileID, oldItem, newItem int64) error {
	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO user_data(user_id,item_id,position,played,play_count,last_played,favorite,favorited_at)
			SELECT user_id,?,position,played,play_count,last_played,favorite,favorited_at FROM user_data WHERE item_id=?
			ON CONFLICT(user_id,item_id) DO UPDATE SET
				position=CASE WHEN excluded.last_played>user_data.last_played THEN excluded.position ELSE user_data.position END,
				last_played=MAX(user_data.last_played,excluded.last_played),
				played=MAX(user_data.played,excluded.played),
				play_count=MAX(user_data.play_count,excluded.play_count),
				favorite=MAX(user_data.favorite,excluded.favorite),
				favorited_at=MAX(user_data.favorited_at,excluded.favorited_at)`, []any{newItem, oldItem}},
		{`INSERT OR IGNORE INTO segments(item_id,kind,start,end,source) SELECT ?,kind,start,end,source FROM segments WHERE item_id=?`, []any{newItem, oldItem}},
		// Playlists keep the title in its place (unless it's there already).
		{`UPDATE OR IGNORE playlist_items SET item_id=? WHERE item_id=?`, []any{newItem, oldItem}},
		{`UPDATE history SET item_id=? WHERE item_id=? AND (file_id=? OR NOT EXISTS (SELECT 1 FROM files WHERE item_id=?))`, []any{newItem, oldItem, fileID, oldItem}},
		{`UPDATE items SET title=o.title,sort_title=o.sort_title,original_title=o.original_title,year=o.year,overview=o.overview,tagline=o.tagline,
				rating=o.rating,content_rating=o.content_rating,genres=o.genres,cast_json=o.cast_json,studios=o.studios,runtime=o.runtime,
				premiere=o.premiere,poster=o.poster,backdrop=o.backdrop,thumb=o.thumb,provider_ids=o.provider_ids,
				meta_status=o.meta_status,meta_locked=o.meta_locked,locked_fields=o.locked_fields,updated_at=?
			FROM (SELECT * FROM items WHERE id=?) AS o
			WHERE items.id=? AND items.kind='movie' AND o.kind='movie' AND items.meta_locked=0 AND items.locked_fields IN ('','{}')
				AND (o.meta_locked=1 OR o.locked_fields NOT IN ('','{}') OR (o.meta_status=? AND items.meta_status<>?))`,
			[]any{now(), oldItem, newItem, MetaMatched, MetaMatched}},
		// Keep the movie where it was in "recently added".
		{`UPDATE items SET added_at=MIN(added_at,(SELECT added_at FROM items WHERE id=?)) WHERE id=? AND kind='movie'`, []any{oldItem, newItem}},
	}
	for _, st := range stmts {
		if _, err := tx.Exec(st.q, st.args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeleteFile(id int64) error {
	_, err := s.db.Exec(`DELETE FROM files WHERE id=?`, id)
	return err
}

// ---- history ----

type HistoryEntry struct {
	Startup       *Startup `json:"startup,omitempty"`
	ID            int64    `json:"id"`
	UserID        int64    `json:"userId"`
	UserName      string   `json:"userName"`
	ItemID        int64    `json:"itemId"`
	Title         string   `json:"title"`
	Subtitle      string   `json:"subtitle,omitempty"` // "S1 E3 · Episode title" for episodes (History only)
	FileID        int64    `json:"fileId"`
	StartedAt     int64    `json:"startedAt"`
	EndedAt       int64    `json:"endedAt"`
	Watched       float64  `json:"watched"`
	Method        string   `json:"method"`
	Reasons       string   `json:"reasons"`
	Client        string   `json:"client"`
	IP            string   `json:"ip"`
	Remote        bool     `json:"remote"`
	Bytes         int64    `json:"bytes"`
	VideoOut      string   `json:"videoOut"`
	AudioOut      string   `json:"audioOut"`
	BufferEvents  int      `json:"bufferEvents"`
	BufferSeconds float64  `json:"bufferSeconds"`
}

func (s *Store) AddHistory(h *HistoryEntry) error {
	_, err := s.db.Exec(`INSERT INTO history(user_id,user_name,item_id,title,file_id,started_at,ended_at,watched,method,reasons,client,ip,remote,bytes,video_out,audio_out,buffer_events,buffer_seconds,startup)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		h.UserID, h.UserName, h.ItemID, h.Title, h.FileID, h.StartedAt, h.EndedAt, h.Watched, h.Method, h.Reasons, h.Client, h.IP, h.Remote, h.Bytes,
		h.VideoOut, h.AudioOut, h.BufferEvents, h.BufferSeconds, h.Startup.encode())
	return err
}

func (s *Store) History(limit, offset int) ([]HistoryEntry, error) {
	// history.title is the show for episodes; the episode comes from items,
	// so older rows get it too.
	return queryAll(s.db, func(r scanner) (h HistoryEntry, err error) {
		var raw string
		err = r.Scan(&h.ID, &h.UserID, &h.UserName, &h.ItemID, &h.Title, &h.Subtitle, &h.FileID, &h.StartedAt, &h.EndedAt, &h.Watched, &h.Method, &h.Reasons,
			&h.Client, &h.IP, &h.Remote, &h.Bytes, &h.VideoOut, &h.AudioOut, &h.BufferEvents, &h.BufferSeconds, &raw)
		h.Startup = decodeStartup(raw)
		return h, err
	}, `SELECT h.id,h.user_id,h.user_name,h.item_id,h.title,
		CASE WHEN i.kind='episode' THEN 'S' || i.season || ' E' || i.episode || CASE WHEN i.episode_end > i.episode THEN '–' || i.episode_end ELSE '' END || ' · ' || i.title ELSE '' END,
		h.file_id,h.started_at,h.ended_at,h.watched,h.method,h.reasons,h.client,h.ip,h.remote,h.bytes,h.video_out,h.audio_out,h.buffer_events,h.buffer_seconds,h.startup
		FROM history h LEFT JOIN items i ON i.id = h.item_id ORDER BY h.started_at DESC, h.id DESC LIMIT ? OFFSET ?`, limit, offset)
}

// PruneHistory deletes plays that started more than days days ago and
// returns how many went. days <= 0 keeps everything.
func (s *Store) PruneHistory(days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	res, err := s.db.Exec(`DELETE FROM history WHERE started_at < ?`, now()-int64(days)*86400)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) ClearHistory() error {
	_, err := s.db.Exec(`DELETE FROM history`)
	return err
}

// FilesForUser returns the files in the libraries user uid may see.
func (s *Store) FilesForUser(uid int64) ([]*File, error) {
	return s.queryFiles(`SELECT `+fileCols+` FROM files WHERE extra='' AND item_id IN (SELECT i.id FROM items i WHERE `+libAccess+`)`, sql.Named("uid", uid))
}
