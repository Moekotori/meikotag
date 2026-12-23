package media

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
)

func TestCollectionContent(t *testing.T) {
	for ext, data := range map[string][]byte{"mp3": mp3Fixture(32768), "flac": flacFixture(), "wav": waveFixture("RIFF")} {
		path := fixture(t, ext, data)
		r, e := Read(path)
		if e != nil {
			t.Fatal(ext, e)
		}
		first, e := CompareContent(t.Context(), r.Summary, make([]byte, 73))
		if e != nil || first.File != sha256.Sum256(data) || first.Payload == [32]byte{} {
			t.Fatal(ext, e)
		}
		next, _, e := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"Hello"}, "ARTIST": {"A"}, "ISRC": {"GB1234567890"}}}, true)
		if e != nil {
			t.Fatal(ext, e)
		}
		s, tags, e := InspectFields(path)
		if e != nil || s.Title != next.Title || s.Artist != "A" || tags.First("ISRC") != "GB1234567890" {
			t.Fatal(ext, s, tags, e)
		}
		second, e := CompareContent(t.Context(), s, make([]byte, 117))
		if e != nil || first.File == second.File || first.Payload != second.Payload {
			t.Fatal(ext, e, first, second)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, e := CompareContent(ctx, s, make([]byte, 10)); !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	}
}
