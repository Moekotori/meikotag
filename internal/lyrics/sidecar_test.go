package lyrics

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPairedSidecars(t *testing.T) {
	dir := t.TempDir()
	stem := filepath.Join(dir, "歌 [现场]")
	names := []string{".FLAC.LRC", ".flac.zh-Hans.srt", ".WORD.yrc", ".roman.lys", ".假名.lrc"}
	for _, suffix := range append(slices.Clone(names), ".json", ".xml", ".config.yml", ".flac.metadata.json", ".cover.lrc", ".tmp.krc", ".word.foo.lrc") {
		if err := os.WriteFile(stem+suffix, []byte("text"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	paths := FindSidecars(t.Context(), stem+".flac")
	if PreviewWordFile(stem+names[0], paths) != stem+names[2] || PreviewWordFile(stem+names[1], paths) != "" || PreviewWordFile("other.lrc", paths) != "" || PreviewWordFile(stem+names[0], append(slices.Clone(paths), stem+".word.trc")) != "" {
		t.Fatal("ambiguous preview", paths)
	}
	if len(paths) != len(names) {
		t.Fatal(paths)
	}
	for i, k := range []string{Main, Trans, Word, Roman, Kana} {
		p := stem + names[i]
		if !slices.Contains(paths, p) || CompanionIn(p, paths) != k {
			t.Fatal(p, k, paths)
		}
	}
	if CompanionIn(stem+".ja.lrc", []string{stem + ".ja.lrc"}) != Main {
		t.Fatal("single language")
	}
	for _, kind := range append(ExtraFormats(), EchoJSON, "增强 LRC", "YRC", "TTML") {
		for _, key := range lanes {
			suffix := Suffix(key, kind)
			p := stem + suffix
			if Companion(p) != key || !Supported(p) || !slices.Equal(sidecarMatches(stem+".flac", map[string]string{suffix[1:]: filepath.Base(p)}), []string{p}) {
				t.Fatalf("%s %s %s", key, kind, suffix)
			}
		}
	}
}

func TestExportLinkedLyrics(t *testing.T) {
	tags := map[string][]string{Main: {"[00:01.000]春风"}, Word: {"[00:01.000]<00:01.000>春<00:01.200>风<00:01.600>"}, Trans: {"[00:01.000]spring"}, Roman: {"[00:01.000]chun feng"}}
	out, err := ExportTrack(tags, 3000, Main, "LQE")
	if err != nil {
		t.Fatal(err)
	}
	shifted, err := Shift(out, 230)
	rows, _, e := readRows(shifted)
	if err != nil || e != nil || len(rows) != 1 || rows[0].Translation != "spring" || rows[0].Roman != "chun feng" || len(rows[0].Words) != 2 || rows[0].Words[1].Start != 1430 || rows[0].End != 1830 {
		t.Fatal(shifted, err, e, rows)
	}
	rows[0].Backing = "啦"
	raw, e := (&Sheet{Cues: rows}).Render("LQE")
	got, _, ee := readRows(raw)
	if e != nil || ee != nil || len(got) != 1 || got[0].Backing != "啦" {
		t.Fatal(e, ee, got, raw)
	}
	if v, e := ExportTrack(tags, 3000, Trans, "TXT"); e != nil || v != "spring" {
		t.Fatal(e, v)
	}
	tags[Word] = []string{"[00:00.123]错位"}
	if _, e := ExportTrack(tags, 3000, Main, "LQE"); e == nil {
		t.Fatal("misaligned word lane lost")
	}
	if v, e := ExportTrack(tags, 3000, Main, "原文"); e != nil || v != tags[Main][0] {
		t.Fatal(e, v)
	}
}

func TestDistinctSidecarMatches(t *testing.T) {
	// IT is both an audio extension and a language code.
	for _, ext := range []string{"lrc", "ttml.gz", "srt.bz2", "lrc.zip"} {
		name := "song.it." + ext
		got := sidecarMatches("song.it", map[string]string{"it." + ext: name})
		if !slices.Equal(got, []string{name}) {
			t.Errorf("duplicated %s: %v", name, got)
		}
	}
	main := "song.lrc"
	echo := "song.echo-lyrics.json.gz"
	if got := PreviewWordFile(main, []string{main, echo}); got != echo {
		t.Error("lost compressed timing", got)
	}
	for _, suffix := range []string{".gz", ""} {
		if got := PreviewWordFile(main, []string{main, "song.echo-lyrics.json", "song.wav.echo-lyrics.json" + suffix}); got != "" {
			t.Error("ambiguous timing", got)
		}
	}
}

func TestSidecarPriority(t *testing.T) {
	want := []string{"song.lrc", "song.ttml", "song.txt", "song.wav.lrc", "song.wav.en.lrc", "song.lrc.gz", "song.trans.srt"}
	found := map[string]string{"json": "song.json", "lyrics.zip.zip": "song.lyrics.zip.zip", "mid.gz": "song.mid.gz", "config.yml": "song.config.yml"}
	for _, n := range want {
		found[n[len("song."):]] = n
	}
	if got := sidecarMatches("song.WAV", found); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	for _, n := range want {
		bases := SidecarBases(n)
		if !slices.Contains(bases, "song") && !slices.Contains(bases, "song.wav") {
			t.Error("not recognized on rename", n, bases)
		}
	}
}
