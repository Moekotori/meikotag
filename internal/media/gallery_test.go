package media

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"slices"
	"testing"
)

func TestGalleryRoundTrip(t *testing.T) {
	var alt bytes.Buffer
	if err := png.Encode(&alt, image.NewRGBA(image.Rect(0, 0, 7, 5))); err != nil {
		t.Fatal(err)
	}
	audio := mp3Fixture(80 << 10)
	for _, tc := range []struct {
		name, ext string
		data      []byte
	}{
		{"id3v23", "mp3", append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), audio...)},
		{"id3v24", "mp3", audio}, {"flac", "flac", flacFixture()}, {"wave", "wav", waveFixture("RIFF")}, {"dsf", "dsf", dsfFixture()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := fixture(t, tc.ext, tc.data)
			r, err := Read(path)
			if err != nil || !r.CanManagePictures() {
				t.Fatal(err, r.Format)
			}
			orig := PictureList{{Kind: 4, Description: "封底 · 水", Data: cover(t)}, {Kind: 3, Description: "表紙", Data: alt.Bytes()}, {Kind: 6, Description: "Disc A", Data: cover(t)}}
			p := orig.Patch()
			p.Tags = Tags{"LABEL": {"灯塔"}, "CUSTOM": {"one", "two"}}
			r, receipt, err := Save(t.Context(), r, p, true)
			if err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(receipt.Backup); err != nil || !bytes.Equal(b, tc.data) {
				t.Fatal("backup", err)
			}
			if !bytes.Equal(r.Cover, alt.Bytes()) {
				t.Fatal("wrong primary cover")
			}
			fields, err := TextFields(r.Summary)
			if err != nil || fields.First("LABEL") != "灯塔" || !slices.Equal(fields["CUSTOM"], p.Tags["CUSTOM"]) {
				t.Fatal(err, fields)
			}
			pics, err := ReadPictures(t.Context(), r)
			if err != nil || !orig.Equal(pics) {
				t.Fatal("initial read", err)
			}
			// Adjusting the primary cover must retain its position, credits
			// and the exact payloads of every other picture.
			updated := cover(t)
			r, _, err = Save(t.Context(), r, Patch{ChangeCover: true, Cover: updated, Tags: Tags{"$PIC": {"private"}}}, true)
			if err != nil {
				t.Fatal("primary edit", err)
			}
			edited, err := ReadPictures(t.Context(), r)
			if err != nil || r.Tags.First("$PIC") != "private" || !pics.ReplaceMain(updated).Equal(edited) ||
				!bytes.Equal(pics[0].raw, edited[0].raw) || !bytes.Equal(pics[2].raw, edited[2].raw) {
				t.Fatal("primary edit lost an adjacent frame or picture credit", err)
			}
			swapped := PictureList{pics[2], pics[0], pics[1]}
			swapped[1].Description = "写真"
			swapped[1].Kind = 5
			r, _, err = Save(t.Context(), r, swapped.Patch(), true)
			if err != nil {
				t.Fatal("update", err)
			}
			got, err := ReadPictures(t.Context(), r)
			if err != nil || !swapped.Equal(got) || !bytes.Equal(got[0].raw, pics[2].raw) {
				t.Fatal("reorder", err)
			}
			r, _, err = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"Meiko"}}}, true)
			if err != nil {
				t.Fatal("text edit", err)
			}
			follow, err := ReadPictures(t.Context(), r)
			if err != nil || !follow.Equal(got) {
				t.Fatal("gallery after text edit", err)
			}
			before := r
			r, _, err = Save(t.Context(), r, PictureList{}.Patch(), true)
			if err != nil || r.HasCover || r.Title != "Meiko" {
				t.Fatal("clear", err)
			}
			if _, err = ReadPictures(t.Context(), before); !errors.Is(err, ErrChanged) {
				t.Fatal("stale gallery", err)
			}
			b, err := os.ReadFile(path)
			if err != nil || tc.ext == "mp3" && !bytes.HasSuffix(b, audio) || bytes.Contains(tc.data, sound) && !bytes.Contains(b, sound) || bytes.Contains(tc.data, other) && !bytes.Contains(b, other) {
				t.Fatal("lost audio or private bytes", err)
			}
		})
	}
}

func TestGalleryGuards(t *testing.T) {
	p := PictureList{{Kind: 3, Data: cover(t)}}.Patch()
	p.Cover = nil
	if p.Validate() == nil {
		t.Fatal("inconsistent cover")
	}
	if (PictureList{{Kind: 22, Data: cover(t)}}).Validate() == nil {
		t.Fatal("unknown kind")
	}
	if (PictureList{{Kind: 3, Description: "x\x00y", Data: cover(t)}}).Validate() == nil {
		t.Fatal("invalid description")
	}
	if (PictureList{}).Equal(nil) {
		t.Fatal("deleting all is not the same as no gallery edit")
	}
	if _, err := readPictureBlock([]byte("bad")); err == nil {
		t.Fatal("malformed FLAC")
	}
	if _, err := readAPIC([]byte("bad"), 3); err == nil {
		t.Fatal("malformed APIC")
	}
}
