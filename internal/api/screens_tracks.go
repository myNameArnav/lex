package api

import (
	"errors"
	"regexp"
	"slices"

	"lex/internal/screens"
	"lex/internal/store"
	"lex/internal/stream"
)

// What a TV gets of a file: as much as it can play, as it is. Players on the
// TV itself (FCast) decode most of what the TV can, and v4 ones say what that
// is and switch between the tracks inside the file.

// file is the file p.req plays, or nil when it can't be told yet. open
// reports what is wrong.
func (p *screenPlay) file() *store.File {
	p.mu.Lock()
	req := p.req
	p.mu.Unlock()
	files, err := p.s.St.ItemFiles(req.ItemID)
	if err != nil {
		return nil
	}
	if req.FileID > 0 && !slices.ContainsFunc(files, func(f *store.File) bool { return f.ID == req.FileID }) {
		extras, _ := p.s.St.ItemExtras(req.ItemID)
		files = append(files, extras...)
	}
	if i := slices.IndexFunc(files, func(f *store.File) bool { return f.ID == req.FileID }); i > 0 {
		files = files[i:]
	}
	if len(files) == 0 || files[0].Info == nil || files[0].Info.Video() == nil {
		return nil
	}
	return files[0]
}

// screenVideoKind names a kind of video that a TV plays or doesn't.
func screenVideoKind(f *store.File) string {
	v := f.Info.Video()
	k := stream.VideoKey(v)
	if v.Width > 1920 || v.Height > 1200 {
		k += "@4k"
	}
	return k
}

// takesWhole reports whether to send the TV the original file f.
func (p *screenPlay) takesWhole(f *store.File, formats screens.Formats) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dev.Kind == screens.FCast && p.audio < 0 && (f == nil || formats.PlaysVideo(f.Info.Video().Codec))
}

// burns reports whether the subtitles chosen are pictures that the TV can't
// show itself, so they have to become part of the video.
func (p *screenPlay) burns(f *store.File, conn screens.Conn) bool {
	p.mu.Lock()
	idx := p.req.Subtitle
	p.mu.Unlock()
	if f == nil || idx < 0 || !conn.Subtitles() {
		return false
	}
	subs := p.s.subtitleStreams(f)
	i := slices.IndexFunc(subs, func(t store.Stream) bool { return t.Index == idx })
	return i >= 0 && !subs[i].TextSub && !p.showsInside(subs[i], conn.Formats())
}

var errImageSubs = errors.New("these subtitles are images, which Lex can only show on this TV by converting the video, and transcoding is turned off")

// converts reports whether subtitle track t would have to become part of the
// video to be seen on the TV with cur.
func (p *screenPlay) converts(t store.Stream, cur *openedPlan, formats screens.Formats) bool {
	return !t.TextSub && (cur.plan.Method != "direct" || !p.showsInside(t, formats))
}

// unavailable are the indexes of the subtitles that can't be shown, as the
// video would have to be converted and the server doesn't do that.
func (p *screenPlay) unavailable() []int {
	out := []int{}
	p.mu.Lock()
	cur, tracks, conn := p.cur, p.tracks, p.conn
	p.mu.Unlock()
	if cur == nil || conn == nil || p.s.St.Config().EnableTranscode {
		return out
	}
	for _, t := range tracks {
		if p.converts(t, cur, conn.Formats()) {
			out = append(out, t.Index)
		}
	}
	return out
}

// dropImageSubs plays f without the image subtitles chosen for it when they
// would need a conversion that is turned off, rather than not at all.
// It reports whether it did.
func (p *screenPlay) dropImageSubs(f *store.File) bool {
	p.mu.Lock()
	idx := p.req.Subtitle
	p.mu.Unlock()
	if f == nil || idx < 0 || p.s.St.Config().EnableTranscode {
		return false
	}
	subs := p.s.subtitleStreams(f)
	i := slices.IndexFunc(subs, func(t store.Stream) bool { return t.Index == idx })
	if i < 0 || subs[i].TextSub {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.req.Subtitle = -1
	return true
}

// showsInside reports whether the TV can show this track of the file itself.
func (p *screenPlay) showsInside(t store.Stream, formats screens.Formats) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dev.Key != "" && !p.subsApart && !t.External && !t.Downloaded && formats.ShowsSubtitle(t.Codec)
}

var commentary = regexp.MustCompile(`(?i)comment|descri`)

