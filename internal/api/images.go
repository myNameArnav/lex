package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/deepteams/webp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"lex/internal/proc"
	"lex/internal/store"
)

var thumbFailed sync.Map // item id (or extraThumbKey) -> time of failure

// imageRef picks the artwork reference for an item with sensible fallbacks.
func (s *Server) imageRef(it *store.Item, kind string) string {
	parent := func(id int64) *store.Item {
		if id == 0 {
			return nil
		}
		p, err := s.St.Item(id)
		if err != nil {
			return nil
		}
		return p
	}
	// Movies and shows no provider (or local file) has artwork for get a
	// frame of the video instead, once metadata has had its go.
	frame := (it.Kind == "movie" || it.Kind == "show") && it.MetaStatus != store.MetaPending && s.St.Config().GenerateThumbs
	switch kind {
	case "series":
		// Spoiler-protected shelves must never fall back to a video frame.
		if it.Kind != "show" {
			return ""
		}
		if it.Backdrop != "" {
			return it.Backdrop
		}
		return it.Poster
	case "poster":
		if it.Poster != "" {
			return it.Poster
		}
		if frame {
			return "gen-poster:"
		}
		if it.Kind == "episode" {
			if p := parent(it.ParentID); p != nil && p.Poster != "" {
				return p.Poster
			}
		}
		if p := parent(it.ShowID); p != nil {
			return p.Poster
		}
	case "backdrop":
		if it.Backdrop != "" {
			return it.Backdrop
		}
		if frame {
			return "gen:"
		}
		if p := parent(it.ShowID); p != nil && p.Backdrop != "" {
			return p.Backdrop
		}
	case "thumb":
		if it.Thumb != "" {
			return it.Thumb
		}
		if it.Kind == "movie" && it.Backdrop != "" {
			return it.Backdrop
		}
		if s.St.Config().GenerateThumbs && (it.Kind == "episode" || it.Kind == "movie") {
			return "gen:"
		}
		if p := parent(it.ShowID); p != nil && p.Backdrop != "" {
			return p.Backdrop
		}
	}
	return ""
}

func (s *Server) resolveImage(ctx context.Context, it *store.Item, ref string) (string, error) {
	switch {
	case ref == "":
		return "", fmt.Errorf("no image")
	case ref == "gen:":
		return s.generateThumb(ctx, it)
	case ref == "gen-poster:":
		return s.framePoster(ctx, it)
	case strings.HasPrefix(ref, "url:"):
		c, err := s.Images.Fetch(ctx, strings.TrimPrefix(ref, "url:"))
		if err != nil {
			return "", err
		}
		return s.Images.Path(c), nil
	default:
		p := s.Images.Path(ref)
		if p == "" {
			return "", fmt.Errorf("bad image ref")
		}
		return p, nil
	}
}

func (s *Server) itemImage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	kind := r.PathValue("kind")
	if kind != "poster" && kind != "backdrop" && kind != "thumb" && kind != "series" {
		writeErr(w, 400, "bad kind")
		return
	}
	it, ok := s.itemFor(w, r, id)
	if !ok {
		return
	}
	ref := s.imageRef(it, kind)
	p, err := s.resolveImage(r.Context(), it, ref)
	if r.Context().Err() != nil {
		return
	}
	pending := errors.Is(err, context.DeadlineExceeded) && (ref == "gen:" || ref == "gen-poster:")
	if err != nil || p == "" {
		// Episode thumb generation failed: fall back to show backdrop.
		if kind == "thumb" && ref == "gen:" {
			if show, e := s.St.Item(it.ShowID); e == nil && show.Backdrop != "" {
				p, err = s.resolveImage(r.Context(), show, show.Backdrop)
			}
		}
		if err != nil || p == "" {
			if pending {
				framePending(w)
				return
			}
			noImage(w)
			return
		}
	}
	if pending {
		// The show backdrop is temporary. A month-long cache entry here
		// would hide the episode frame even after extraction finishes.
		s.serveImageCached(w, r, p, pendingFrameCache)
		return
	}
	s.serveImage(w, r, p)
}

