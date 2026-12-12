package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"lex/internal/stream"
)

// A show's search reads every episode's subtitles and says which episode
// and moment each line is from; users without the library get a 404.
func TestItemLinesShow(t *testing.T) {
	s, h := securityServer(t)
	s.Subs = stream.NewSubs(t.TempDir(), "ffmpeg", "ffprobe", s.Log)
	admin, _ := s.St.CreateInitialAdmin("admin", "test-password-123")
	viewer, _ := s.St.CreateUser("viewer", "test-password-123", false)
	dir := t.TempDir()
	vtt := map[int]string{
		1: "WEBVTT\n\n00:00:05.000 --> 00:00:07.000\nWinter is coming.\n\n00:10:00.000 --> 00:10:02.000\nThe night is dark.\n",
		2: "WEBVTT\n\n00:20:00.000 --> 00:20:03.000\n<i>Winter's</i> here, and it is COMING\n",
	}
	q := []string{
		`INSERT INTO libraries(id,name,kind,paths,created_at) VALUES(1,'Shows','shows','[]',0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,added_at,updated_at) VALUES(1,1,'show','Thrones','thrones',0,0)`,
	}
	for ep, body := range vtt {
		video := filepath.Join(dir, fmt.Sprintf("Thrones.S01E0%d.mkv", ep))
		os.WriteFile(video, []byte("x"), 0o644)
		os.WriteFile(video[:len(video)-4]+".en.vtt", []byte(body), 0o644)
		q = append(q,
			fmt.Sprintf(`INSERT INTO items(id,library_id,kind,title,sort_title,show_id,season,episode,added_at,updated_at) VALUES(%d,1,'episode','Ep %d','ep',1,1,%d,0,0)`, 10+ep, ep, ep),
			fmt.Sprintf(`INSERT INTO files(id,item_id,library_id,path,size,mtime,added_at) VALUES(%d,%d,1,'%s',1,1,0)`, ep, 10+ep, video))
	}
	for _, x := range q {
		if _, err := s.St.DB().Exec(x); err != nil {
			t.Fatal(err)
		}
	}
	get := func(uid int64, path string) (int, linesResult) {
		tok, _ := s.St.CreateToken(uid, "Test", "127.0.0.1")
		r := httptest.NewRequest("GET", "http://lex.test"+path, nil)
		r.AddCookie(&http.Cookie{Name: "lex_token", Value: tok})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var res linesResult
		json.Unmarshal(w.Body.Bytes(), &res)
		return w.Code, res
	}
	code, res := get(admin.ID, "/api/items/1/lines?q=winter&lang=eng")
	if code != 200 || res.Total != 2 || res.Titles != 2 || res.Pending != 0 {
		t.Fatalf("show search = %d %+v", code, res)
	}
	if h := res.Hits[0]; h.ItemID != 11 || h.Episode != 1 || h.Start != 5 || h.Text != "Winter is coming." || h.Match != [2]int{0, 6} {
		t.Fatalf("first hit = %+v", h)
	}
	if h := res.Hits[1]; h.ItemID != 12 || h.Start != 1200 || h.Text != "Winter's here, and it is COMING" {
		t.Fatalf("second hit = %+v", h)
	}
	if _, res := get(admin.ID, "/api/items/12/lines?q=it+is+coming"); res.Total != 1 || res.Hits[0].Match != [2]int{19, 31} || res.Lang != "eng" {
		t.Fatalf("episode search = %+v", res)
	}
	if code, _ := get(admin.ID, "/api/items/1/lines?q=%3F"); code != 400 {
		t.Fatalf("empty query = %d, want 400", code)
	}
	// check=1 counts episodes without text subtitles, before any search.
	if code, res := get(admin.ID, "/api/items/1/lines?check=1"); code != 200 || res.Titles != 2 || res.NoSubs != 0 || res.Total != 0 || len(res.Hits) != 0 {
		t.Fatalf("check = %d %+v", code, res)
	}
	os.Remove(filepath.Join(dir, "Thrones.S01E02.en.vtt"))
	if code, res := get(admin.ID, "/api/items/1/lines?check=1"); code != 200 || res.Titles != 2 || res.NoSubs != 1 {
		t.Fatalf("check with one episode unsubtitled = %d %+v", code, res)
	}
	s.St.DB().Exec(`UPDATE users SET all_libraries=0 WHERE id=?`, viewer.ID)
	if code, _ := get(viewer.ID, "/api/items/1/lines?q=winter"); code != 404 {
		t.Fatalf("search by a user without the library = %d, want 404", code)
	}
}
