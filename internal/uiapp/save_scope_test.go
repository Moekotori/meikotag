package uiapp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func droppedSongs(t *testing.T) (*App, *ui.Tester, []string) {
	t.Helper()
	dir := t.TempDir()
	wave, err := os.ReadFile(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, name := range []string{"10 - 青空 - 潮汐.wav", "2 - 青空 - 山谷.wav", "3 - 青空 - 归途.wav"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, wave, 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	a, tt := newTestView(t)
	tt.SetSystemMenus(false)
	tt.SetTitleBar(ui.TitleBar{Height: 43, Right: 138})
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return !a.loading.Peek() && tt.HasText("选择音乐文件") })
	if !tt.DropFiles(ui.Point{X: 130, Y: 190}, paths...) {
		t.Fatal("drop rejected")
	}
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && a.ids.Peek().Len() == len(paths) && !a.scanning.Peek() && !a.querying.Peek()
	})
	for i, path := range paths {
		track, err := a.db.Track(a.ids.Peek().At(i))
		if err != nil {
			t.Fatal(err)
		}
		if path != track.Path {
			t.Fatal("drop order", i, path, track.Path)
		}
	}
	if a.current.Peek().record.Path != paths[0] {
		t.Fatal("wrong initial editor")
	}
	tt.Advance(time.Second)
	return a, tt, paths
}

func TestNaturalFileOrder(t *testing.T) {
	a, tt, _ := droppedSongs(t)
	defer a.shutdown()
	ids := a.ids.Peek().All()
	clickControl(t, tt, "排序")
	tt.Advance(time.Second)
	clickControl(t, tt, "文件名（自然顺序）")
	eventually(t, tt, func() bool { return a.sort.Peek() == "field/@FILE" && !a.querying.Peek() })
	if !slices.Equal(a.ids.Peek().All(), []int64{ids[1], ids[2], ids[0]}) || a.active.Peek() != ids[0] {
		t.Fatal("natural sort or active song", a.ids.Peek().All(), a.active.Peek())
	}
	if compareFileNames("碟2-003", "碟02-3") != 0 || compareFileNames("碟2-009", "碟2-10") >= 0 ||
		compareFileNames("100000000000000000000", "99999999999999999999") <= 0 {
		t.Fatal("digit runs should compare by magnitude")
	}
}

func TestReviewSaveRemaining(t *testing.T) {
	a, tt, paths := droppedSongs(t)
	defer a.shutdown()
	clickControl(t, tt, "一键填入")
	clickControl(t, tt, "查看更改")
	tt.Advance(time.Second)
	clickControl(t, tt, "还原 曲名")
	clickControl(t, tt, "还原并保存其余 1 项")
	eventually(t, tt, func() bool { return !a.writing.Peek() && !a.querying.Peek() && a.current.Peek() != nil })
	r, err := media.Read(paths[0])
	_, backup := a.db.Receipt(paths[0])
	if err != nil || r.Title != "" || r.Artist != "青空" || !backup || a.dirty.PeekLen() != 0 {
		t.Fatal("unexpected single-track save", r.Tags, backup, err)
	}
}

func TestCompactEditorActions(t *testing.T) {
	a, tt, _ := droppedSongs(t)
	defer a.shutdown()
	visible := func(label string, bottom float32) {
		t.Helper()
		if box, ok := tt.Find(label); !ok || box.Y+box.H > bottom || box.H <= 0 {
			t.Fatal(label, box)
		}
	}
	visible("添加歌词", 640-69)
	visible("切换到进阶", 640-69)
	clickControl(t, tt, "封面")
	tt.Resize(940, 580)
	tt.Advance(time.Second)
	for _, name := range []string{"选择图片", "导出", "移除", "调整图片", "管理多图"} {
		visible(name, 580-69)
	}
}

