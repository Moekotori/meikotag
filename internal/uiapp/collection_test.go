package uiapp

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func TestInvalidAudioHealth(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "broken.mp3")
	if err := os.WriteFile(path, []byte("not an audio file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := library.Open(filepath.Join(t.TempDir(), "test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if p, err := db.Scan(ctx, []string{path}, nil); err != nil || p.Failed != 1 || p.Stored != 0 {
		t.Fatal("invalid import", p, err)
	}
	stamp, err := media.FileStamp(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Put([]media.Summary{{Path: path, Format: "MP3", Stamp: stamp}}); err != nil {
		t.Fatal(err)
	}
	for _, deep := range []bool{false, true} {
		r, err := scanCollection(ctx, db, library.NewFieldReader(), collectionOptions{mode: healthMode, deep: deep}, sliceSet([]int64{1}), func(string, int) {})
		if err != nil || r.skipped != 0 || r.targets != 1 || len(r.findings) != 1 || r.findings[0].Kind != "音频无效" || r.songs[r.findings[0].Members[0]].Path != path {
			t.Fatalf("health deep=%t: %+v %v", deep, r, err)
		}
	}
}

func TestCollectionUpgradeAudio(t *testing.T) {
	if os.Getenv("MEIKOTAG_TEST_UPGRADE") == "" {
		t.Skip("optional local FFmpeg fixture")
	}
	from, to := filepath.Join(t.TempDir(), "old.mp3"), filepath.Join(t.TempDir(), "new.flac")
	for _, path := range []string{from, to} {
		if out, e := exec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-metadata", "album=First", "-metadata", "title=Cloud", "-metadata", "artist=Sky", path).CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
	}
	donor, e := media.Read(from)
	if e != nil {
		t.Fatal(e)
	}
	image, e := assets.ReadFile("assets/sleeve.webp")
	if e != nil {
		t.Fatal(e)
	}
	_, _, e = media.Save(t.Context(), donor, media.Patch{Tags: media.Tags{"GENRE": {"J-Pop"}, "MY_TAG": {"favorite"}}, Cover: image, ChangeCover: true}, false)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(filepath.Dir(from), "old.lrc"), []byte("[00:00.10]Hello"), 0600); e != nil {
		t.Fatal(e)
	}
	a, tt := newTestView(t, to)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	opt := collectionOptions{mode: transferMode, root: filepath.Dir(from)}
	r, e := scanCollection(t.Context(), a.db, a.work.fields, opt, a.currentSet(), func(string, int) {})
	if e != nil || len(r.rows[organize.Reliable]) != 1 {
		t.Fatal(e, r)
	}
	transfer := &transferBatch{report: r, rows: r.rows[organize.Reliable], fields: organize.TransferOptions{Personal: true, Cover: true, Sidecars: true}}
	p, e := a.makePlan(t.Context(), planOptions{mode: transferMode, ids: []int64{r.songs[0].ID}, transfer: transfer})
	if e != nil {
		t.Fatal(e)
	}
	if !p.rows[0].selected {
		t.Fatal(p.rows[0].problem, p.rows[0].caution)
	}
	row := p.rows[0]
	original, e := media.CompareContent(t.Context(), row.original.Summary, make([]byte, 65536))
	if e != nil {
		t.Fatal(e)
	}
	saved, _, e := media.Save(t.Context(), row.original, row.patch(), true)
	if e != nil {
		t.Fatal(e)
	}
	disk, e := media.Read(to)
	if e != nil || !disk.HasCover || !disk.HasLyrics || disk.Tags.First("GENRE") != "J-Pop" || disk.Tags.First("MY_TAG") != "favorite" {
		t.Fatal(e, disk.Tags)
	}
	updated, e := media.CompareContent(t.Context(), saved.Summary, make([]byte, 65536))
	if e != nil || updated.Payload != original.Payload {
		t.Fatal("encoded frames changed", e)
	}
}

func collectionSample(t *testing.T, dir, name string, old bool) string {
	t.Helper()
	b, err := os.ReadFile(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".wav")
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	p := media.Patch{Tags: media.Tags{"TITLE": {"夏日序曲"}, "ALBUM": {"海边的夏天"}, "ARTIST": {"夏野"}, "TRACKNUMBER": {"1/3"}}}
	if old {
		p.Tags["GENRE"] = []string{"City Pop"}
		p.Tags["COMMENT"] = []string{"初回限定"}
		p.Tags["LYRICS"] = []string{"[00:00.25]夏日"}
	}
	if _, _, err = media.Save(t.Context(), r, p, false); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCollectionWorkflow(t *testing.T) {
	newDir, oldDir := t.TempDir(), t.TempDir()
	to := collectionSample(t, newDir, "01 夏日序曲", false)
	from := collectionSample(t, oldDir, "夏野 - 夏日序曲", true)
	before, _ := os.ReadFile(to)
	original, _ := os.ReadFile(from)
	a, tt := newTestView(t, newDir)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Resize(1600, 900)
	tt.SetScale(1.6)
	post := func(f func()) { a.c.Post(f); tt.Advance(time.Second) }
	show := func(mode string) {
		post(func() { a.openCollection(mode) })
		eventually(t, tt, func() bool { return tt.HasText("开始分析") })
	}
	wait := func() {
		eventually(t, tt, func() bool {
			return a.organizer.Peek() != nil && a.organizer.Peek().collection.report != nil && !a.writing.Peek()
		})
		tt.Advance(time.Second)
	}
	show(healthMode)
	clickControl(t, tt, "开始分析")
	wait()
	clickControl(t, tt, "疑似缺轨")
	if !textSeen(tt, "2、3") {
		t.Fatal(tt.Texts())
	}
	captureWorkbench(t, tt, "collection-health")
	clickControl(t, tt, "完成")
	post(func() {
		a.showCollection(&collectionView{opts: collectionOptions{mode: transferMode, root: oldDir}, fields: organize.TransferOptions{Text: true, Personal: true, Lyrics: true, Cover: true}})
	})
	captureWorkbench(t, tt, "collection-settings")
	clickControl(t, tt, "开始分析")
	wait()
	captureWorkbench(t, tt, "collection-transfer")
	if !textSeen(tt, "可靠配对 1") {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, "预览可靠配对")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	p := a.plan.Peek()
	if !p.rows[0].selected || p.rows[0].proposal.Tags.First("GENRE") != "City Pop" {
		t.Fatal(p.rows[0].problem, tt.Texts())
	}
	captureWorkbench(t, tt, "collection-review")
	clickControl(t, tt, "返回结果")
	wait()
	clickControl(t, tt, "预览可靠配对")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	clickControl(t, tt, "暂存所选")
	wait()
	if len(a.drafts) != 1 || len(a.past) != 1 || a.ids.Peek().Len() != 1 {
		t.Fatal("bad draft/index state")
	}
	clickControl(t, tt, "完成")
	tt.Key(ui.Cmd, ui.KeyZ)
	eventually(t, tt, func() bool { return len(a.drafts) == 0 })
	after, _ := os.ReadFile(to)
	source, _ := os.ReadFile(from)
	if !bytes.Equal(before, after) || !bytes.Equal(source, original) {
		t.Fatal("file modified during preview")
	}
	if err := os.WriteFile(from, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.opt.transfer.propose(t.Context(), 0, &p.rows[0], &media.RhythmFolders{}); err == nil {
		t.Fatal("accepted changed donor")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := scanCollection(ctx, a.db, a.work.fields, collectionOptions{mode: healthMode}, a.currentSet(), func(string, int) {}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestContinueDuplicateCheck(t *testing.T) {
	a, tt, _ := droppedSongs(t)
	defer a.shutdown()
	clickControl(t, tt, "选择歌曲")
	clickControl(t, tt, "勾选 3 - 青空 - 归途")
	a.c.Post(func() { a.openCollection(duplicateMode) })
	tt.Advance(time.Second)
	if !tt.HasText("查重至少需要两首歌曲") {
		t.Fatal("a single track cannot be compared to itself")
	}
	clickControl(t, tt, "取消")
	tt.Advance(time.Second)
	clickControl(t, tt, "勾选 2 - 青空 - 山谷")
	a.c.Post(func() { a.openCollection(duplicateMode) })
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyEnter)
	eventually(t, tt, func() bool { return !a.writing.Peek() && tt.HasExactText("逐文件校验") })
	clickControl(t, tt, "逐文件校验")
	eventually(t, tt, func() bool {
		w := a.organizer.Peek()
		return !a.writing.Peek() && w != nil && w.collection != nil && w.collection.report != nil && w.collection.opts.deep
	})
	v := a.organizer.Peek().collection
	if !v.opts.selected || v.report.targets != 2 || len(v.report.findings) != 1 || tt.HasExactText("逐文件校验") {
		t.Fatal("deep check changed the selected scope", v.opts, v.report.targets)
	}
}

func TestCollectionDuplicates(t *testing.T) {
	dir := t.TempDir()
	path := collectionSample(t, dir, "旧收藏", true)
	collectionSample(t, dir, "新副本", false)
	b, _ := os.ReadFile(path)
	if err := os.WriteFile(filepath.Join(dir, "完全相同.wav"), b, 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, dir)
	eventually(t, tt, func() bool {
		return a.ids.Peek().Len() == 3 && a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek()
	})
	tt.Resize(940, 580)
	a.c.Post(func() { a.openCollection(duplicateMode) })
	tt.Advance(time.Second)
	clickControl(t, tt, "逐文件校验内容（会完整读取每首音频）")
	clickControl(t, tt, "开始分析")
	eventually(t, tt, func() bool { return a.organizer.Peek() != nil && a.organizer.Peek().collection.report != nil })
	tt.Advance(time.Second)
	r := a.organizer.Peek().collection.report
	if len(r.rows[organize.AudioCopies]) != 1 || len(r.rows[organize.FileCopies]) != 1 {
		t.Fatal(r.findings)
	}
	clickControl(t, tt, organize.AudioCopies)
	clickControl(t, tt, "交换方向")
	captureWorkbench(t, tt, "collection-compact")
	clickControl(t, tt, "预览这一对")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	if !a.plan.Peek().opt.transfer.reverse {
		t.Fatal("did not reverse")
	}
	clickControl(t, tt, "返回结果")
	tt.Advance(time.Second)
	clickControl(t, tt, "选中本组歌曲")
	eventually(t, tt, func() bool { return ui.Untrack(a.numChecked) == 2 && !a.querying.Peek() })
}
