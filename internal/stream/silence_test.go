package stream

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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
		{"with burned-in subtitles", Params{Audio: 1, Burn: 3, Height: 360, Silence: true}, []string{"-map 2:0 -c:a aac ", " -shortest "}},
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

// The hardware encoder's two stages, with libx264 for the first: past the
// end of the audio the MPEG-TS between them has none to identify, for a
// complete file too, whether the audio is copied or converted.
func TestHardwareEncodeSilence(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not installed")
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "a.mkv")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=20", "-f", "lavfi", "-i", "sine=d=4:sample_rate=48000",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-c:a", "eac3", path).CombinedOutput(); err != nil {
		t.Fatalf("make fixture: %v %s", err, out)
	}
	cfg := store.DefaultConfig()
	cfg.VideoEncoder = "h264_v4l2m2m"
	run := func(t *testing.T, codec string, p Params) (mp4 []byte, stderr string) {
		t.Helper()
		f := file(path, store.Stream{Index: 0, Codec: "h264", Width: 320, Height: 180, FrameRate: 24}, store.Stream{Index: 1, Codec: codec, Channels: 1, SampleRate: 48000})
		p.Audio, p.Burn, p.Start, p.Height, p.Bitrate = 1, -1, 10, 180, 500
		cmd, err := BuildArgs(cfg, FFInfo{}, f, p)
		if err != nil {
			t.Fatal(err)
		}
		for i, a := range cmd.Args {
			switch a {
			case "h264_v4l2m2m":
				cmd.Args[i] = "libx264"
			case "-num_capture_buffers": // libx264 has no such option
				cmd.Args[i], cmd.Args[i+1] = "-preset", "ultrafast"
			}
		}
		j, err := StartJob("ffmpeg", cmd, p, 0)
		if err != nil {
			t.Fatal(err)
		}
		mp4, _ = io.ReadAll(j.Stdout)
		<-j.Done()
		return mp4, j.StderrTail()
	}
	for _, copied := range []bool{true, false} {
		if mp4, stderr := run(t, "eac3", Params{AudioCopy: copied}); len(mp4) > 0 || !NoAudioFound(stderr) {
			t.Errorf("audio copied %v: %d bytes, not recognised as missing audio: %s", copied, len(mp4), stderr)
		}
	}
	for codec, encoder := range silenceEncoders {
		mp4, stderr := run(t, codec, Params{AudioCopy: true, Silence: true})
		out := filepath.Join(dir, codec+".mp4")
		os.WriteFile(out, mp4, 0o600)
		info, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name:packet=stream_index,pts_time", "-of", "compact", out).Output()
		last := map[string]float64{}
		for _, l := range strings.Split(string(info), "\n") {
			if rest, ok := strings.CutPrefix(l, "packet|stream_index="); ok {
				i, at, _ := strings.Cut(rest, "|pts_time=")
				if v, _ := strconv.ParseFloat(at, 64); v > last[i] {
					last[i] = v
				}
			}
		}
		// The silence lasts as long as the picture.
		if err != nil || !strings.Contains(string(info), "codec_name="+codec) || last["0"] < 19.5 || last["1"] < 19 || last["1"] > 20.5 {
			t.Errorf("%s (%s): %v, last packets %v, %s", codec, encoder, err, last, stderr)
		}
	}
}
