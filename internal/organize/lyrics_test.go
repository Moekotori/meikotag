package organize

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

func TestBatchLyricFormats(t *testing.T) {
	dir := t.TempDir()
	r := media.Record{Summary: media.Summary{Path: "春风.flac", Millis: 2000}, Tags: media.Tags{
		lyrics.Main: {"[00:01]春风"}, lyrics.Trans: {"[00:01]breeze"},
		lyrics.Word: {"[1000,600](1000,300,0)春(1300,300,0)风"},
	}}
	for _, kind := range append(lyrics.ExtraFormats(), "TTML", lyrics.EchoJSON, "LRC", "增强 LRC", "SRT", "VTT", "TXT", "YRC", "KRC", "QRC") {
		t.Run(kind, func(t *testing.T) {
			names, e := ExportAs(t.Context(), dir, r, kind, false)
			if e != nil || len(names) != 1 {
				t.Fatal(e, names)
			}
			doc, err := lyrics.Open(filepath.Join(dir, names[0]), "")
			got := lyrics.PreviewCues(doc.Text, "")
			if err != nil || len(got) != 1 || got[0].Text != "春风" || kind != "TXT" && got[0].Start != 1000 {
				t.Fatal(err, kind, doc, got)
			}
			switch kind {
			case "TTML", "LQE", "Lyrics JSON", "Lyrics YAML", lyrics.EchoJSON:
				if got[0].Translation != "breeze" || len(got[0].Words) != 2 || got[0].Words[1].Start != 1300 {
					t.Fatal(doc.Text)
				}
			}
		})
	}
	if r.Tags.First(lyrics.Main) != "[00:01]春风" {
		t.Fatal("changed source")
	}
	before, _ := os.ReadDir(dir)
	for _, tags := range []media.Tags{
		{lyrics.Main: {"plain"}}, {lyrics.Trans: {"translation"}},
		{lyrics.Main: {"[00:01]one", "[00:02]two"}}, {"LRC": {"[00:01]one"}, "TTML": {"second"}},
		{lyrics.Main: {"[00:01]a"}, lyrics.Word: {"[2000,300](2000,300,0)b"}},
	} {
		r.Tags = tags
		if _, err := ExportAs(t.Context(), dir, r, "TTML", false); err == nil {
			t.Fatal("invalid input", tags)
		}
	}
	after, _ := os.ReadDir(dir)
	if len(before) != len(after) {
		t.Fatal("partial export")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ExportAs(ctx, dir, r, "TTML", false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, k := range []string{"SYLT:und:", "LRC"} {
		r.Tags = media.Tags{k: {"[00:00.005]空"}}
		if v, e := convertedLyrics(r, "LRC"); e != nil || v != "[00:00.005]空" {
			t.Fatal(e, v)
		}
	}
}