// castImage only accepts an index into stored metadata, never a client-supplied
// URL. The existing artwork client enforces public addresses and download limits.
func (s *Server) castImage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || index < 0 {
		writeErr(w, 400, "bad cast index")
		return
	}
	it, ok := s.itemFor(w, r, id)
	if !ok {
		return
	}
	if index >= len(it.Cast) || it.Cast[index].Image == "" {
		http.Error(w, "no image", 404)
		return
	}
	ref, err := s.Images.Fetch(r.Context(), it.Cast[index].Image)
	if err != nil {
		noImage(w)
		return
	}
	s.serveImage(w, r, s.Images.Path(ref))
}

// metaPosterHosts are the image hosts that metadata search results link to.
// The page's CSP only allows same-origin images, so Fix match shows their
// posters through metadataPoster.
var metaPosterHosts = map[string]bool{
	"image.tmdb.org":       true,
	"static.tvmaze.com":    true,
	"assets.fanart.tv":     true,
	"artworks.thetvdb.com": true,
}

// metaPosterURL is the same-origin address of a search result's poster.
func metaPosterURL(u string) string {
	if u == "" {
		return ""
	}
	return "/api/admin/metadata/poster?url=" + url.QueryEscape(u)
}

// metadataPoster proxies a metadata search poster (admin only), through the
// artwork client's public-address checks, size cap and disk cache.
func (s *Server) metadataPoster(w http.ResponseWriter, r *http.Request) {
	u, err := url.Parse(r.URL.Query().Get("url"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" || !metaPosterHosts[u.Hostname()] {
		writeErr(w, 400, "unsupported image URL")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	ref, err := s.Images.Fetch(ctx, u.String())
	if err != nil || ref == "" {
		noImage(w)
		return
	}
	s.serveImage(w, r, s.Images.Path(ref))
}

const pendingFrameCache = "private, max-age=15"

func framePending(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", pendingFrameCache)
	http.Error(w, "no image", http.StatusNotFound)
}

func (s *Server) serveImage(w http.ResponseWriter, r *http.Request, p string) {
	s.serveImageCached(w, r, p, "private, max-age=2592000")
}

func (s *Server) serveImageCached(w http.ResponseWriter, r *http.Request, p, cacheControl string) {
	if wd := snapWidth(qInt(r, "w", 0)); wd > 0 {
		// The format follows Accept, so caches must key on it.
		w.Header().Add("Vary", "Accept")
		if rp, err := s.resized(r.Context(), p, wd, acceptsWebP(r)); err == nil {
			p = rp
		} else if r.Context().Err() != nil {
			return
		} else {
			s.Log.Debugf("resize %s: %v", p, err)
		}
	}
	if !serveFile(w, r, p, cacheControl) {
		http.Error(w, "no image", 404)
	}
}

// serveFile sends file p with the given Cache-Control. It reports false,
// having sent nothing, when p can't be read.
func serveFile(w http.ResponseWriter, r *http.Request, p, cacheControl string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
	return true
}

// noImage answers an image that isn't there (yet); the browser asks again
// in 5 minutes.
func noImage(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.Error(w, "no image", 404)
}

func snapWidth(w int) int {
	if w <= 0 {
		return 0
	}
	for _, s := range []int{160, 240, 320, 480, 640, 960, 1280} {
		if w <= s {
			return s
		}
	}
	return 0 // bigger than our largest bucket: serve original
}

// acceptsWebP reports whether the browser lists WebP in Accept. Every
// current browser does for images; anything else gets JPEG.
func acceptsWebP(r *http.Request) bool {
	for _, v := range r.Header.Values("Accept") {
		for _, t := range strings.Split(v, ",") {
			if mt, _, _ := strings.Cut(t, ";"); strings.TrimSpace(mt) == "image/webp" {
				return true
			}
		}
	}
	return false
}

// webpQuality: on real posters shown at card size, quality 80 looks a
// little better than JPEG quality 82 and is about a third smaller.
const webpQuality = 80

// resizeVersion goes into resized copies' names; change it when resizing
// changes, so old copies stop being served (sweepResized then drops them).
const resizeVersion = "sharp|"

// resized caps the width without upscaling. WebP clients can also benefit
// at the original dimensions. Reuse the source if encoding saves no bytes.
func (s *Server) resized(ctx context.Context, src string, w int, webp bool) (string, error) {
	st, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	ext := ".jpg"
	if webp {
		ext = ".webp"
	}
	h := sha1.Sum([]byte(resizeVersion + src + "|" + strconv.FormatInt(st.ModTime().UnixNano(), 10)))
	dst := filepath.Join(s.Images.Dir, "r", fmt.Sprintf("%d-%s%s", w, hex.EncodeToString(h[:10]), ext))
	// An empty cache entry remembers that the original was smaller.
	cached := func() string {
		info, err := os.Stat(dst)
		if err != nil {
			return ""
		}
		touchResized(dst, info.ModTime())
		if info.Size() == 0 || info.Size() >= st.Size() {
			return src
		}
		return dst
	}
	if path := cached(); path != "" {
		return path, nil
	}
	// A page left behind drops its artwork requests: don't make the next
	// page's wait for them. Over HTTP/2 a scroll can leave dozens.
	select {
	case s.resizeSem <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-s.resizeSem }()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if path := cached(); path != "" {
		return path, nil
	}
	f, err := os.Open(src)
	if err != nil {
		return "", err
	}
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		f.Close()
		return "", err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 20_000_000 {
		f.Close()
		return "", fmt.Errorf("image dimensions exceed resize limit")
	}
	if cfg.Width <= w && (!webp || format == "webp") {
		f.Close()
		return src, nil
	}
	f.Seek(0, 0)
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		return "", err
	}
	out := img
	if cfg.Width > w {
		scaled := image.NewRGBA(image.Rect(0, 0, w, max(1, cfg.Height*w/cfg.Width)))
		scaleArt(scaled, img)
		out = scaled
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	of, err := os.CreateTemp(filepath.Dir(dst), ".resize-*"+ext)
	if err != nil {
		return "", err
	}
	tmp := of.Name()
	defer os.Remove(tmp)
	if webp {
		err = encodeWebP(of, out)
	} else {
		err = jpeg.Encode(of, out, &jpeg.Options{Quality: 82})
	}
	if err != nil {
		of.Close()
		os.Remove(tmp)
		return "", err
	}
	path := dst
	if info, statErr := of.Stat(); statErr == nil && info.Size() >= st.Size() {
		path = src
		err = of.Truncate(0)
	}
	if closeErr := of.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	return path, os.Rename(tmp, dst)
}

// scaleArt scales src to fill dst. ApproxBiLinear samples a few source
// pixels per output pixel, so the big downscales card art needs (originals
// 500 to 4000 px wide) alias into soft, jagged posters. CatmullRom filters
// properly but costs about a second per 4K original on a Raspberry Pi, so
// card widths first average k-by-k blocks down to at most twice the size
// (cheap, and alias-free), then CatmullRom the rest of the way. Backdrop
// widths are small downscales, where ApproxBiLinear is fine.
const sharpMaxWidth = 640

func scaleArt(dst *image.RGBA, src image.Image) {
	dr, sr := dst.Bounds(), src.Bounds()
	if dr.Dx() > sharpMaxWidth {
		draw.ApproxBiLinear.Scale(dst, dr, src, sr, draw.Src, nil)
		return
	}
	if k := (sr.Dx() + 2*dr.Dx() - 1) / (2 * dr.Dx()); k >= 2 {
		switch s := src.(type) {
		case *image.YCbCr:
			// JPEGs decode to YCbCr. Averaging it matches averaging RGB (the
			// conversion is linear), and skips converting every source pixel.
			src = boxShrinkYCbCr(s, k)
		case *image.RGBA:
			src = boxShrink(s, k)
		default:
			rgba := image.NewRGBA(image.Rect(0, 0, sr.Dx(), sr.Dy()))
			draw.Draw(rgba, rgba.Bounds(), src, sr.Min, draw.Src)
			src = boxShrink(rgba, k)
		}
		sr = src.Bounds()
	}
	draw.CatmullRom.Scale(dst, dr, src, sr, draw.Src, nil)
}

// boxShrink averages k-by-k blocks of src (partial blocks at the right and
// bottom edges average what they have).
func boxShrink(src *image.RGBA, k int) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := (sw+k-1)/k, (sh+k-1)/k
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	sums := make([]uint32, dw*4)
	for oy := 0; oy < dh; oy++ {
		clear(sums)
		y1 := min(oy*k+k, sh)
		for y := oy * k; y < y1; y++ {
			row := src.Pix[y*src.Stride : y*src.Stride+sw*4]
			for x := 0; x < sw; x++ {
				o := (x / k) * 4
				sums[o] += uint32(row[x*4])
				sums[o+1] += uint32(row[x*4+1])
				sums[o+2] += uint32(row[x*4+2])
				sums[o+3] += uint32(row[x*4+3])
			}
		}
		rows := uint32(y1 - oy*k)
		drow := out.Pix[oy*out.Stride:]
		for ox := 0; ox < dw; ox++ {
			n := rows * uint32(min(ox*k+k, sw)-ox*k)
			for c := 0; c < 4; c++ {
				drow[ox*4+c] = uint8((sums[ox*4+c] + n/2) / n)
			}
		}
	}
	return out
}

// boxShrinkYCbCr is boxShrink for a YCbCr source, at full resolution.
func boxShrinkYCbCr(src *image.YCbCr, k int) *image.YCbCr {
	// Chroma planes are subsampled by 2^hx across and 2^vy down.
	hx, vy := 0, 0
	switch src.SubsampleRatio {
	case image.YCbCrSubsampleRatio422:
		hx = 1
	case image.YCbCrSubsampleRatio420:
		hx, vy = 1, 1
	case image.YCbCrSubsampleRatio440:
		vy = 1
	case image.YCbCrSubsampleRatio411:
		hx = 2
	case image.YCbCrSubsampleRatio410:
		hx, vy = 2, 1
	}
	r := src.Rect
	sw, sh := r.Dx(), r.Dy()
	dw, dh := (sw+k-1)/k, (sh+k-1)/k
	out := image.NewYCbCr(image.Rect(0, 0, dw, dh), image.YCbCrSubsampleRatio444)
	sums := make([]uint32, dw*3)
	// Source rows and columns, in plane coordinates.
	x0, y0 := r.Min.X, r.Min.Y
	cx0 := x0 >> hx << hx
	for oy := 0; oy < dh; oy++ {
		clear(sums)
		y1 := min(oy*k+k, sh)
		for y := oy * k; y < y1; y++ {
			yrow := src.Y[(y0+y-r.Min.Y)*src.YStride+(x0-r.Min.X):]
			ci := ((y0+y)>>vy - y0>>vy) * src.CStride
			cb, cr := src.Cb[ci:], src.Cr[ci:]
			for x := 0; x < sw; x++ {
				o := (x / k) * 3
				c := (x0+x)>>hx - cx0>>hx
				sums[o] += uint32(yrow[x])
				sums[o+1] += uint32(cb[c])
				sums[o+2] += uint32(cr[c])
			}
		}
		rows := uint32(y1 - oy*k)
		for ox := 0; ox < dw; ox++ {
			n := rows * uint32(min(ox*k+k, sw)-ox*k)
			i := oy*out.YStride + ox
			out.Y[i] = uint8((sums[ox*3] + n/2) / n)
			out.Cb[i] = uint8((sums[ox*3+1] + n/2) / n)
			out.Cr[i] = uint8((sums[ox*3+2] + n/2) / n)
		}
	}
	return out
}

// encodeWebP writes img as lossy WebP. The encoder is pure Go; a panic in
// it turns into an error, so the request falls back to the original.
func encodeWebP(out io.Writer, img image.Image) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("webp encode: %v", p)
		}
	}()
	return webp.Encode(out, img, &webp.EncoderOptions{Quality: webpQuality, Method: 4})
}

