package uiapp

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func TestRhythmImport(t *testing.T) {
	root := t.TempDir()
	wav, err := os.ReadFile(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	regular := write("Songs/osu! OST/osu!.wav", wav)
	game := write("OsU!/Songs/Pack/audio.wav", wav)
	nested := write("Custom/Audio/music.wav", wav)
	write("Custom/expert.SSC", nil)
	write("Large/a.wav", wav)
	for i := range 260 {
		write(fmt.Sprintf("Large/b%03d.txt", i), nil)
	}
	write("Large/z.BmSoN", nil)
	db, err := library.Open(filepath.Join(t.TempDir(), "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := db.Scan(t.Context(), []string{root}, nil)
	if err != nil || p.Stored != 1 || p.Blocked != 3 || p.Failed != 0 {
		t.Fatal(p, err)
	}
	if r, err := db.Track(p.FirstID); err != nil || r.Path != regular {
		t.Fatal(r, err)
	}
	for _, paths := range [][]string{{game}, {nested}, {filepath.Dir(nested)}, {game, nested}} {
		p, r, err := db.OpenForEdit(t.Context(), paths, nil)
		if err != nil || r != nil || p.Blocked != len(paths) || p.FirstID != 0 || p.Stored != 0 {
			t.Fatal(paths, p, err)
		}
	}
}

func TestRhythmSingleLookup(t *testing.T) {
	path := tempWave(t)
	a, tt := newTestView(t, path)
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "chart.qua"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.startMatch(match.All)
	eventually(t, tt, func() bool { return a.popMatch.Peek() == nil && tt.HasText(media.ErrRhythmGame.Error()) })
	if a.dirty.PeekLen() != 0 {
		t.Fatal("created a game draft")
	}
}

func TestRhythmCompletion(t *testing.T) {
	game, regular := tempWave(t), tempWave(t)
	a, tt := newTestView(t, game, regular)
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && a.ids.Peek().Len() == 2 })
	ids := a.ids.Peek().All()
	if first, _ := a.db.Track(ids[0]); first.Path != game {
		ids = []int64{ids[1], ids[0]}
	}
	// Simulate an old index, including a valid sidecar that would be embedded.
	for _, path := range []string{game, regular} {
		if err := os.WriteFile(strings.TrimSuffix(path, ".wav")+".lrc", []byte("[00:01.00]lyrics"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(game), "hard.OSU"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(game)
	if err != nil {
		t.Fatal(err)
	}
	track, err := a.db.Track(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	work := job{batchPanel: batchPanel{scope: match.OnlyLyrics, targets: sliceSet(ids)}, backup: true}
	for _, source := range []string{webSource, echoSource, fileSource} {
		work.source = source
		note, wrote, err := a.process(t.Context(), track, work)
		if err != nil || wrote || !strings.Contains(note, "音游") {
			t.Fatal(source, note, wrote, err)
		}
	}
	plan, err := a.makePlan(t.Context(), planOptions{mode: "批量补全", ids: ids, batch: &work})
	if err != nil || plan.rows[0].ready() || !strings.Contains(plan.rows[0].problem, "音游") || !plan.rows[1].selected {
		t.Fatal(plan, err)
	}
	a.runJob(work)
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.report.Peek() != nil })
	if r := a.report.Peek(); r.Written != 1 || r.Skipped != 1 || r.Failed != 0 {
		t.Fatal(r)
	}
	if after, err := os.ReadFile(game); err != nil || !bytes.Equal(before, after) {
		t.Fatal("game file changed", err)
	}
	if _, ok := a.db.Receipt(game); ok {
		t.Fatal("unexpected backup")
	}
	if r, err := media.Read(regular); err != nil || !r.HasLyrics {
		t.Fatal("ordinary track skipped", err)
	}
}
