package api

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/image/draw"

	"lex/internal/store"
)

// Edit details: admins set a movie's or show's title, year, overview,
// genres and artwork by hand, for titles no provider knows or gets right.
// Edited fields are locked (store/edits.go).

const (
	maxArtworkUpload = 20 << 20
	maxArtworkPixels = 50_000_000
	maxArtworkSide   = 3000 // longer side kept; bigger uploads are scaled down
)

// detailsReq is PUT /api/items/{id}/details. Fields left out stay as they
// are; reset lists fields to hand back to metadata.
type detailsReq struct {
	Title     *string   `json:"title,omitempty"`
	SortTitle *string   `json:"sortTitle,omitempty"`
	Year      *int      `json:"year,omitempty"`
	Overview  *string   `json:"overview,omitempty"`
	Genres    *[]string `json:"genres,omitempty"`
	Reset     []string  `json:"reset,omitempty"`
}

// edit checks the request and turns it into a store edit.
func (q detailsReq) edit() (store.ItemEdit, error) {
	e := store.ItemEdit{Reset: q.Reset}
	text := func(name string, v *string, max int, required bool) (*string, error) {
		if v == nil {
			return nil, nil
		}
		t := strings.TrimSpace(*v)
		if required && t == "" {
			return nil, fmt.Errorf("%s can't be empty", name)
		}
		if utf8.RuneCountInString(t) > max {
			return nil, fmt.Errorf("%s is longer than %d characters", name, max)
		}
		return &t, nil
	}
	var err error
	if e.Title, err = text("title", q.Title, 300, true); err != nil {
		return e, err
	}
	if e.SortTitle, err = text("sort title", q.SortTitle, 300, false); err != nil {
		return e, err
	}
	if e.Overview, err = text("overview", q.Overview, 10000, false); err != nil {
		return e, err
	}
	if q.Year != nil {
		if y := *q.Year; y != 0 && (y < 1850 || y > 2200) {
			return e, fmt.Errorf("year %d is out of range", y)
		}
		e.Year = q.Year
	}
	if q.Genres != nil {
		genres := []string{}
		seen := map[string]bool{}
		for _, g := range *q.Genres {
			g = strings.TrimSpace(g)
			if g == "" || seen[strings.ToLower(g)] {
				continue
			}
			if utf8.RuneCountInString(g) > 60 {
				return e, fmt.Errorf("genre %q is too long", g)
			}
			seen[strings.ToLower(g)] = true
			genres = append(genres, g)
		}
		if len(genres) > 20 {
			return e, errors.New("at most 20 genres")
		}
		e.Genres = &genres
	}
	for _, f := range q.Reset {
		if !store.EditableField(f) {
			return e, fmt.Errorf("unknown field %q", f)
		}
	}
	return e, nil
}

func (s *Server) editDetails(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req detailsReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	e, err := req.edit()
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !s.applyEdit(w, id, e) {
		return
	}
	it, err := s.St.Item(id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, it)
}

// applyEdit writes e, answering the request itself when it fails.
func (s *Server) applyEdit(w http.ResponseWriter, id int64, e store.ItemEdit) bool {
	err := s.St.EditItem(id, e)
	switch {
	case errors.Is(err, store.ErrNotEditable):
		writeErr(w, 400, err.Error())
		return false
	case err != nil:
		notFoundOr500(w, err)
		return false
	}
	s.Log.Infof("edit details: item %d edited by hand", id)
	if len(e.Reset) > 0 && s.Agent != nil {
		s.Agent.Trigger()
	}
	return true
}

// uploadArtwork stores an uploaded poster or backdrop (PUT
// /api/items/{id}/image/{kind}, the image as the body) in the image cache,
// re-encoded as JPEG, and sets it as the item's artwork. Lex never writes
// to the media folders, which are often mounted read-only.
func (s *Server) uploadArtwork(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	kind := r.PathValue("kind")
	if kind != "poster" && kind != "backdrop" {
		writeErr(w, 400, "kind must be poster or backdrop")
		return
	}
	it, err := s.St.Item(id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	if it.Kind != "movie" && it.Kind != "show" {
		writeErr(w, 400, store.ErrNotEditable.Error())
		return
	}
	// The server's ReadTimeout is for ordinary requests; 20 MB over a slow
	// uplink takes longer.
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Minute))
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, maxArtworkUpload+1))
	if err != nil {
		writeErr(w, 400, "upload failed")
		return
	}
	if len(data) > maxArtworkUpload {
		writeErr(w, 413, "image is larger than 20 MB")
		return
	}
	ref, err := s.storeArtwork(data)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	e := store.ItemEdit{}
	if kind == "poster" {
		e.Poster = &ref
	} else {
		e.Backdrop = &ref
	}
	if !s.applyEdit(w, id, e) {
		return
	}
	if it, err = s.St.Item(id); err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, it)
}

// uploadPrefix starts the names of uploaded artwork in the image cache.
// It is the only copy, so clearing the cache keeps these files.
const uploadPrefix = "upload-"

// isUpload reports whether an image cache file is uploaded artwork.
func isUpload(name string) bool { return strings.HasPrefix(name, uploadPrefix) }

// storeArtwork checks an uploaded image, scales it down when huge and
// writes it to the image cache as JPEG. It returns the image reference.
func (s *Server) storeArtwork(data []byte) (string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		return "", errors.New("not a JPEG, PNG or WebP image")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxArtworkPixels {
		return "", errors.New("image dimensions are too large")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", errors.New("image can't be read")
	}
	if b := img.Bounds(); max(b.Dx(), b.Dy()) > maxArtworkSide {
		w, h := b.Dx(), b.Dy()
		if w >= h {
			w, h = maxArtworkSide, h*maxArtworkSide/w
		} else {
			w, h = w*maxArtworkSide/h, maxArtworkSide
		}
		dst := image.NewRGBA(image.Rect(0, 0, max(w, 1), max(h, 1)))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		return "", err
	}
	sum := sha1.Sum(buf.Bytes())
	name := uploadPrefix + hex.EncodeToString(sum[:10]) + ".jpg"
	dst := filepath.Join(s.Images.Dir, name)
	if _, err := os.Stat(dst); err != nil {
		tmp, err := os.CreateTemp(s.Images.Dir, ".up-*")
		if err != nil {
			return "", err
		}
		if _, err := tmp.Write(buf.Bytes()); err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return "", err
		}
		if err := tmp.Close(); err != nil {
			os.Remove(tmp.Name())
			return "", err
		}
		if err := os.Rename(tmp.Name(), dst); err != nil {
			os.Remove(tmp.Name())
			return "", err
		}
	}
	return "cache:" + name, nil
}
