package uiapp

import (
	"os"
	"strings"
	"testing"
	"time"

	"meikotag/internal/match"
	"meikotag/internal/media"
)

func TestOfflineBatch(t *testing.T) {
	file := tempWave(t)
	base := strings.TrimSuffix(file, ".wav")
	for ext, text := range map[string]string{"lrc": "[00:00.200]風", "tlrc": "[00:00.200]风", "rlrc": "[00:00.200]kaze"} {
		if err := os.WriteFile(base+"."+ext, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	a.c.Post(func() { a.batchMatch(match.All) })
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click("同名歌词"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认写入"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return a.report.Peek() != nil && !a.writing.Peek() })
	if r := a.report.Peek(); r.Written != 1 || r.Failed != 0 {
		t.Fatal(r)
	}
	r, err := media.Read(file)
	if err != nil || len(r.Tags.LyricsKeys()) != 3 || r.Tags.First("LYRICS:ROMANIZATION") != "[00:00.200]kaze" {
		t.Fatal(r.Tags, err)
	}
	if _, err = companionTracks(t.Context(), []string{base + ".lrc", base + ".lrc"}); err == nil {
		t.Fatal("duplicate")
	}
	if _, err = os.Stat(base + ".lrc"); err != nil {
		t.Fatal(err)
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Errorf("untracked: %.420s", issues)
	}
}

func TestRecheckIndex(t *testing.T) {
	f1, f2 := tempWave(t), tempWave(t)
	a, _ := newTestView(t)
	entries := []media.Summary{{Path: f1, Format: "WAV", Stamp: media.Stamp{Modified: -222}, HasCover: true}, {Path: f2, Format: "WAV", Stamp: media.Stamp{Modified: -222}, HasLyrics: true}}
	if err := a.db.Put(entries); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	p, err := a.db.Recheck(ctx, []int64{entries[0].ID}, nil)
	if err != nil || p.Stored != 1 {
		t.Fatal(p, err)
	}
	counts, pending, err := a.db.Statistics(ctx)
	if err != nil || !pending || counts.Cover != 2 || counts.Lyrics != 1 {
		t.Fatal(counts, pending, err)
	}
	p, err = a.db.Recheck(ctx, []int64{entries[1].ID, entries[0].ID}, nil)
	if err != nil || p.Stored != 1 || p.Skipped != 1 {
		t.Fatal(p, err)
	}
	counts, pending, err = a.db.Statistics(ctx)
	if err != nil || pending || counts.Lyrics != 2 {
		t.Fatal(counts, pending, err)
	}
}
