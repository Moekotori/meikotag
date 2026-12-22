package library

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"meikotag/internal/media"
)

func TestGalleryDraftRecovery(t *testing.T) {
	s := newStore(t)
	entries := []media.Summary{{Path: "gallery.flac", Format: "FLAC"}}
	if err := s.Put(entries); err != nil {
		t.Fatal(err)
	}
	id := entries[0].ID
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	pics := media.PictureList{{Kind: 4, Description: "back", Data: buf.Bytes()}, {Kind: 3, Description: "front", Data: buf.Bytes()}}
	for _, p := range []media.Patch{pics.Patch(), media.PictureList{}.Patch(), {ChangeCover: true, Cover: buf.Bytes()}} {
		p.Tags = media.Tags{"TITLE": {"changed"}}
		if err := s.StoreEdits(map[int64]TableChange{id: {Patch: p}}, nil); err != nil {
			t.Fatal(err)
		}
		d, err := s.ReadDraft(t.Context(), id)
		if err != nil || !d.Patch.Pictures.Equal(p.Pictures) || !bytes.Equal(p.Cover, d.Patch.Cover) || d.Patch.Tags.First("TITLE") != "changed" {
			t.Fatal(err, d.Patch)
		}
	}
}