// Resized copies are named by a hash of their source, so nothing says when
// one is orphaned (artwork replaced, title removed). Their mtime instead
// tracks use, to the day, and sweepResized drops the ones unused for
// resizedUnused.
const (
	resizedTouch  = 24 * time.Hour
	resizedUnused = 30 * 24 * time.Hour
)

func touchResized(p string, mod time.Time) {
	if now := time.Now(); now.Sub(mod) > resizedTouch {
		os.Chtimes(p, now, now)
	}
}

// sweepResized removes resized copies not served for resizedUnused.
func (s *Server) sweepResized() (removed int) {
	dir := filepath.Join(s.Images.Dir, "r")
	ents, _ := os.ReadDir(dir)
	cutoff := time.Now().Add(-resizedUnused)
	for _, e := range ents {
		info, err := e.Info()
		if err != nil || e.IsDir() || !info.ModTime().Before(cutoff) {
			continue
		}
		if os.Remove(filepath.Join(dir, e.Name())) == nil {
			removed++
		}
	}
	return removed
}

// generateThumb grabs a frame from the video for items without artwork.
func (s *Server) generateThumb(ctx context.Context, it *store.Item) (string, error) {
	dst := s.Images.ThumbPath(it.ID)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	if t, ok := thumbFailed.Load(it.ID); ok && time.Since(t.(time.Time)) < time.Hour {
		return "", fmt.Errorf("thumbnail generation failed recently")
	}
	var f *store.File
	if it.Kind == "show" {
		f, _ = s.St.FirstEpisodeFile(it.ID)
	} else if files, err := s.St.ItemFiles(it.ID); err == nil && len(files) > 0 {
		f = files[0]
	}
	if f == nil {
		return "", fmt.Errorf("no file")
	}
	return s.grabFrame(ctx, f, dst, it.ID)
}