// chooseAudio picks the audio track of f for a player on the TV: in the
// viewer's language, and among those rather one it can play than one the
// server has to convert.
func (p *screenPlay) chooseAudio(f *store.File, formats screens.Formats) {
	if f == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.req.Audio != nil {
		if a := f.Info.StreamByIndex(*p.req.Audio); a != nil && a.Type == "audio" {
			p.placeAudioLocked(f, a, formats)
			return
		}
	}
	if p.dev.Kind != screens.FCast {
		return
	}
	a := stream.PickAudio(f.Info, -1, p.req.AudioLang)
	if a == nil {
		return
	}
	if !formats.PlaysAudio(a.Codec) {
		for _, x := range f.Info.Audio() {
			if x.Language == a.Language && formats.PlaysAudio(x.Codec) && !commentary.MatchString(x.Title) {
				a = &x
				break
			}
		}
	}
	p.placeAudioLocked(f, a, formats)
}

// placeAudioLocked decides how the TV gets track a of f: inside the file, or
// in a stream with just that track (for a TV that can't play or choose it).
func (p *screenPlay) placeAudioLocked(f *store.File, a *store.Stream, formats screens.Formats) {
	d := stream.DefaultAudio(f.Info)
	p.audio, p.inside = -1, -1
	switch {
	case p.dev.Kind != screens.FCast || !formats.PlaysAudio(a.Codec):
		p.audio = a.Index
	case p.dev.Key != "" && !p.audioApart:
		if len(f.Info.Audio()) > 1 {
			p.inside = a.Index
		}
	case a.Index != d.Index:
		p.audio = a.Index
	}
}

// screenProfile is what to convert a file to for a player on the TV: what it
// says it plays, but for kinds of video it turned out not to.
func screenProfile(formats screens.Formats, limits store.ScreenLimits, without string) *stream.CastProfile {
	prof, _ := stream.CastProfileFor("uhd")
	if len(formats.Video) > 0 {
		prof.Video = nil
		for _, k := range []struct{ codec, key string }{{"h264", "h264"}, {"hevc", "hevc"}, {"hevc", "hevc10"},
			{"vp9", "vp9"}, {"vp9", "vp9_10"}, {"av1", "av1"}, {"av1", "av1_10"}} {
			if formats.PlaysVideo(k.codec) {
				prof.Video = append(prof.Video, k.key)
			}
		}
	}
	// The list doesn't say that few TVs play this.
	if limits.Plays["h264_10"] > 0 {
		prof.Video = append(prof.Video, "h264_10")
	}
	prof.Video = slices.DeleteFunc(slices.Clone(prof.Video), func(k string) bool {
		return k == without || limits.Refuses[k] > 0 || k+"@4k" == without
	})
	return &prof
}

// fileTracks lists the tracks inside f.
func fileTracks(f *store.File) (audio, subs []screens.FileTrack) {
	for _, t := range f.Info.Streams {
		switch t.Type {
		case "audio":
			audio = append(audio, screens.FileTrack{Codec: t.Codec, Title: t.Title})
		case "subtitle":
			subs = append(subs, screens.FileTrack{Codec: t.Codec, Title: t.Title})
		}
	}
	return audio, subs
}

// labelAudio has the dashboard name the audio track on the TV, which may be
// another one inside the file than the session was opened with.
func (p *screenPlay) labelAudio(cur *openedPlan) {
	if cur.plan.Method != "direct" {
		return
	}
	p.mu.Lock()
	a := cur.file.Info.StreamByIndex(p.playingAudioLocked(cur))
	p.mu.Unlock()
	if a != nil {
		p.s.Sess.SetAudio(cur.plan.SessionID, audioIn(a), stream.CopiedAudio(a))
	}
}

// followTracks takes over the audio and subtitles chosen with the TV's own
// remote, so the page shows them and the next episodes go on with them.
func (p *screenPlay) followTracks(conn screens.Conn, cur *openedPlan) {
	audio, sub := conn.Selected()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur != cur || p.reload || p.state == "starting" || p.state == "waiting" {
		return
	}
	if all := cur.file.Info.Audio(); cur.plan.Method == "direct" && audio >= 0 && audio < len(all) && all[audio].Index != p.playingAudioLocked(cur) {
		p.inside = all[audio].Index
		if all[audio].Language != "" {
			p.req.AudioLang = all[audio].Language
		}
	}
	if !cur.plan.BurnSubs && sub >= 0 {
		p.req.Subtitle = sub - 1
	}
}
