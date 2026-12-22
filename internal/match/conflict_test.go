package match

import (
	"meikotag/internal/media"
	"testing"
)

func TestNoIdentifierOverwrite(t *testing.T) {
	r := Resolved{Candidate: Candidate{Tags: media.Tags{"MUSICBRAINZ_TRACKID": {"new"}, "MUSICBRAINZ_ALBUMID": {"new"}}}}
	existing := media.Tags{"MUSICBRAINZ_TRACKID": {"a", "b"}, "MUSICBRAINZ_ALBUMID": {"album"}}
	if !r.Values(OnlyTags, existing, false, true).Empty() {
		t.Fatal("only empty must not replace existing IDs")
	}
	if p := r.Values(OnlyTags, existing, false, false); len(p.Tags) != 1 || p.Tags.First("MUSICBRAINZ_ALBUMID") != "new" {
		t.Fatalf("conflicting IDs need manual review: %+v", p)
	}
}
