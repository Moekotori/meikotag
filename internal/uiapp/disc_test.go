package uiapp

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

const exampleSheet = `FILE "private-wave.wav" WAVE
TRACK 01 AUDIO
 TITLE "One"
 INDEX 01 00:00:00
TRACK 02 AUDIO
 TITLE "Two"
 INDEX 01 00:00:37`

func TestDiscReview(t *testing.T) {
	path := tempWave(t)
	a, tt := newTestView(t, path)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	song := a.current.Peek().record
	w := &organizer{mode: discMode, ids: []int64{song.ID}, disc: &discReview{text: exampleSheet}}
	a.c.Post(func() { a.organizer.Set(w) })
	tt.Advance(time.Second)
	if e := tt.Click("解析并校对"); e != nil {
		t.Fatal(e, tt.Texts())
	}
	eventually(t, tt, func() bool { return len(w.disc.cue.Tracks) == 2 })
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "预听本轨") {
		t.Fatal(tt.Texts())
	}
	captureTagReview(t, tt, "disc")
	if os.Getenv("MEIKOTAG_PLAYBACK_TEST") == "1" {
		if err := tt.Click("预听本轨"); err != nil {
			t.Fatal(err)
		}
		eventually(t, tt, func() bool { return tt.HasText("停止预听") })
		eventually(t, tt, func() bool { return tt.HasText("预听本轨") })
		if a.player.playing.Peek() {
			t.Fatal("preview replaced the main transport")
		}
	}
	items := []match.Candidate{{Tags: media.Tags{"TRACKNUMBER": {"1"}, "ARTIST": {"A"}, "TITLE": {"X"}}}, {Tags: media.Tags{"TRACKNUMBER": {"2"}}}}
	out, e := cueRelease(w.disc.cue, items, true)
	if e != nil || out[0].Tags.First("ARTIST") != "A" || out[0].Tags.First("TITLE") != "One" || w.disc.cue.Tracks[0].Tags.First("ARTIST") != "" {
		t.Fatal(out, e)
	}
	items[1].Millis = 12000
	if _, e = cueRelease(w.disc.cue, items, false); e == nil {
		t.Fatal("accepted length mismatch")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}

func TestDiscReviewEditions(t *testing.T) {
	v, err := parseDisc(exampleSheet, media.Record{Summary: media.Summary{Path: "cue.wav", Millis: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	v.corrections[0] = media.Tags{"ARTIST": {"Edit"}, "TITLE": nil}
	for _, id := range []string{"first", "second"} {
		items := []match.Candidate{
			{Tags: media.Tags{"TRACKNUMBER": {"1"}, "MUSICBRAINZ_ALBUMID": {id}, "ARTIST": {"A"}, "WORK": {"Suite", "Song"}}, Works: []media.Tags{{"WORK": {"Suite"}, "MOVEMENT": {"I"}, "MUSICBRAINZ_MOVEMENTID": {"id1"}}, {"WORK": {"Song"}, "MOVEMENT": {"II"}, "MUSICBRAINZ_MOVEMENTID": {"id2"}}}},
			{Tags: media.Tags{"TRACKNUMBER": {"2"}, "MUSICBRAINZ_ALBUMID": {id}}},
		}
		out, e := cueRelease(v.original, items, true)
		if e != nil {
			t.Fatal(e)
		}
		v.applyCueRelease(match.Album{ID: id}, items, out)
		row := v.cue.Tracks[0].Tags
		if row.First("MUSICBRAINZ_ALBUMID") != id || row.First("ARTIST") != "Edit" || row.First("TITLE") != "" || v.original.Tracks[0].Tags.First("TITLE") != "One" {
			t.Fatal(row)
		}
		v.setCueWork(0, 2)
		if row.First("MOVEMENT") != "II" || row.First("MUSICBRAINZ_MOVEMENTID") != "id2" || row.First("WORK") != "Song" {
			t.Fatal(row)
		}
		v.setCueWork(0, -1)
		if len(row["WORK"]) != 2 || row.First("MOVEMENT") != "" || row.First("MUSICBRAINZ_MOVEMENTID") != "" {
			t.Fatal(row)
		}
	}
}

func TestSplitAudioCopies(t *testing.T) {
	exe := os.Getenv("ECHO_GPUI_FFMPEG")
	if exe == "" {
		t.Skip("set ECHO_GPUI_FFMPEG for decoder integration")
	}
	for _, path := range []string{tempWave(t), os.Getenv("MEIKOTAG_TEST_SPLIT")} {
		if path == "" {
			continue
		}
		data, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		r, e := media.Read(path)
		if e != nil {
			t.Fatal(e)
		}
		v, e := parseDisc(exampleSheet, r)
		if e != nil {
			t.Fatal(e)
		}
		dir := t.TempDir()
		list, err := v.cue.SplitFiles(true)
		if err != nil {
			t.Fatal(err)
		}
		orphan := media.TagPath(filepath.Join(t.TempDir(), list[0].Filename))
		if err = os.WriteFile(orphan, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		if n, err := exportCue(t.Context(), &v, filepath.Dir(orphan), true); n != 0 || err == nil {
			t.Fatal("ignored orphan sidecar")
		}
		if data, err := os.ReadFile(orphan); err != nil || string(data) != "existing" {
			t.Fatal("sidecar changed", err)
		}
		if n, e := exportCue(t.Context(), &v, dir, true); n != 2 || e != nil {
			t.Fatal(n, e)
		}
		pcm := func(file string) []byte {
			cmd := exec.CommandContext(t.Context(), exe, "-nostdin", "-v", "error", "-i", file, "-map", "0:a:0", "-f", "s32le", "-")
			buf, e := cmd.Output()
			if e != nil || len(buf) == 0 {
				t.Fatal(e)
			}
			return buf
		}
		var joined []byte
		files, _ := v.cue.SplitFiles(true)
		for i, f := range files {
			dest := filepath.Join(dir, f.Filename)
			part, e := media.Read(dest)
			if e != nil || part.Title != v.cue.Tracks[i].Tags.First("TITLE") || part.Tags.First("TRACKTOTAL") != "2" {
				t.Fatal(part, e)
			}
			joined = append(joined, pcm(dest)...)
		}
		if !bytes.Equal(pcm(path), joined) {
			t.Fatal("PCM differs")
		}
		if n, e := exportCue(t.Context(), &v, dir, true); e == nil || n != 0 {
			t.Fatal("overwrote destination")
		}
		if after, e := os.ReadFile(path); e != nil || !bytes.Equal(after, data) {
			t.Fatal("source modified", e)
		}
		t.Log(filepath.Ext(path), r.Rate, r.Bits, r.Millis, len(joined))
	}
}
