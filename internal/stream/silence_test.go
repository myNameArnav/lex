package stream

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"lex/internal/store"
)

func TestReadHeadFindsIncompleteMoov(t *testing.T) {
	ftyp := "\x00\x00\x00\x10ftypiso5\x00\x00\x02\x00"
	for _, tc := range []struct {
		name, in   string
		incomplete bool
		err        error
	}{
		{"complete", ftyp + "\x00\x00\x00\x0cmoov1234", false, nil},
		{"without a size", ftyp + "\x00\x00\x00\x00moov1234", true, nil},
		{"another box", ftyp + "\x00\x00\x00\x00free1234", false, nil},
		{"huge ftyp", "\xff\xff\xff\xffftypiso5", false, nil},
		{"cut short", ftyp + "\x00\x00", false, io.ErrUnexpectedEOF},
		{"empty", "", false, io.EOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A pipe can hand over a byte at a time.
			buf := make([]byte, 64)
			r := iotest.OneByteReader(strings.NewReader(tc.in))
			n, incomplete, err := ReadHead(r, buf)
			if incomplete != tc.incomplete || !errors.Is(err, tc.err) {
				t.Fatalf("incomplete %v, err %v; want %v, %v", incomplete, err, tc.incomplete, tc.err)
			}
			rest, _ := io.ReadAll(r)
			if got := append(buf[:n:n], rest...); !bytes.Equal(got, []byte(tc.in)) {
				t.Fatalf("lost bytes: %q", got)
			}
		})
	}
}

// Silence stands in for the track in the codec the player was promised,
// from the seek point on the file's own clock, and only when asked for.
func TestSilenceReplacesTheAudioTrack(t *testing.T) {
	f := file("/m/a.mkv", store.Stream{Index: 0, Codec: "h264", Width: 640, Height: 360, FrameRate: 24},
		store.Stream{Index: 1, Codec: "eac3", Channels: 6, SampleRate: 48000},
		store.Stream{Index: 2, Codec: "mp3", Channels: 2, SampleRate: 48000})
	f.Info.StartTime = 100
	args := func(p Params) string {
		t.Helper()
		p.Start = 38
		cmd, err := BuildArgs(store.DefaultConfig(), FFInfo{}, f, p)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(cmd.Args, " ")
	}
	for _, tc := range []struct {
		name string
		p    Params
		want []string
	}{
		{"copy", Params{VideoCopy: true, AudioCopy: true, Audio: 1, Burn: -1, Silence: true}, []string{"-itsoffset 138.000 ", "-map 1:0 -c:a eac3 "}},
		{"encode", Params{VideoCopy: true, Audio: 1, Burn: -1, Silence: true}, []string{"-map 1:0 -c:a aac "}},
		{"with burned-in subtitles", Params{Audio: 1, Burn: 3, Height: 360, Silence: true}, []string{"-map 2:0 -c:a aac "}},
		{"no encoder", Params{VideoCopy: true, AudioCopy: true, Audio: 2, Burn: -1, Silence: true}, []string{"-map 0:2 -c:a copy "}},
		{"not asked for", Params{VideoCopy: true, AudioCopy: true, Audio: 1, Burn: -1}, []string{"-map 0:1 -c:a copy "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := args(tc.p)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in %s", want, got)
				}
			}
			silent := slices.ContainsFunc(tc.want, func(w string) bool { return strings.Contains(w, ":0 ") })
			if strings.Contains(got, "anullsrc") != silent {
				t.Errorf("silence %v in %s", !silent, got)
			}
		})
	}
}
