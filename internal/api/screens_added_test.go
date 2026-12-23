package api

import (
	"strings"
	"testing"
	"time"

	"lex/internal/screens"
	"lex/internal/screens/screenstest"
	"lex/internal/store"
)

func TestScreenAddedByAddress(t *testing.T) {
	r := newRemoteTest(t, fcast4)
	r.s.screens.found = []screens.Device{{ID: "other", Name: "Other", Kind: screens.Cast, Addr: "127.0.0.1:1"}}
	for _, bad := range []string{"", "tv.example.com", "8.8.8.8", "127.0.0.1", "169.254.1.1", "::1", "192.168.1.20:80"} {
		if w := adminRequest(t, r.h, r.token, "POST", "/api/admin/screens", `{"address":"`+bad+`"}`); w.Code != 400 {
			t.Errorf("%q: %d %s", bad, w.Code, w.Body)
		}
	}
	was := identifyScreen
	t.Cleanup(func() { identifyScreen = was })
	identifyScreen = func(string) (screens.Device, error) { return screens.Identify(r.tv.Addr) }
	add := func() {
		t.Helper()
		if w := adminRequest(t, r.h, r.token, "POST", "/api/admin/screens", `{"address":"192.168.1.20"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"Test TV"`) {
			t.Fatalf("add: %d %s", w.Code, w.Body)
		}
	}
	add()
	add() // once more is no second TV
	list := r.s.findScreens(false)
	if len(list) != 2 || !list[1].Added || list[1].Key != r.tv.Key {
		t.Fatalf("screens = %+v", list)
	}
	id := list[1].ID
	play := func() (int, string) {
		w := adminRequest(t, r.h, r.token, "POST", "/api/screens/"+id+"/play", playBody(r.eps[0], ""))
		return w.Code, w.Body.String()
	}
	if c, b := play(); c != 200 {
		t.Fatalf("play: %d %s", c, b)
	}
	r.until("playing", func(v screenPlayView) bool { return v.State == "playing" })
	adminRequest(t, r.h, r.token, "POST", "/api/screens/"+id+"/control", `{"action":"stop"}`)

	// Another machine at that address isn't the TV.
	a := r.s.St.AddedScreens()[0]
	a.Key = screenstest.NewFCast4(t).Key
	r.s.St.AddScreen(a)
	if c, b := play(); c != 502 || !strings.Contains(b, "identifies itself differently") {
		t.Errorf("another key: %d %s", c, b)
	}
	add()

	// Found by the search as well, it is listed once.
	r.s.screens.mu.Lock()
	r.s.screens.found = []screens.Device{{ID: "found", Name: "Test TV", Kind: screens.FCast, Addr: r.tv.Addr, Key: r.tv.Key}}
	r.s.screens.foundAt = time.Now()
	r.s.screens.mu.Unlock()
	if l := r.s.findScreens(false); len(l) != 1 || l[0].Added {
		t.Errorf("both: %+v", l)
	}
	if w := adminRequest(t, r.h, r.token, "DELETE", "/api/admin/screens/"+id, ""); w.Code != 200 || len(r.s.St.AddedScreens()) != 0 {
		t.Errorf("remove: %d, left %+v", w.Code, r.s.St.AddedScreens())
	}
}

// Only admins point the server at an address.
func TestScreenAddedAdminOnly(t *testing.T) {
	s, h, _, _, _ := screenServer(t, fcast4)
	if _, err := s.St.UpdateConfig(func(c *store.Config) error { c.PlayOnTV = "everyone"; return nil }); err != nil {
		t.Fatal(err)
	}
	u, err := s.St.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(u.ID, "Test", "127.0.0.1")
	for _, x := range [][2]string{{"POST", "/api/admin/screens"}, {"DELETE", "/api/admin/screens/x"}} {
		if w := adminRequest(t, h, token, x[0], x[1], `{"address":"192.168.1.20"}`); w.Code != 403 {
			t.Errorf("%v: %d", x, w.Code)
		}
	}
}