func previewAlbumEdit(t *testing.T, a *App, tt *ui.Tester, artist bool) {
	t.Helper()
	tt.Key(ui.Cmd, ui.KeyA)
	clickControl(t, tt, "批量编辑")
	tt.Advance(time.Second)
	if err := tt.Focus("批量专辑"); err != nil {
		t.Fatal(err)
	}
	tt.Type("潮间带")
	if artist {
		if err := tt.Focus("批量艺术家"); err != nil {
			t.Fatal(err)
		}
		tt.Type("青空")
	}
	clickControl(t, tt, "预览差异")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	tt.Advance(time.Second)
}

func TestSaveScopes(t *testing.T) {
	a, tt, paths := droppedSongs(t)
	defer a.shutdown()
	previewAlbumEdit(t, a, tt, false)
	tt.Key(ui.Cmd, ui.KeyEnter)
	eventually(t, tt, func() bool { return a.dirty.PeekLen() == 3 && a.current.Peek() != nil })
	check := func(want ...bool) {
		t.Helper()
		for i, path := range paths {
			r, err := media.Read(path)
			_, backup := a.db.Receipt(path)
			if err != nil || (r.Album == "潮间带") != want[i] || backup != want[i] {
				t.Fatalf("wrong target %s: album=%q backup=%t err=%v", path, r.Album, backup, err)
			}
		}
	}
	check(false, false, false)
	if !tt.HasExactText("保存所选 3 首…") || !tt.HasExactText("保存当前歌曲") || !tt.HasExactText("保存全部草稿") {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, "保存当前歌曲")
	eventually(t, tt, func() bool { return !a.writing.Peek() && !a.querying.Peek() && a.current.Peek() != nil })
	check(true, false, false)
	if !tt.HasExactText("保存所选 2 首…") || ui.Untrack(a.numChecked) != 3 {
		t.Fatal("count must exclude the restored clean track", tt.Texts())
	}
	clickControl(t, tt, "勾选 3 - 青空 - 归途")
	if ui.Untrack(a.checkedDraftCount) != 1 {
		t.Fatal("Ctrl+A exclusion was ignored")
	}
	clickControl(t, tt, "保存全部草稿")
	tt.Advance(time.Second)
	if !tt.HasText("其中 1 首未勾选") || !tt.HasExactText("只保存所选 1 首") {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, "取消")
	tt.Advance(time.Second)
	check(true, false, false)
	clickControl(t, tt, "保存所选 1 首…")
	tt.Advance(time.Second)
	if p := a.batch.Peek(); p == nil || !p.confirmation.selected || !slices.Equal(slices.Collect(p.targets.ids), []int64{a.ids.Peek().At(1)}) {
		t.Fatal("wrong frozen selection", p)
	}
	clickControl(t, tt, "保存所选 1 首")
	openSuccessfulReport(t, a, tt)
	check(true, true, false)
	if a.dirty.PeekLen() != 1 || !a.dirty.PeekHas(a.ids.Peek().At(2)) || a.report.Peek().Written != 1 {
		t.Fatal("other draft was lost")
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "完成")
	tt.Advance(time.Second)
	clickControl(t, tt, "勾选 10 - 青空 - 潮汐")
	a.saveSelected()
	if a.batch.Peek() != nil || a.writing.Peek() || !tt.HasExactText("所选无更改") {
		t.Fatal("clean selection fell back to all drafts")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	tt.Advance(time.Second)
	if !tt.HasText("其中 1 首未勾选") || tt.HasText("只保存所选") {
		t.Fatal("unselected draft not called out", tt.Texts())
	}
	clickControl(t, tt, "保存全部 1 首")
	eventually(t, tt, func() bool { return !a.writing.Peek() && !a.querying.Peek() })
	check(true, true, true)
	if a.dirty.PeekLen() != 0 || len(tt.Untracked()) != 0 {
		t.Fatal(a.dirty.PeekLen(), tt.Untracked())
	}
}

func TestSaveOnlyCheckedFromAll(t *testing.T) {
	a, tt, paths := droppedSongs(t)
	defer a.shutdown()
	previewAlbumEdit(t, a, tt, false)
	clickControl(t, tt, "存为草稿")
	eventually(t, tt, func() bool { return a.dirty.PeekLen() == 3 && a.current.Peek() != nil })
	clickControl(t, tt, "勾选 3 - 青空 - 归途")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	tt.Advance(time.Second)
	clickControl(t, tt, "预览差异")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	tt.Advance(time.Second)
	clickControl(t, tt, "返回保存范围")
	tt.Advance(time.Second)
	clickControl(t, tt, "只保存所选 2 首")
	eventually(t, tt, func() bool { return !a.writing.Peek() && !a.querying.Peek() })
	for i, path := range paths {
		r, err := media.Read(path)
		_, backup := a.db.Receipt(path)
		if err != nil || (r.Album == "潮间带") != (i < 2) || backup != (i < 2) {
			t.Fatalf("song %d album=%q backup=%t err=%v", i, r.Album, backup, err)
		}
	}
	if a.dirty.PeekLen() != 1 || !a.dirty.PeekHas(a.ids.Peek().At(2)) {
		t.Fatal("unselected draft lost")
	}
}

func TestFilteredSavePreview(t *testing.T) {
	a, tt, paths := droppedSongs(t)
	defer a.shutdown()
	previewAlbumEdit(t, a, tt, false)
	clickControl(t, tt, "存为草稿")
	eventually(t, tt, func() bool { return a.dirty.PeekLen() == 3 && a.current.Peek() != nil })
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("山谷")
	tt.Key(0, ui.KeyEnter)
	eventually(t, tt, func() bool { return !a.querying.Peek() && a.ids.Peek().Len() == 1 && tt.Focused("曲目列表") })
	tt.Key(ui.Cmd, ui.KeyA)
	clickControl(t, tt, "保存所选 1 首…")
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyEnter)
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.writing.Peek() || a.plan.Peek() == nil || len(a.plan.Peek().rows) != 1 || a.plan.Peek().rows[0].original.Path != paths[1] {
		t.Fatal("shortcut wrote files or selection escaped the current search")
	}
	clickControl(t, tt, "保存所选 1 首")
	openSuccessfulReport(t, a, tt)
	for i, path := range paths {
		r, err := media.Read(path)
		if err != nil || (r.Album == "潮间带") != (i == 1) || a.dirty.PeekLen() != 2 {
			t.Fatal(i, r.Tags, err, a.dirty.PeekLen())
		}
	}
}

