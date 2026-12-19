package api

import (
	"fmt"
	"testing"
	"time"
)

func TestOfflineSync(t *testing.T) {
	f := newAccessFixture(t)
	post := func(token string, id int64, change string, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"userId":%d,%s}`, f.kidID, change)
		status, resp := f.do(t, token, "POST", fmt.Sprintf("/api/items/%d/offline", id), body)
		if status != want {
			t.Fatalf("sync %s: got %d %s, want %d", body, status, resp, want)
		}
	}
	const add = `"watchlist":true`
	post(f.admin, familyMovie, add, 409)
	post(f.kid, privateMovie, add, 404)
	post(f.kid, familyEp, add, 400)
	post(f.kid, familyMovie, add, 200)
	post(f.kid, familyMovie, add, 200)
	if items, err := f.s.St.Watchlist(f.kidID, 0); err != nil || len(items) != 1 || items[0].ID != familyMovie {
		t.Fatalf("watchlist: %v %v", items, err)
	}
	now := time.Now().Unix()
	progress := func(file, at int64, pos int) string {
		return fmt.Sprintf(`"fileId":%d,"recordedAt":%d,"position":%d`, file, at, pos)
	}
	post(f.kid, familyMovie, progress(f.privateMovieFile, now, 120), 404)
	post(f.kid, familyMovie, progress(f.familyMovieFile, now, 1801), 400)
	post(f.kid, familyMovie, progress(f.familyMovieFile, now-8*86400, 120), 400)
	post(f.kid, familyMovie, progress(f.familyMovieFile, now-20, 120), 200)
	post(f.kid, familyMovie, progress(f.familyMovieFile, now-30, 80), 200)
	if ud, err := f.s.St.GetUserData(f.kidID, familyMovie); err != nil || ud.Position != 120 || ud.PlayCount != 0 {
		t.Fatalf("resume: %+v %v", ud, err)
	}
}
