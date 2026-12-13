package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
)

// Config.TVStreams live in their own table, one row per stream in lineup
// order (pos), not in the config row: a 546-channel playlist was 156 KB of
// a 167 KB config that every settings save rewrote. Saves now write only
// the streams that changed. data is the stream as JSON, id included.
const tvStreamsTable = `CREATE TABLE IF NOT EXISTS tv_streams(
	id   TEXT PRIMARY KEY,
	pos  INTEGER NOT NULL,
	data TEXT NOT NULL
)`

// moveTVStreams (migration 4) creates tv_streams and moves the config's
// tvStreams into it. Run again over a database that already moved them, it
// finds no tvStreams in the config and leaves the table alone.
func moveTVStreams(tx *sql.Tx) error {
	if _, err := tx.Exec(tvStreamsTable); err != nil {
		return err
	}
	var raw string
	err := tx.QueryRow(`SELECT value FROM kv WHERE key='config'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	list, ok := m["tvStreams"]
	if !ok {
		return nil
	}
	var streams []TVStream
	if err := json.Unmarshal(list, &streams); err != nil {
		return fmt.Errorf("config tvStreams: %w", err)
	}
	// The config's list is the newer one if both somehow exist.
	if _, err := tx.Exec(`DELETE FROM tv_streams`); err != nil {
		return err
	}
	if err := syncTVStreams(tx, streams); err != nil {
		return err
	}
	delete(m, "tvStreams")
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE kv SET value=? WHERE key='config'`, string(b))
	return err
}

// loadTVStreams reads the streams in lineup order.
func loadTVStreams(db dbtx) ([]TVStream, error) {
	rows, err := db.Query(`SELECT data FROM tv_streams ORDER BY pos, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TVStream{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var st TVStream
		if err := json.Unmarshal([]byte(data), &st); err != nil {
			return nil, fmt.Errorf("tv stream: %w", err)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// syncTVStreams makes the table hold streams, in their order, touching only
// the rows that differ. Ids must be unique (normalize sees to that); a
// repeat keeps the first.
func syncTVStreams(tx dbtx, streams []TVStream) error {
	type row struct {
		pos  int
		data string
	}
	have := map[string]row{}
	rows, err := tx.Query(`SELECT id, pos, data FROM tv_streams`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var r row
		if err := rows.Scan(&id, &r.pos, &r.data); err != nil {
			rows.Close()
			return err
		}
		have[id] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	keep := map[string]bool{}
	for i, st := range streams {
		if keep[st.ID] {
			continue
		}
		keep[st.ID] = true
		want := row{i, jsonString(st)}
		if r, ok := have[st.ID]; ok && r == want {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO tv_streams(id,pos,data) VALUES(?,?,?)
			ON CONFLICT(id) DO UPDATE SET pos=excluded.pos, data=excluded.data`, st.ID, want.pos, want.data); err != nil {
			return err
		}
	}
	for id := range have {
		if !keep[id] {
			if _, err := tx.Exec(`DELETE FROM tv_streams WHERE id=?`, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// sameStreams reports whether two stream lists are equal, empty and nil
// alike.
func sameStreams(a, b []TVStream) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}