func TestSaveFromFirstPreview(t *testing.T) {
	a, tt, paths := droppedSongs(t)
	defer a.shutdown()
	a.choices.OnlyProblems = true
	previewAlbumEdit(t, a, tt, true)
	clickControl(t, tt, "保留修改 艺术家")
	clickControl(t, tt, "勾选文件 "+filepath.Base(paths[2]))
	if !tt.HasExactText("存为草稿") || !tt.HasExactText("保存所选 2 首") {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, "保存所选 2 首")
	openSuccessfulReport(t, a, tt)
	for i, path := range paths {
		r, err := media.Read(path)
		_, backup := a.db.Receipt(path)
		if err != nil || (r.Album == "潮间带") != (i < 2) || (r.Artist == "青空") != (i == 1) || backup != (i < 2) {
			t.Fatal(i, r.Tags, backup, err)
		}
	}
	if a.report.Peek().Written != 2 || a.dirty.PeekLen() != 0 || len(a.past) != 0 {
		t.Fatal("preview save left stale undo or drafts")
	}
}

func TestBatchSkipsExistingDraft(t *testing.T) {
	a, tt, paths := droppedSongs(t)
	defer a.shutdown()
	id := a.active.Peek()
	a.c.Post(func() { a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"保留草稿"}}}) })
	tt.Frame()
	previewAlbumEdit(t, a, tt, false)
	if !tt.HasText("1 首已有草稿，已跳过") || a.plan.Peek().rows[0].ready() || a.plan.Peek().focus.Peek() != 1 {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, "保存所选 2 首")
	openSuccessfulReport(t, a, tt)
	r, err := media.Read(paths[0])
	_, backup := a.db.Receipt(paths[0])
	if err != nil || r.Title != "" || r.Album != "" || backup || a.report.Peek().Written != 2 ||
		a.dirty.PeekLen() != 1 || a.drafts[id].patch.Tags.First("TITLE") != "保留草稿" {
		t.Fatal("pre-existing draft touched", r.Tags, err, a.report.Peek())
	}
}