// framePoster crops a 2:3 poster from the middle of an item's generated
// thumbnail.
func (s *Server) framePoster(ctx context.Context, it *store.Item) (string, error) {
	dst := s.Images.FramePosterPath(it.ID)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	src, err := s.generateThumb(ctx, it)
	if err != nil {
		return "", err
	}
	if err := cropPoster(src, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// cropPoster writes the widest 2:3 slice from the middle of the image at
// src to dst as a JPEG.
func cropPoster(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	img, _, err := image.Decode(in)
	in.Close()
	if err != nil {
		return err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w*3 > h*2 {
		w = h * 2 / 3
	} else {
		h = w * 3 / 2
	}
	if w <= 0 || h <= 0 {
		return fmt.Errorf("frame too small")
	}
	x, y := b.Min.X+(b.Dx()-w)/2, b.Min.Y+(b.Dy()-h)/2
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Copy(out, image.Point{}, img, image.Rect(x, y, x+w, y+h), draw.Src, nil)
	tmp := dst + ".tmp.jpg"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, out, &jpeg.Options{Quality: 85}); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// extraThumbKey is a local extra's key in thumbFailed (item ids are
// positive).
func extraThumbKey(fileID int64) int64 { return -fileID }

// extraThumb serves a frame of a local extra (GET /api/files/{id}/thumb).
func (s *Server) extraThumb(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	if f.Extra == "" {
		writeErr(w, 404, "not an extra")
		return
	}
	dst := s.Images.ExtraThumbPath(f.ID)
	if _, err := os.Stat(dst); err != nil {
		if t, ok := thumbFailed.Load(extraThumbKey(f.ID)); ok && time.Since(t.(time.Time)) < time.Hour {
			noImage(w)
			return
		}
		if _, err := s.grabFrame(r.Context(), f, dst, extraThumbKey(f.ID)); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				framePending(w)
				return
			}
			noImage(w)
			return
		}
	}
	s.serveImage(w, r, dst)
}

// grabFrame writes a frame from about a fifth into f to dst, recording a
// failure under failKey in thumbFailed.
func (s *Server) grabFrame(ctx context.Context, f *store.File, dst string, failKey int64) (string, error) {
	err := s.waitForFrame(ctx, func() error {
		return s.extractFrame(f, dst, failKey)
	})
	if err != nil {
		return "", err
	}
	return dst, nil
}

// Limit the whole wait, including queue time. A slow media disk can
// otherwise tie up a browser's connections for minutes on a season page.
// Only the frame already running may finish in the background, still
// holding the single worker slot and subject to the ffmpeg timeout.
func (s *Server) waitForFrame(ctx context.Context, extract func() error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case s.thumbSem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		<-s.thumbSem
		return err
	}
	done := make(chan error, 1)
	go func() {
		defer func() { <-s.thumbSem }()
		done <- extract()
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) extractFrame(f *store.File, dst string, failKey int64) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	at := 60.0
	if f.Duration > 0 {
		at = f.Duration * 0.2
	}
	tctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	tmp := dst + ".tmp.jpg"
	args := append([]string{"-hide_banner", "-nostdin", "-loglevel", "error", "-ss", strconv.FormatFloat(at, 'f', 1, 64),
		"-skip_frame", "nokey"}, proc.LocalInput(f.Path)...)
	cmd := exec.CommandContext(tctx, s.FF.Path, append(args, "-frames:v", "1", "-vf", "scale=640:-2,format=yuvj420p", "-q:v", "5", "-y", tmp)...)
	if err := cmd.Start(); err != nil {
		return err
	}
	proc.Nice(cmd.Process.Pid, 10)
	if err := cmd.Wait(); err != nil {
		os.Remove(tmp)
		thumbFailed.Store(failKey, time.Now())
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	return nil
}
