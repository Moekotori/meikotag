package uiapp

import (
	"bytes"
	"context"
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
	for _, paths := range [][]string{{filepath.Dir(nested)}, {game, nested}} {
		p, r, err := db.OpenForEdit(t.Context(), paths, nil)
		if err != nil || r != nil || p.Blocked != len(paths) || p.FirstID != 0 || p.Stored != 0 {
			t.Fatal(paths, p, err)
		}
	}
	for _, path := range []string{game, nested} {
		p, r, err := db.OpenForEdit(t.Context(), []string{path}, nil)
		if err != nil || !p.ManualRhythm || r == nil || r.ID == 0 || r.Path != path {
			t.Fatal(p, err)
		}
		visible, err := db.Query(t.Context(), library.Query{RevealRhythm: r.ID})
		if err != nil || visible.Counts.All != 2 || visible.IDs.Len() != 2 || visible.IDs.Index(r.ID) < 0 {
			t.Fatal(visible, err)
		}
	}
	for _, q := range []library.Query{{}, {Filter: "lyrics"}, {Sort: "title"}, {Text: "music"}} {
		res, err := db.Query(t.Context(), q)
		if err != nil || res.Counts.All != 1 || res.Counts.Lyrics != 1 || res.IDs.Len() > 1 || res.IDs.Len() > 0 && res.IDs.At(0) != p.FirstID {
			t.Fatal(q, res, err)
		}
	}
}

type rhythmClient struct{ onlineClient }

func (rhythmClient) SearchWith(_ context.Context, _ match.Query, scope string, _ match.Options, _ *match.Result, receive func(match.Result)) match.Result {
	if scope != match.OnlyLyrics {
		return match.Result{}
	}
	r := match.Result{Finished: 1, Total: 1, List: []match.Candidate{{Source: match.NetEase, ID: "1", Tags: media.Tags{"TITLE": {"unwanted"}}, Lyrics: "[00:01.00]lyrics"}}}
	receive(r)
	return r
}

func (rhythmClient) ResolveWith(_ context.Context, c match.Candidate, scope string, _ match.Options) match.Resolved {
	if scope != match.OnlyLyrics {
		return match.Resolved{}
	}
	return match.Resolved{Candidate: c, Cover: []byte("unwanted")}
}

func TestRhythmManualLyrics(t *testing.T) {
	path := tempWave(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "hard.osu"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && tt.HasText("重新隐藏") })
	a.online = rhythmClient{}
	a.startMatch(match.OnlyCover)
	eventually(t, tt, func() bool { return tt.HasText("应用 歌词") })
	if !tt.HasText("应用所选  ·  0 项") || a.dirty.PeekLen() != 0 {
		t.Fatal("unscored lyrics must await confirmation")
	}
	if !tt.HasText("仅歌词") || tt.HasText("仅封面") || a.tab.Peek() != "lyrics" {
		t.Fatal("unexpected scope", tt.Texts())
	}
	clickControl(t, tt, "应用 歌词")
	if err := tt.Click("应用所选  ·  1 项"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return a.current.Peek().patch.Tags.First("LYRICS") != "" })
	a.save()
	eventually(t, tt, func() bool {
		return !a.writing.Peek() && !a.querying.Peek() && a.current.Peek() != nil && a.current.Peek().record.HasLyrics
	})
	if r, err := media.Read(path); err != nil || r.Title != "" || r.HasCover || !r.HasLyrics {
		t.Fatal(r.Summary, err)
	}
	if err := tt.Click("重新隐藏"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return a.ids.Peek().Len() == 0 && a.current.Peek() == nil })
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

func TestRhythmSwitchAway(t *testing.T) {
	game, regular := tempWave(t), tempWave(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(game), "song.sm"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, regular)
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	id := a.active.Peek()
	a.importPaths([]string{game})
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().lyricsOnly && a.ids.Peek().Len() == 2 })
	a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"LYRICS": {"[00:01.00]lyrics"}}})
	if a.counts.Peek().Lyrics != 1 || a.dirty.PeekLen() != 1 {
		t.Fatal("manual track should contribute to counts", a.counts.Peek())
	}
	a.active.Set(id)
	eventually(t, tt, func() bool {
		return a.ids.Peek().Len() == 1 && a.current.Peek() != nil && a.current.Peek().record.Path == regular && !a.current.Peek().lyricsOnly
	})
	if a.counts.Peek().Lyrics != 1 || len(a.hiddenDrafts) != 1 || a.dirty.PeekLen() != 1 {
		t.Fatal("hidden draft changed visible counts or was discarded", a.counts.Peek())
	}
	a.importPaths([]string{game})
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().lyricsOnly && a.ids.Peek().Len() == 2 })
	if a.counts.Peek().Lyrics != 1 || len(a.hiddenDrafts) != 0 || a.current.Peek().patch.Tags.First("LYRICS") == "" {
		t.Fatal("manual track draft not restored", a.counts.Peek())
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
