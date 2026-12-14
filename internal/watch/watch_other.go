//go:build !linux

package watch

// sys has no watches where inotify doesn't exist.
type sys struct{}

func (w *Watcher) rebuild(libs []Lib) map[int64]State {
	states := map[int64]State{}
	for _, l := range libs {
		states[l.ID] = State{Reason: "folder watching needs Linux"}
	}
	return states
}
