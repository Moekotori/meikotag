package organize

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meikotag/internal/media"
)

func record(path string) media.Record {
	return media.Record{Summary: media.Summary{Path: filepath.FromSlash(path)}, Tags: media.Tags{}}
}
func TestClipboard(t *testing.T) {
	raw := "夜明け\r\nDISC 1\r\n01.\r\nK-forest - In 03:01 Paris 04:32\r\n02. 夜空\nVocal：秋\n作詞：A\n編曲：B\n原曲：星\nMix：C\nDisc 2\n01. 夜空 03：00"
	tracks, err := Parse(raw)
	if err != nil || len(tracks) != 3 {
		t.Fatal(tracks, err)
	}
	if tracks[0].Tags.First("TITLE") != "In 03:01 Paris" || tracks[0].Tags.First("ARTIST") != "K-forest" || tracks[0].Millis != 272000 || tracks[2].Tags.First("DISCNUMBER") != "2" {
		t.Fatal(tracks)
	}
	for k, v := range map[string]string{"ALBUM": "夜明け", "ARTIST": "秋", "ARRANGER": "B", "MIXER": "C", "LYRICIST": "A", "ORIGINALTITLE": "星"} {
		if tracks[1].Tags.First(k) != v {
			t.Errorf("lost %s in %v", k, tracks[1])
		}
	}
	for _, sample := range []string{"| No. | Artist | Title | Duration |\n|---|---|---|---|\n| 00 | K-forest | At Dawn | 04:02 |", "00\tAt Dawn\t04:02\tK-forest", "00. K-forest - At Dawn (04:02)", "00.\nK-forest - At Dawn\t04:02"} {
		list, err := Parse(sample)
		if err != nil || len(list) != 1 || list[0].Tags.First("TITLE") != "At Dawn" || list[0].Tags.First("ARTIST") != "K-forest" || list[0].Tags.First("TRACKNUMBER") != "0" || list[0].Millis != 242000 {
			t.Errorf("%q %v %v", sample, list, err)
		}
	}
	if _, err = Parse(strings.Repeat("x", 1<<20+1)); err == nil {
		t.Fatal("size limit")
	}
}
func TestPairGapsAndAmbiguity(t *testing.T) {
	tracks, _ := Parse("DISC 1\n01. Sky\n02. Sea\n03. Breeze\nDISC 2\n01. Sky")
	files := []media.Record{record("CD2/01.flac"), record("CD1/03.flac"), record("CD1/01.flac"), record("CD1/04.flac")}
	links := Pair(files, tracks)
	for i, j := range []int{3, 2, 0, -1} {
		if links[i].Index != j || links[i].Trusted != (j >= 0) {
			t.Fatalf("shifted: %+v", links)
		}
	}
	Assign(links, 2, 3)
	if links[0].Index != 0 || links[0].Trusted || links[2].Index != 3 {
		t.Fatal(links)
	}
	files = []media.Record{record("01.flac")}
	if Pair(files, tracks)[0].Trusted {
		t.Fatal("multi-disc ambiguity")
	}
	files[0].Title = "Sky (Live)"
	if l := Pair(files, tracks[:1])[0]; l.Trusted || l.Reason != "版本不同" {
		t.Fatal("version mismatch", l)
	}
	zero, _ := Parse("00. Start\n01. End")
	links = Pair([]media.Record{record("02.wav"), record("01.wav")}, zero)
	if links[0].Index != 1 || links[1].Index != 0 {
		t.Fatal(links)
	}
}
func TestTemplatesAndNumber(t *testing.T) {
	files := []media.Record{record("CD1/a.wav"), record("CD2/b.wav"), record("CD1/c.wav")}
	tags := Number(files, 1, 1, true, true)
	if tags[2].First("TRACKNUMBER") != "2" || tags[1].First("TRACKNUMBER") != "1" || tags[1].First("DISCNUMBER") != "2" || tags[0].First("TRACKTOTAL") != "2" {
		t.Fatal(tags)
	}
	if tail := Number(files[1:2], 7, 1, true, true)[0]; tail.First("TRACKTOTAL") != "7" || tail.First("DISCTOTAL") != "2" {
		t.Fatal(tail)
	}
	r := files[0]
	r.Tags = tags[0]
	r.Tags["TITLE"] = []string{"A:B"}
	r.Tags["ARTIST"] = []string{"K-forest"}
	tpl, err := Compile("{音轨号:02} - {艺术家} - {标题}", true)
	if err != nil {
		t.Fatal(err)
	}
	path, err := tpl.Filename(r)
	if err != nil || filepath.Base(path) != "01 - K-forest - A_B.wav" {
		t.Fatal(path, err)
	}
	got, err := tpl.Extract(path)
	if err != nil || got.First("ARTIST") != "K-forest" || got.First("TRACKNUMBER") != "1" {
		t.Fatal(got, err)
	}
	for _, v := range []string{"../{曲名}", "{曲名}{艺术家}", "{bad}", "{曲名:02}"} {
		if _, e := Compile(v, true); e == nil {
			t.Fatal(v)
		}
	}
	dev, _ := Compile("{曲名}", false)
	r.Tags["TITLE"] = []string{"CON"}
	if _, err = dev.Filename(r); err == nil {
		t.Fatal("device name")
	}
}

func TestCoverAndExport(t *testing.T) {
	dir := t.TempDir()
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "folder.png"), pic.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	r := record(filepath.Join(dir, "CD1", "01.flac"))
	art, err := FolderCover(t.Context(), r.Path)
	if err != nil || !bytes.Equal(art.Data, pic.Bytes()) {
		t.Fatal(art, err)
	}
	if _, err = FolderCover(t.Context(), filepath.Join(dir, "other", "01.flac")); err == nil {
		t.Fatal("leaked parent artwork")
	}
	r.Cover = art.Data
	r.Tags = media.Tags{"LYRICS": {"[00:01]海"}, "LYRICS:TRANSLATION": {"[00:01]Sea"}}
	for _, suffix := range []string{"", " (2)"} {
		files, err := Export(t.Context(), dir, r, true, true)
		if err != nil || strings.Join(files, ",") != "01"+suffix+".lrc,01"+suffix+".tlrc,01"+suffix+".png" {
			t.Fatal(files, err)
		}
	}
}
