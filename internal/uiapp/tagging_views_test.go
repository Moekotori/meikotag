package uiapp

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

type artFixture struct {
	onlineClient
	img []byte
}

func (f artFixture) ReleaseArt(context.Context, match.Album) ([]match.ArtChoice, error) {
	return []match.ArtChoice{{Source: "Cover Art Archive", Name: "Front", Kind: 3}, {Source: "Cover Art Archive", Name: "Booklet", Kind: 5}}, nil
}
func (f artFixture) AlbumCover(context.Context, match.Album) ([]byte, error) { return f.img, nil }

func TestTaggingToolsViews(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	snapshot := func(name string) {
		t.Helper()
		if dir := os.Getenv("MEIKOTAG_TAGGING_PREVIEW"); dir != "" {
			tt.Resize(2560, 1440)
			tt.Advance(time.Second)
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tt.Image())
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			tt.Resize(990, 640)
			tt.Advance(time.Second)
		}
	}
	closeDialog := func() { tt.Key(0, ui.KeyEscape); tt.Advance(time.Second) }
	check := func(control string) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		b, ok := tt.Find(control)
		if !ok || b.X < 0 || b.Y < 0 || b.X+b.W > 990 || b.Y+b.H > 640 {
			t.Fatalf("%s clipped %+v %v", control, b, tt.Texts())
		}
	}
	tt.Resize(990, 640)
	for _, v := range []struct{ mode, button string }{
		{quickMode, "保存快捷标签"}, {archiveMode, "检查目录与关联"}, {gainMode, "测量并预览"}, {splitMode, "预览拆分"}, {fingerprintMode, "提取并查询"}, {albumMode, "比对与多图"},
	} {
		a.c.Post(func() { a.organize(v.mode) })
		check(v.button)
		snapshot(v.mode)
		closeDialog()
	}
	orig := a.current.Peek().record
	w := &organizer{mode: archiveMode, ids: []int64{orig.ID}, archive: &archiveDisplay{root: t.TempDir()}, text: "Demo/{文件名}"}
	a.c.Post(func() { a.organizer.Set(w) })
	check("检查目录与关联")
	if err := tt.Click("检查目录与关联"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.organizer.Peek() != nil && w.archive.rows != nil })
	check("复制全部报告")
	snapshot("archive")
	if err := tt.Click("复制全部报告"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return strings.Contains(a.c.Clipboard().Text(), "Demo") })
	closeDialog()
	fixture := artFixture{a.online, solidPreview(t, 64, 150)}
	picker := &artPicker{album: match.Album{Title: "海岸线", Source: match.MusicBrainz}}
	gallery := &organizer{mode: releaseArtMode, ids: []int64{orig.ID}, art: picker}
	a.c.Post(func() { a.online = fixture; a.organizer.Set(gallery) })
	eventually(t, tt, func() bool { return len(picker.choices) > 0 })
	check("预览图片变更")
	tt.Key(ui.Alt, ui.KeyDown)
	eventually(t, tt, func() bool { return strings.Contains(strings.Join(tt.Texts(), " "), "64 × 64") })
	tt.Advance(time.Second)
	snapshot("art")
	if err := tt.Click("加入或移除图片"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if len(picker.selected) != 1 {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("预览图片变更"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	if !a.plan.Peek().rows[0].proposal.ChangeCover {
		t.Fatal(a.plan.Peek().rows[0].problem)
	}
	closeDialog()
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Errorf("untracked %.400s", issues)
	}
}
func TestMissingTracksIncludesLast(t *testing.T) {
	p := &reviewPlan{links: []organize.Link{{Index: 0}, {Index: 1}}}
	for _, name := range []string{"A", "B", "最后一轨"} {
		p.opt.tracks = append(p.opt.tracks, organize.Track{Tags: media.Tags{"TITLE": {name}}})
	}
	if v := p.unmatchedTracks(); len(v) != 1 || !strings.Contains(v[0], "最后一轨") {
		t.Fatal(v)
	}
}
