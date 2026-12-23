package match

import (
	"slices"
	"testing"
)

func TestDiscogsPhysicalPositions(t *testing.T) {
	r := &discogsRelease{ID: 456, Title: "Suite", Tracklist: []discogsTrack{
		{Title: "Part I", Position: "CD1-1.1", Duration: "1:10"},
		{Title: "Part II", Position: "CD1-1.2", Duration: "0:50"},
		{Title: "Suite", Type: "index", Sub: []discogsTrack{
			{Title: "Adagio", Position: "CD1-2"},
			{Title: "Allegro", Position: "CD1-3"},
		}},
		{Title: "Mix", Type: "index", Duration: "5:04", Sub: []discogsTrack{
			{Title: "First", Position: "2-1a", Extraartists: []discogsArtist{{Name: "A", Role: "Piano"}}},
			{Title: "Second", Position: "2-1b", Extraartists: []discogsArtist{{Name: "B", Role: "Guitar"}}},
		}},
		{Type: "heading", Title: "Bonus"},
		{Title: "Encore", Position: "2-2"},
	}}
	a := r.album()
	a.discogs = r
	rows, err := NewClient().AlbumTracks(t.Context(), a)
	if err != nil || a.Count != 5 || len(rows) != 5 {
		t.Fatal(err, a.Count, len(rows))
	}
	if rows[0].Millis != 120000 || rows[0].Tags.First("TRACKTOTAL") != "3" || rows[0].Tags.First("DISCOGS_POSITION") != "CD1-1" || !slices.Equal(rows[0].Tags["DISCOGS_SUBTRACKS"], []string{"CD1-1.1 Part I", "CD1-1.2 Part II"}) {
		t.Fatal(rows[0])
	}
	if rows[2].Tags.First("MOVEMENTNUMBER") != "2" || rows[2].Tags.First("MOVEMENTTOTAL") != "2" || rows[2].Tags.First("MOVEMENT") != "Allegro" {
		t.Fatal(rows[2])
	}
	if rows[3].Title != "Mix" || rows[3].Millis != 304000 || rows[3].Tags.First("MOVEMENT") != "" || rows[3].Tags.First("PERFORMER:PIANO") != "A" || rows[3].Tags.First("PERFORMER:GUITAR") != "B" || rows[3].Tags.First("TRACKTOTAL") != "2" || rows[3].Tags.First("DISCNUMBER") != "2" {
		t.Fatal(rows[3])
	}
	r.Tracklist = []discogsTrack{{Type: "track", Position: "3", Title: "DJ mix", Sub: []discogsTrack{{Title: "One"}, {Title: "Two"}}}}
	rows, err = NewClient().AlbumTracks(t.Context(), a)
	if err != nil || len(rows) != 1 || rows[0].Title != "DJ mix" || rows[0].Tags.First("TRACKNUMBER") != "3" || len(rows[0].Tags["DISCOGS_SUBTRACKS"]) != 2 {
		t.Fatal(rows, err)
	}
	for _, p := range []string{"A3a", "A3.b", "A3.1"} {
		if partBase(p) != "A3" {
			t.Fatal(p)
		}
	}
	for _, p := range []string{"A", "CD2-3", "B12", "CD1", "12", "1-2", "1.2.3"} {
		if partBase(p) != "" {
			t.Fatal(p)
		}
	}
}
