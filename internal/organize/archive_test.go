package organize

import (
	"meikotag/internal/media"
	"path/filepath"
	"testing"
)

func TestConditionalArchiveTemplate(t *testing.T) {
	root := t.TempDir()
	tpl, err := CompileArchive("{专辑艺术家|艺术家}/[{年份} - ]{专辑}/[CD {碟号:02}]/[{音轨号:02} - ]{曲名|文件名}")
	if err != nil {
		t.Fatal(err)
	}
	r := media.Record{Summary: media.Summary{Path: filepath.Join(root, "A.wav")}, Tags: media.Tags{"ALBUM": {"Sky"}, "ARTIST": {"组/A"}}}
	if v, e := tpl.Destination(root, r); e != nil || v != filepath.Join(root, "组_A", "Sky", "A.wav") {
		t.Fatal(v, e)
	}
	r.Tags["ALBUMARTIST"] = []string{"C"}
	r.Tags["TITLE"] = []string{"T"}
	r.Tags["DISCNUMBER"] = []string{"2"}
	r.Tags["TRACKNUMBER"] = []string{"05/12"}
	r.Tags["DATE"] = []string{"2021-02-03"}
	if v, e := tpl.Destination(root, r); e != nil || v != filepath.Join(root, "C", "2021 - Sky", "CD 02", "05 - T.wav") {
		t.Fatal(v, e)
	}
	r.Tags["ALBUM"] = []string{".."}
	if _, e := tpl.Destination(root, r); e == nil {
		t.Fatal("traversal")
	}
	for _, v := range []string{"../{曲名}", "D:/a/{曲名}", "/a/{曲名}", "a//{曲名}", "[A{碟号}/{曲名}", "{曲名|}", "{曲名:02}", "{bad}", "x/file"} {
		if _, err := CompileArchive(v); err == nil {
			t.Fatal("unsafe template", v)
		}
	}
	if _, e := CompileConditionalName("a/{曲名}"); e == nil {
		t.Fatal("directory rename")
	}
	name, e := CompileConditionalName("[{作曲} - ]{作品|曲名}")
	if e != nil {
		t.Fatal(e)
	}
	if v, e := name.Filename(r); e != nil || v != filepath.Join(root, "T.wav") {
		t.Fatal(v, e)
	}
}
