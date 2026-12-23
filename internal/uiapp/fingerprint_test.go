package uiapp

import (
	"context"
	"encoding/binary"
	"meikotag/internal/analysis"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"os"
	"testing"
)

type releaseForTest struct{ onlineClient }

func (releaseForTest) AlbumTracks(_ context.Context, a match.Album) ([]match.Candidate, error) {
	var items []match.Candidate
	for _, k := range []string{"1", "2", "3"} {
		rec := "rec"
		if k == "2" {
			rec = "another"
		}
		items = append(items, match.Candidate{ID: k, Tags: media.Tags{"TITLE": {"Test"}, "MUSICBRAINZ_TRACKID": {rec}, "MUSICBRAINZ_ALBUMID": {a.ID}, "TRACKNUMBER": {k}}})
	}
	return items, nil
}
func TestFingerprintRepeatedRecording(t *testing.T) {
	r := media.Record{Summary: media.Summary{ID: 2, Path: "file"}, Revision: "old"}
	v := fingerprintState{id: r.ID, path: r.Path, revision: r.Revision, hit: &match.RecordingHit{Candidate: match.Candidate{ID: "rec", Tags: media.Tags{"ACOUSTID_ID": {"lookup"}}}}}
	rows, err := v.tracks(t.Context(), releaseForTest{}, match.Album{ID: "album"})
	if err != nil || len(rows.choices) != 2 {
		t.Fatal(rows, err)
	}
	c := *rows.choices[1].track
	p, _, err := v.propose(c, true, r)
	if err != nil || p.Tags.First("TRACKNUMBER") != "3" || p.Tags.First("ACOUSTID_ID") != "lookup" {
		t.Fatal(p, err)
	}
	r.Tags = media.Tags{"MUSICBRAINZ_ALBUMID": {"other"}}
	if _, _, e := v.propose(c, false, r); e == nil {
		t.Fatal("mixed editions")
	}
	r.Revision = "changed"
	if _, _, e := v.propose(c, false, r); e != media.ErrChanged {
		t.Fatal("stale file", e)
	}
}

func TestLocalFingerprintHelper(t *testing.T) {
	if os.Getenv("MEIKOTAG_TEST_CHROMAPRINT") == "" {
		t.Skip("opt-in local decoder check")
	}
	file := tempWave(t)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, make([]byte, 16000*11)...)
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	binary.LittleEndian.PutUint32(data[40:], uint32(len(data)-44))
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := media.Read(file)
	if err != nil {
		t.Fatal(err)
	}
	sig, n, err := analysis.Fingerprint(t.Context(), file, r.Millis)
	if err != nil || n != 12 || len(sig) < 9 {
		t.Fatal(err, n, len(sig))
	}
}
