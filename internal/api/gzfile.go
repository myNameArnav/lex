package api

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Subtitles and attached fonts are big text (a 40 MB ASS file gzips to
// 5.6 MB) that the player fetches again for every session. They're
// compressed once, into subs/gz/ (mirroring the path under subs/), and the
// copy is served from then on. Clearing the subtitle cache removes it with
// the rest, and SweepDerived drops copies whose source is gone or changed.

// gzMinSize: smaller files go out as they are (the gzip middleware still
// compresses them on the fly).
const gzMinSize = 16 << 10

var gzBuilding sync.Map // gz path -> true while a request writes it

var fontTypes = map[string]string{".ttf": "font/ttf", ".otf": "font/otf", ".ttc": "font/collection", ".woff": "font/woff", ".woff2": "font/woff2"}

func (s *Server) subsDir() string { return filepath.Join(s.DataDir, "subs") }
func (s *Server) gzDir() string   { return filepath.Join(s.subsDir(), "gz") }

func acceptsGzip(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
}

// serveCompressible sends file p like http.ServeFile, but gzipped from a
// cached copy when the client takes gzip and asks for the whole file.
// Range requests get the plain file: offsets are into the uncompressed
// bytes.
func (s *Server) serveCompressible(w http.ResponseWriter, r *http.Request, p string) {
	if w.Header().Get("Content-Type") == "" {
		// Not in Go's built-in table; the host's mime.types may lack them.
		if ct := fontTypes[strings.ToLower(filepath.Ext(p))]; ct != "" {
			w.Header().Set("Content-Type", ct)
		} else if ct := mime.TypeByExtension(filepath.Ext(p)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
	}
	st, err := os.Stat(p)
	rel, rerr := filepath.Rel(s.subsDir(), p)
	if err != nil || st.IsDir() || st.Size() < gzMinSize || rerr != nil || !filepath.IsLocal(rel) ||
		r.Method != http.MethodGet || r.Header.Get("Range") != "" || !acceptsGzip(r) ||
		!compressible(w.Header().Get("Content-Type")) || s.DataDir == "" {
		http.ServeFile(w, r, p)
		return
	}
	mod := st.ModTime()
	h := w.Header()
	h.Add("Vary", "Accept-Encoding")
	if ims, err := http.ParseTime(r.Header.Get("If-Modified-Since")); err == nil && !mod.Truncate(time.Second).After(ims) {
		h.Set("Last-Modified", mod.UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusNotModified)
		return
	}
	gzp := filepath.Join(s.gzDir(), rel+".gz")
	if f, err := os.Open(gzp); err == nil {
		defer f.Close()
		// The copy carries its source's mtime; a different one means the
		// source was rewritten since.
		if gst, err := f.Stat(); err == nil && gst.ModTime().Equal(mod) {
			h.Set("Content-Encoding", "gzip")
			h.Set("Last-Modified", mod.UTC().Format(http.TimeFormat))
			h.Set("Content-Length", strconv.FormatInt(gst.Size(), 10))
			w.WriteHeader(http.StatusOK)
			io.Copy(w, f)
			return
		}
	}
	if _, busy := gzBuilding.LoadOrStore(gzp, true); busy {
		// Another request is writing the copy: compress this one on the
		// fly (the middleware does) rather than wait.
		http.ServeFile(w, r, p)
		return
	}
	defer gzBuilding.Delete(gzp)
	s.buildAndServeGzip(w, p, gzp, mod)
}

// buildAndServeGzip compresses p into gzp and sends the gzip stream to w at
// the same time. The copy is finished even if the client goes away.
func (s *Server) buildAndServeGzip(w http.ResponseWriter, p, gzp string, mod time.Time) {
	src, err := os.Open(p)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer src.Close()
	var tmp *os.File
	if os.MkdirAll(filepath.Dir(gzp), 0o755) == nil {
		tmp, _ = os.CreateTemp(filepath.Dir(gzp), ".*.tmp")
	}
	h := w.Header()
	h.Set("Content-Encoding", "gzip")
	h.Set("Last-Modified", mod.UTC().Format(http.TimeFormat))
	h.Del("Content-Length")
	w.WriteHeader(http.StatusOK)
	tee := &teeWriter{client: w}
	if tmp != nil {
		tee.file = tmp
	}
	gz := gzPool.Get().(*gzip.Writer)
	gz.Reset(tee)
	_, err = io.Copy(gz, src)
	if cerr := gz.Close(); err == nil {
		err = cerr
	}
	gzPool.Put(gz)
	if tmp == nil {
		return
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && tee.fileErr == nil {
		if os.Chtimes(tmp.Name(), mod, mod) == nil && os.Rename(tmp.Name(), gzp) == nil {
			return
		}
	}
	os.Remove(tmp.Name())
}

// teeWriter writes to the cache file and to the client; a client that goes
// away stops getting bytes, the file still gets them all.
type teeWriter struct {
	client    io.Writer
	clientErr error
	file      io.Writer
	fileErr   error
}

func (t *teeWriter) Write(b []byte) (int, error) {
	if t.client != nil && t.clientErr == nil {
		_, t.clientErr = t.client.Write(b)
	}
	if t.file != nil && t.fileErr == nil {
		_, t.fileErr = t.file.Write(b)
	}
	if (t.client == nil || t.clientErr != nil) && (t.file == nil || t.fileErr != nil) {
		if t.clientErr != nil {
			return 0, t.clientErr
		}
		return 0, t.fileErr
	}
	return len(b), nil
}

// sweepGzip removes gzip copies whose source is gone or has changed, and
// leftovers of interrupted writes. Copies younger than cutoff are kept.
func (s *Server) sweepGzip(cutoff time.Time) (removed int) {
	root := s.gzDir()
	var dirs []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root {
				dirs = append(dirs, p)
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		// A copy carries its source's mtime, so it's judged by its source;
		// only temp files are aged.
		stale := false
		if strings.HasSuffix(p, ".tmp") {
			stale = info.ModTime().Before(cutoff)
		} else if rel, err := filepath.Rel(root, strings.TrimSuffix(p, ".gz")); err == nil {
			src, err := os.Stat(filepath.Join(s.subsDir(), rel))
			stale = err != nil || !src.ModTime().Equal(info.ModTime())
		}
		if stale && os.Remove(p) == nil {
			removed++
		}
		return nil
	})
	// Empty folders (fonts of removed files), deepest first.
	for i := len(dirs) - 1; i >= 0; i-- {
		os.Remove(dirs[i])
	}
	return removed
}
