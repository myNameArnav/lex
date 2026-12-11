package api

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"lex/internal/store"
)

// noCookie fetches path as an outside player does: no cookie or header.
func (f *accessFixture) noCookie(t *testing.T, path string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, httptest.NewRequest("GET", "http://lex.test"+path, nil))
	return w.Code, w.Body.String()
}

func (f *accessFixture) playLink(t *testing.T, token string, fileID int64) string {
	t.Helper()
	code, body := f.do(t, token, "POST", "/api/files/"+strconv.FormatInt(fileID, 10)+"/link", "")
	if code != 200 {
		t.Fatalf("link for file %d: %d %s", fileID, code, body)
	}
	var r playLinkResp
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	if r.Expires <= time.Now().Unix() {
		t.Fatalf("link already expired: %+v", r)
	}
	return r.Query
}

func TestPlayLink(t *testing.T) {
	f := newAccessFixture(t)
	file := f.privateMovieFile
	direct := "/api/files/" + strconv.FormatInt(file, 10) + "/direct/Secret%20Movie.mp4?"
	q := f.playLink(t, f.all, file)

	if code, body := f.noCookie(t, direct+q); code != 200 || body != "not really a video" {
		t.Fatalf("signed link: %d %q", code, body)
	}
	// The old cookie route still wants a session.
	if code, _ := f.noCookie(t, "/api/files/"+strconv.FormatInt(file, 10)+"/direct?"+q); code != 401 {
		t.Errorf("signed query on the cookie-only route: %d, want 401", code)
	}

	vals := func(edit func(v map[string]string)) string {
		v := map[string]string{}
		for _, kv := range strings.Split(q, "&") {
			k, val, _ := strings.Cut(kv, "=")
			v[k] = val
		}
		edit(v)
		return "d=" + v["d"] + "&e=" + v["e"] + "&s=" + v["s"]
	}
	for name, bad := range map[string]string{
		"no query":      "",
		"bad signature": vals(func(v map[string]string) { v["s"] = strings.Repeat("0", 32) }),
		"later expiry": vals(func(v map[string]string) {
			e, _ := strconv.ParseInt(v["e"], 10, 64)
			v["e"] = strconv.FormatInt(e+3600, 10)
		}),
		"unknown device":  vals(func(v map[string]string) { v["d"] = strings.Repeat("a", store.DeviceIDLen) }),
		"bad device id":   vals(func(v map[string]string) { v["d"] = "x'" }),
		"another file id": "",
	} {
		path := direct + bad
		if name == "another file id" {
			path = "/api/files/" + strconv.FormatInt(f.familyMovieFile, 10) + "/direct/x.mp4?" + q
		}
		if code, _ := f.noCookie(t, path); code != 401 {
			t.Errorf("%s: %d, want 401", name, code)
		}
	}

	// An expired link, signed with the real key, is refused.
	key := store.TokenKey(f.all)
	old := time.Now().Add(-time.Minute).Unix()
	expired := "d=" + store.DeviceID(f.all) + "&e=" + strconv.FormatInt(old, 10) + "&s=" + playSig(key, file, old)
	if code, _ := f.noCookie(t, direct+expired); code != 401 {
		t.Errorf("expired link: %d, want 401", code)
	}
	// So is one that claims to last longer than a link can.
	far := time.Now().Add(30 * 24 * time.Hour).Unix()
	long := "d=" + store.DeviceID(f.all) + "&e=" + strconv.FormatInt(far, 10) + "&s=" + playSig(key, file, far)
	if code, _ := f.noCookie(t, direct+long); code != 401 {
		t.Errorf("over-long link: %d, want 401", code)
	}

	// Subtitles of the same file go through the same link (the fixture has
	// no ffmpeg to convert one, so only the auth is checked).
	sub := "/api/files/" + strconv.FormatInt(file, 10) + "/subs/" + strconv.Itoa(f.privateSub) + ".vtt?"
	if code, body := f.noCookie(t, sub+q); code == 401 || code == 404 {
		t.Errorf("subtitle via link: %d %s", code, body)
	}
	if code, _ := f.noCookie(t, sub); code != 401 {
		t.Errorf("subtitle without a link: %d, want 401", code)
	}

	// Signing the device out revokes its links.
	if err := f.s.St.DeleteToken(f.all); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.noCookie(t, direct+q); code != 401 {
		t.Errorf("link after sign-out: %d, want 401", code)
	}
}

// A link is only as good as the user's access: a restricted user can't get
// one for a library they can't see, nor use one signed before the change.
func TestPlayLinkAccess(t *testing.T) {
	f := newAccessFixture(t)
	if code, _ := f.do(t, f.kid, "POST", "/api/files/"+strconv.FormatInt(f.privateMovieFile, 10)+"/link", ""); code != 404 {
		t.Errorf("kid link for a private file: %d, want 404", code)
	}
	q := f.playLink(t, f.kid, f.familyMovieFile)
	path := "/api/files/" + strconv.FormatInt(f.familyMovieFile, 10) + "/direct/a.mp4?" + q
	if code, _ := f.noCookie(t, path); code != 200 {
		t.Fatalf("kid link for a family file: %d", code)
	}
	if code, body := f.do(t, f.admin, "PUT", "/api/admin/users/"+strconv.FormatInt(f.kidID, 10), `{"allLibraries":false,"libraries":[2]}`); code != 200 {
		t.Fatalf("restrict: %d %s", code, body)
	}
	if code, _ := f.noCookie(t, path); code != 404 {
		t.Errorf("link after losing the library: %d, want 404", code)
	}
}