func TestSaveAndContinuePreview(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "conflict"}[conflict], func(t *testing.T) {
			a, tt, paths := droppedSongs(t)
			defer a.shutdown()
			ids := a.ids.Peek().All()
			work := job{batchPanel: batchPanel{targets: sliceSet(ids[:2])}, values: media.Tags{"ALBUM": {"潮间带"}}}
			a.c.Post(func() { a.previewBatch(work) })
			eventually(t, tt, func() bool { return a.plan.Peek() != nil })
			first := a.plan.Peek()
			if conflict {
				r, err := media.Read(paths[1])
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"外部修改"}}}, false); err != nil {
					t.Fatal(err)
				}
			}
			a.c.Post(func() {
				first.remaining = ids[2:]
				a.commitPlan(first, true)
			})
			if conflict {
				eventually(t, tt, func() bool { return a.report.Peek() != nil && !a.writing.Peek() })
				tt.Advance(time.Second)
				clickControl(t, tt, "继续核对后续 1 首")
			}
			eventually(t, tt, func() bool { return a.plan.Peek() != nil && a.plan.Peek() != first })
			next := a.plan.Peek()
			if len(next.rows) != 1 || next.rows[0].original.ID != ids[2] || !next.rows[0].selected ||
				a.dirty.PeekHas(ids[1]) != conflict || a.dirty.PeekHas(ids[0]) || a.dirty.PeekHas(ids[2]) {
				t.Fatal("incorrect continuation or lost draft")
			}
			if _, ok := a.db.Receipt(paths[2]); ok {
				t.Fatal("unreviewed song was saved")
			}
		})
	}
}

func TestPreviewConflictRetainsDraft(t *testing.T) {
	a, tt, paths := droppedSongs(t)
	defer a.shutdown()
	previewAlbumEdit(t, a, tt, false)
	original, err := media.Read(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = media.Save(t.Context(), original, media.Patch{Tags: media.Tags{"TITLE": {"外部修改"}}}, false); err != nil {
		t.Fatal(err)
	}
	clickControl(t, tt, "保存所选 3 首")
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.report.Peek() != nil })
	r, err := media.Read(paths[1])
	id := a.ids.Peek().At(1)
	if err != nil || r.Title != "外部修改" || r.Album != "" || a.report.Peek().Written != 2 ||
		a.dirty.PeekLen() != 1 || a.drafts[id].patch.Tags.First("ALBUM") != "潮间带" {
		t.Fatal("conflict overwritten or draft lost", r.Tags, err, a.report.Peek())
	}
	d, err := a.db.ReadDraft(t.Context(), id)
	if err != nil || d.Patch.Tags.First("ALBUM") != "潮间带" {
		t.Fatal("failed draft not recoverable", d, err)
	}
}

func TestSavePreviewCompletionGuard(t *testing.T) {
	path, j := sampleJob(t, 2)
	db, err := library.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := New(db, nil)
	client := &simulatedCatalog{Client: match.NewClient()}
	a.online = client
	tt := ui.NewTester(a.View, 1490, 948)
	defer tt.Close()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() })
	a.c.Post(func() { a.previewBatch(j) })
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	tt.Advance(time.Second)
	paths := []string{a.plan.Peek().rows[0].original.Path, a.plan.Peek().rows[1].original.Path}
	if err := os.WriteFile(filepath.Join(filepath.Dir(paths[0]), "new.osu"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	clickControl(t, tt, "保存所选 2 首")
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.report.Peek() != nil })
	if r := a.report.Peek(); r.Skipped == 0 || len(client.seen) != 2 || a.dirty.PeekLen() != r.Skipped {
		t.Fatal("missing completion guards or preview replayed", r, client.seen)
	}
	r, err := media.Read(paths[0])
	if err != nil || r.HasLyrics {
		t.Fatal("a new rhythm marker must block writing", r.Tags, err)
	}
}
