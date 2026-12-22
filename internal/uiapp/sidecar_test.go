package uiapp

import (
	"os"
	"path/filepath"
	"testing"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func TestExportReimportSidecars(t *testing.T) {
	dir := t.TempDir()
	r := media.Record{Summary: media.Summary{Path: filepath.Join(dir, "歌.flac")}}
	s := &lyrics.Sheet{Cues: []lyrics.Cue{{Start: 1000, End: 1600, Text: "春風", Translation: "春风", Roman: "harukaze", Kana: "はるかぜ", Words: []lyrics.Beat{{Start: 1000, End: 1300, Text: "春"}, {Start: 1300, End: 1600, Text: "風"}}}}}
	doc, err := s.Echo()
	if err != nil {
		t.Fatal(err)
	}
	r.Tags = media.Tags{"LYRICS:ECHO": {doc}}
	for key, val := range s.Lanes() {
		if val != "" {
			r.Tags[key] = []string{val}
		}
	}
	files, err := organize.Export(t.Context(), dir, r, true, false)
	if err != nil || len(files) != 6 {
		t.Fatal(err, files)
	}
	found := lyrics.FindSidecars(t.Context(), r.Path)
	desk := &lyricImport{lanes: map[string]string{}}
	if _, e := readCompanions(t.Context(), found, "", "", desk); e != nil || len(desk.lanes) != 1 || desk.lanes[lyrics.Main] != doc {
		t.Fatal(e, desk)
	}
	v, err := companionTracks(t.Context(), found)
	if err != nil || len(v) != 6 {
		t.Fatal(err, v, found)
	}
	for key := range r.Tags {
		if v.First(key) != r.Tags.First(key) {
			t.Fatal(key, v, r.Tags)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "歌.tlrc"), []byte("[00:01.000]another"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := companionTracks(t.Context(), found); err == nil {
		t.Fatal("ambiguous translation accepted")
	}
}
