package uiapp

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func newTestView(t *testing.T, paths ...string) (*App, *ui.Tester) {
	t.Helper()
	db, err := library.Open(filepath.Join(t.TempDir(), "test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(db, paths)
	tt := ui.NewTester(app.View, 1490, 948)
	t.Cleanup(func() { tt.Close(); db.Close() })
	return app, tt
}
func tempWave(t *testing.T) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "private-wave.wav")
	b := append([]byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x80\x3e\x00\x00"), make([]byte, 16000)...)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	if err := os.WriteFile(name, b, 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestPreferencesPersistOnClose(t *testing.T) {
	app, tt := newTestView(t)
	eventually(t, tt, func() bool { return !app.loading.Peek() })
	tt.Resize(990, 640)
	if err := tt.Click("偏好设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("减少动态效果"); err != nil {
		t.Fatal(err)
	}
	if !app.c.Preferences().ReduceMotion {
		t.Fatal("motion preference did not reach the native view")
	}
	if supportsPinyin {
		if err := tt.Click("中文输入优先使用微软拼音"); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		if err := tt.Click("默认只勾选空字段"); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	if app.page.Peek() != workspacePage {
		t.Fatal("settings still open")
	}
	app.shutdown()
	other := New(app.db, nil)
	defer other.shutdown()
	if other.emptyOnly.Peek() || other.pinyin.Peek() != supportsPinyin || !other.backup.Peek() || !other.reduceMotion.Peek() {
		t.Fatal("preferences lost at shutdown")
	}
}

func TestEditSaveAndReopen(t *testing.T) {
	file := tempWave(t)
	app, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return app.current.Peek() != nil && !app.scanning.Peek() && !app.querying.Peek() })
	if !tt.HasText("private-wave") {
		t.Fatal("opening row missing")
	}
	if err := tt.Focus("编辑曲名"); err != nil {
		t.Fatal(err)
	}
	tt.Type("潮 声")
	if app.current.Peek().track().Title != "潮 声" || app.dirty.PeekLen() != 1 {
		t.Fatalf("edit title: %+v", app.current.Peek().patch)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("潮汐")
	if app.current.Peek().track().Title != "潮汐" || app.selectAll.Peek() {
		t.Fatal("Ctrl+A escaped text field")
	}
	if err := tt.Click("歌词"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Focus("歌词文本"); err != nil {
		t.Fatal(err)
	}
	tt.Type("[00:01.250]潮汐")
	if err := tt.Click("+100 ms"); err != nil {
		t.Fatal(err)
	}
	if got := app.current.Peek().values("LYRICS"); len(got) == 0 || got[0] != "[00:01.350]潮汐" {
		t.Fatalf("shift: %q", got)
	}
	if err := tt.Click("偏移…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.Focused("偏移毫秒数") {
		t.Fatal("offset dialog should accept a signed value directly")
	}
	tt.Type("-123")
	if !tt.HasText("歌词提前 123 毫秒") {
		t.Fatal("missing shift direction")
	}
	if err := tt.Click("应用到草稿"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("保存当前歌曲"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool {
		return !app.writing.Peek() && app.current.Peek() != nil && app.dirty.PeekLen() == 0 && app.current.Peek().receipt.Backup != ""
	})
	r, err := media.Read(file)
	if err != nil || r.Title != "潮汐" || r.Tags.First("LYRICS") != "[00:01.227]潮汐" {
		t.Fatal(r.Title, r.Tags, err)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("汐")
	eventually(t, tt, func() bool { return app.search.Peek() == "汐" && !app.querying.Peek() && app.ids.Peek().Len() == 1 })
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Errorf("untracked: %.420s", issues)
	}
}

func TestSingleDropSelectsFileAndRestoresDraft(t *testing.T) {
	one, two := tempWave(t), tempWave(t)
	a, tt := newTestView(t, one)
	await := func(path string) {
		t.Helper()
		eventually(t, tt, func() bool {
			e := a.current.Peek()
			return !a.scanning.Peek() && !a.querying.Peek() && e != nil && e.record.Path == path
		})
	}
	await(one)
	if err := tt.Focus("编辑曲名"); err != nil {
		t.Fatal(err)
	}
	tt.Type("未保存的曲名")
	a.c.Post(func() { a.importPaths([]string{two}) })
	await(two)
	if a.dirty.PeekLen() != 1 || a.current.Peek().track().Title != "" {
		t.Fatal("wrong draft on second file")
	}
	a.c.Post(func() { a.importPaths([]string{one}) })
	await(one)
	if a.current.Peek().track().Title != "未保存的曲名" || a.ids.Peek().Len() != 2 {
		t.Fatal("reopening a skipped file lost its draft")
	}
}

func TestSingleFileAndDirectoryImport(t *testing.T) {
	file := tempWave(t)
	dir := filepath.Dir(file)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"second.wav", ".meikotag-save.wav", ".echo-tags-edit.wav"} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	db, err := library.Open(filepath.Join(t.TempDir(), "album.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, rec, err := db.OpenForEdit(t.Context(), []string{dir}, nil)
	if err != nil || rec != nil || p.Stored != 2 || p.Failed != 0 {
		t.Fatal("first directory scan", p, err)
	}
	p, err = db.Scan(t.Context(), []string{dir}, nil)
	if err != nil || p.Skipped != 2 || p.Stored != 0 {
		t.Fatal("unchanged scan", p, err)
	}
	p, rec, err = db.OpenForEdit(t.Context(), []string{file}, nil)
	if err != nil || p.Skipped != 1 || rec == nil || rec.ID == 0 || rec.Path != file {
		t.Fatal("open indexed song", p, err)
	}
	selected := tempWave(t)
	app := New(db, []string{selected})
	tt := ui.NewTester(app.View, 1200, 780)
	defer tt.Close()
	eventually(t, tt, func() bool {
		return !app.loading.Peek() && !app.scanning.Peek() && app.current.Peek() != nil
	})
	if app.current.Peek().record.Path != selected || app.ids.Peek().Len() != 3 || app.loader.cached != nil || app.querySeq != 1 {
		t.Fatal("initial query loaded an unrelated song or retained artwork")
	}
}

func TestLargeVirtualList(t *testing.T) {
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return !a.loading.Peek() })
	ids := library.IDRange(1, 1_000_000, true)
	tracks := []media.Summary{{Path: filepath.Join(t.TempDir(), "end.flac"), Title: "Last row", Artist: "Memory", Format: "FLAC"}}
	if err := a.db.Put(tracks); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	a.c.Post(func() { a.ids.Set(ids); a.counts.Set(library.Counts{All: ids.Len()}) })
	tt.Frame()
	tt.Frame()
	if a.list == nil {
		t.Fatal("no list")
	}
	a.c.Post(func() { a.list.ScrollToEnd() })
	eventually(t, tt, func() bool { return tt.HasText("Last row") })
	if len(a.pages) > 4 {
		t.Fatalf("read %d pages", len(a.pages))
	}
	t.Logf("1M IDs including first layout and jump to end in %v, %d pages", time.Since(start), len(a.pages))
	start = time.Now()
	a.checked.setInterval(ids, 1, 999999, true)
	t.Logf("Shift range %d IDs in %v, %d blocks", a.checked.PeekLen(), time.Since(start), len(a.checked.blocks))
	if a.checked.PeekLen() != 999998 || a.checked.PeekHas(1) || !a.checked.PeekHas(999999) || a.checked.PeekHas(1000000) || len(a.checked.blocks) > 245 {
		t.Fatal("shift range")
	}
	a.checked.setInterval(ids, 2, 999998, false)
	if keys := a.checked.PeekKeys(); len(keys) != 2 || keys[0] != 2 || keys[1] != 999999 {
		t.Fatal(keys)
	}
	a.clearChecks()
}

func previewMatch(a *App, scope string) *matchPanel {
	e := a.current.Peek()
	q := match.FromTrack(e.track())
	q.Title = "海岸線"
	q.Album = "八月の水平線"
	q.Artist = "青いフィルム"
	q.Millis = 226000
	q.FromName = false
	data := []match.Candidate{
		{Source: match.NetEase, ID: "a", Query: q, Tags: media.Tags{"TITLE": {q.Title}, "ALBUM": {q.Album}, "ARTIST": {q.Artist}, "DATE": {"2026-08-20"}, "LABEL": {"Blue Coast Records"}, "TRACKNUMBER": {"1"}, "GENRE": {"Indie Pop"}}, Lyrics: "[00:01.100]蓝色的列车，驶过午后的海\n[00:08.220]玻璃映出白云，也映出你的笑", Translation: "[00:01.100]青い電車が午後の海を走る"},
		{Source: match.LRCLib, ID: "b", Query: match.Query{Title: q.Title, Artist: q.Artist, Album: q.Album, Millis: 227201}},
		{Source: match.MusicBrainz, ID: "c", Query: match.Query{Title: q.Title, Artist: q.Artist, Album: "Summer Session", Millis: 229400}},
		{Source: match.ITunes, ID: "d", Query: match.Query{Title: "海岸線 (Live)", Artist: q.Artist, Album: "LIVE", Millis: 236600}},
	}
	match.Rank(q, data)
	d := &match.Resolved{Candidate: data[0], Cover: e.record.Cover}
	p := &matchPanel{editor: e, scope: ui.NewSignal(scope), title: ui.NewSignal(q.Title), artist: ui.NewSignal(q.Artist), result: ui.NewSignal(&match.Result{List: data, Total: 4, Finished: 4}), detail: ui.NewSignal(d), reason: ui.NewSignal(""), selected: ui.NewSignal(candidateKey(data[0])), chosen: ui.NewSet[string](), query: q, image: e.cover.Peek()}
	a.selectDefaults(p)
	a.popMatch.Set(p)
	return p
}

func TestMatchSelectAllFields(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	var p *matchPanel
	a.c.Post(func() {
		a.mode.Set(advancedMode)
		p = previewMatch(a, match.All)
		p.clearPicks()
		p.detail.Peek().Cover = Logo()
		p.automatic = true
		other := &match.Resolved{Candidate: match.Candidate{Source: match.ITunes, ID: "other"}}
		p.chooseField(other, media.Patch{Tags: media.Tags{"DISCNUMBER": {"2"}}}, "DISCNUMBER", true)
	})
	tt.Advance(time.Second)
	clickControl(t, tt, "全选字段")
	d := p.detail.Peek()
	want := d.ForTrack(match.All, p.track(), false)
	if !tt.Checked("全选字段") || !p.combined().ChangeCover || p.chosen.PeekLen() != len(want.Tags)+2 {
		t.Fatal("incomplete selection", p.chosen.PeekKeys())
	}
	clickControl(t, tt, "应用 曲名")
	if tt.Checked("全选字段") || p.using(d, "TITLE") {
		t.Fatal("header did not follow the row")
	}
	clickControl(t, tt, "全选字段")
	if !p.using(d, "TITLE") || !tt.Checked("全选字段") {
		t.Fatal("partial selection should become complete")
	}
	clickControl(t, tt, "全选字段")
	if p.chosen.PeekLen() != 1 || p.combined().Tags.First("DISCNUMBER") != "2" {
		t.Fatal("clearing the candidate affected another source", p.chosen.PeekKeys())
	}
	if !p.manual || p.automatic || a.dirty.PeekLen() != 0 {
		t.Fatal("selecting fields should wait for manual confirmation")
	}
}

func TestLyricsOnly(t *testing.T) {
	file := tempWave(t)
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	a.c.Post(func() { previewMatch(a, match.OnlyLyrics) })
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("100%") {
		t.Fatal("missing confidence")
	}
	area, ok := tt.Find("应用 歌词")
	if !ok || area.W < 65 {
		t.Fatal("check target should include the text label", area)
	}
	tt.ClickAt(ui.Point{X: area.X + 35, Y: area.Y + area.H/2})
	tt.Frame()
	if !tt.HasText("应用所选  ·  1 项") {
		t.Fatal("clicking a field label must toggle only that field")
	}
	clickControl(t, tt, "应用 歌词")
	if err := tt.Click("应用所选  ·  2 项"); err != nil {
		t.Fatal(err)
	}
	got := a.current.Peek().track()
	if got.Title != "" || !got.HasLyrics || got.HasCover || got.Tags.First("LYRICS:TRANSLATION") == "" || a.tab.Peek() != "lyrics" {
		t.Fatal(got.Tags)
	}
	if r, err := media.Read(file); err != nil || r.HasLyrics {
		t.Fatal("unexpected write before Save")
	}
}
