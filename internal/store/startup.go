package store

import (
	"database/sql"
	"encoding/json"
	"slices"
)

// Startup contains cumulative milliseconds from a single browser clock.
// Method is stamped by the session manager, since later replans can change it.
type Startup struct {
	Entry       string `json:"entry"`
	Ready       int    `json:"ready"`
	Details     int    `json:"details"`
	Plan        int    `json:"plan"`
	Bytes       *int   `json:"bytes,omitempty"`
	Frame       int    `json:"frame"`
	Estimated   bool   `json:"estimated"`
	Interrupted bool   `json:"interrupted"`
	Method      string `json:"method,omitempty"`
}

func (s *Startup) Valid() bool {
	return s != nil && slices.Contains([]string{"play", "resume", "autoplay", "next"}, s.Entry) &&
		s.Ready >= 0 && s.Ready <= s.Details && s.Details <= s.Plan && s.Plan <= s.Frame && s.Frame > 0 && s.Frame <= 600000 &&
		(s.Bytes == nil || (*s.Bytes >= s.Plan && *s.Bytes <= s.Frame))
}

func (s *Startup) encode() string {
	if !s.Valid() {
		return ""
	}
	b, _ := json.Marshal(s)
	return string(b)
}

func decodeStartup(raw string) *Startup {
	var s Startup
	if raw == "" || json.Unmarshal([]byte(raw), &s) != nil || !s.Valid() {
		return nil
	}
	return &s
}

type StartupGroup struct {
	Method    string  `json:"method"`
	Estimated bool    `json:"estimated"`
	Count     int     `json:"count"`
	Median    float64 `json:"median"`
	P95       int     `json:"p95"`
}

func (s *Store) startupGroups(since int64) ([]StartupGroup, error) {
	type group struct {
		method   string
		estimate bool
	}
	times := map[group][]int{}
	err := queryEach(s.db, `SELECT startup FROM history WHERE started_at>=? AND startup!=''`, []any{since}, func(r *sql.Rows) error {
		var raw string
		if err := r.Scan(&raw); err != nil {
			return err
		}
		if x := decodeStartup(raw); x != nil && !x.Interrupted {
			k := group{x.Method, x.Estimated}
			times[k] = append(times[k], x.Frame)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var result []StartupGroup
	for _, method := range []string{"direct", "remux", "transcode"} {
		for _, estimate := range []bool{false, true} {
			a := times[group{method, estimate}]
			n := len(a)
			if n == 0 {
				continue
			}
			slices.Sort(a)
			// Average the middle pair for even counts. P95 uses nearest rank.
			result = append(result, StartupGroup{method, estimate, n, float64(a[(n-1)/2]+a[n/2]) / 2, a[(95*n-1)/100]})
		}
	}
	return result, nil
}
