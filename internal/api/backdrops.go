package api

import (
	"context"
	"time"
)

// WarmBackdrops prepares Home artwork one variant at a time. Never fetch
// remote files, extract frames or start another encode during playback.
func (s *Server) WarmBackdrops(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ref := <-s.artQueue:
			path := s.Images.CachedPath(ref)
			if path == "" {
				continue
			}
			for _, width := range []int{1280, 960, 640} {
				if !s.waitForArtIdle(ctx) {
					return
				}
				if _, err := s.resized(path, width, true); err != nil {
					break
				}
			}
		}
	}
}

func (s *Server) waitForArtIdle(ctx context.Context) bool {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
			if len(s.resizeSem) == 0 && s.Sess.Active() == 0 && s.Quiet.Open() && len(s.Stats.Snapshot().Strains()) == 0 {
				return true
			}
		}
	}
}
