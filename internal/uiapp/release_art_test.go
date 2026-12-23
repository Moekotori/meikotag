package uiapp

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
	"strings"
	"testing"
)

func solidPreview(t *testing.T, n int, v byte) []byte {
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			img.SetRGBA(x, y, color.RGBA{v, 80, 20, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
func TestDeepArtworkKinds(t *testing.T) {
	ctx := t.Context()
	r, err := media.Read(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	r, _, err = media.Save(ctx, r, media.Patch{Tags: media.Tags{"ALBUM": {"X"}}, ChangeCover: true, Cover: solidPreview(t, 64, 218)}, true)
	if err != nil {
		t.Fatal(err)
	}
	report := &collectionReport{songs: []organize.Song{{Summary: r.Summary}}}
	for _, tc := range []struct {
		tone byte
		want string
	}{{219, "封面近似"}, {5, "封面不统一"}} {
		h := organize.Health{CompareCovers: coverComparator(ctx, report)}
		h.Check(0, r, true)
		other := r
		other.Cover = solidPreview(t, 32, tc.tone)
		h.Check(1, other, true)
		findings, err := h.Results(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := ""
		for _, f := range findings {
			if f.Kind == "封面近似" || f.Kind == "封面不统一" {
				found += f.Kind
			}
		}
		if found != tc.want {
			t.Fatal(tc.want, findings)
		}
	}
}

func TestReleaseGalleryPreservation(t *testing.T) {
	ctx := t.Context()
	a, b, c := solidPreview(t, 64, 218), solidPreview(t, 32, 219), solidPreview(t, 32, 5)
	x, err := compareArt(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	y, _ := compareArt(ctx, b)
	z, _ := compareArt(ctx, c)
	if !strings.HasPrefix(artHint(&x, &y), "构图相似") || !strings.HasPrefix(artHint(&x, &z), "不同设计") {
		t.Fatal(artHint(&x, &y), artHint(&x, &z))
	}
	r, err := media.Read(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	start := media.PictureList{{Kind: 3, Data: a}, {Kind: 4, Description: "keep", Data: c}}
	r, _, err = media.Save(ctx, r, start.Patch(), true)
	if err != nil {
		t.Fatal(err)
	}
	row := planFile{original: r}
	row.original.CompactArtwork()
	if p := (match.Resolved{Cover: b}).ForTrack(match.OnlyCover, row.local(), false); p.ChangeCover {
		t.Fatal("smaller image replaced original")
	}
	pics := media.PictureList{{Kind: 3, Data: b}, {Kind: 4, Data: c}, {Kind: 5, Data: solidPreview(t, 32, 30)}}
	plan := localPlan{reviewPlan: &reviewPlan{opt: planOptions{gallery: pics}}, budget: 1 << 20}
	if err = plan.proposeGallery(ctx, &row, r, row.local()); err != nil || row.caution == "" {
		t.Fatal(row.caution, err)
	}
	if len(row.proposal.Pictures) != 3 || !bytes.Equal(row.proposal.Cover, b) || row.proposal.Pictures[1].Description != "keep" {
		t.Fatal("lost another picture")
	}
	r, _, err = media.Save(ctx, r, row.proposal, true)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := media.ReadPictures(ctx, r)
	if err != nil || !saved.Equal(row.proposal.Pictures) {
		t.Fatal("gallery roundtrip", err)
	}
	second := planFile{original: r}
	if err = plan.proposeGallery(ctx, &second, r, r); err != nil || !second.proposal.Empty() {
		t.Fatal("duplicate", err)
	}
}
