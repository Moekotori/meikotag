package organize

import (
	"fmt"
	"meikotag/internal/media"
	"slices"
	"testing"
)

func TestEditionGuardTransferAndHealth(t *testing.T) {
	for _, k := range []string{"DISCOGS_RELEASE_ID", "MUSICBRAINZ_RELEASEGROUPID", "MUSICBRAINZ_RELEASETRACKID", "MUSICBRAINZ_ALBUMID"} {
		var files []media.Record
		var songs []Song
		for i := 0; i < 2; i++ {
			s := media.Summary{Path: fmt.Sprintf("dir/%d.flac", i), Title: "Test", Artist: "A", Album: "B", Millis: 100000}
			tags := media.Tags{"TITLE": {s.Title}, "ARTIST": {s.Artist}, "ALBUM": {s.Album}, "TRACKNUMBER": {"1"}, "LABEL": {"C"}, k: {fmt.Sprint(i + 1)}}
			files = append(files, media.Record{Summary: s, Tags: tags})
			songs = append(songs, Identify(s, tags))
		}
		findings, err := Transfers(t.Context(), songs, 1)
		if err != nil || len(findings) != 1 || findings[0].Kind == Reliable {
			t.Fatal(k, findings, err)
		}
		if p, err := (TransferOptions{Personal: true, Text: true}).Propose(files[0], files[1], media.Patch{}); err == nil || !p.Empty() {
			t.Fatal(k, p, err)
		}
		if k == "DISCOGS_RELEASE_ID" {
			var h Health
			h.Check(0, files[0], false)
			h.Check(1, files[1], false)
			v, _ := h.Results(t.Context())
			if !slices.ContainsFunc(v, func(f Finding) bool { return f.Kind == "可能拆专" }) {
				t.Fatal(v)
			}
		}
	}
	src := media.Record{Tags: media.Tags{"DISCOGS_RELEASE_ID": {"100"}, "LABEL": {"L"}, "RELEASETYPE": {"album"}, "RELEASECOUNTRY": {"JP"}, "ARTISTS": {"A"}, "RATING": {"0.8", "0.3"}, "MYTAG": {"yes"}}}
	p, e := (TransferOptions{Personal: true}).Propose(src, media.Record{}, media.Patch{})
	if e != nil || len(p.Tags) != 1 || p.Tags.First("MYTAG") != "yes" {
		t.Fatal(p, e)
	}
	for _, release := range []bool{true, false} {
		h := Health{ByRelease: release}
		for i := 0; i < 2; i++ {
			h.Check(i, media.Record{Summary: media.Summary{Path: fmt.Sprintf("dir%d/song.flac", i), Album: "A"}, Tags: media.Tags{"MUSICBRAINZ_ALBUMID": {"R"}, "TRACKNUMBER": {fmt.Sprint(i)}, "TRACKTOTAL": {"2"}}}, false)
		}
		v, _ := h.Results(t.Context())
		if slices.ContainsFunc(v, func(f Finding) bool { return f.Kind == "疑似缺轨" || f.Kind == "轨号异常" }) == release {
			t.Fatal(v)
		}
	}
}
