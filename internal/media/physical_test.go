package media

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestPhysicalID3RatingsAndUTF16(t *testing.T) {
	frame := func(id string, data []byte) []byte {
		return append(append(be.AppendUint32([]byte(id), uint32(len(data))), 0, 0), data...)
	}
	people := append([]byte{1}, encodeText(1, "A", true)...)
	people = append(people, encodeText(1, "B\ufeffC", false)...)
	b := frame("TPE1", people)
	b = append(b, frame("TORY", []byte("\x001987"))...)
	b = append(b, frame("TXXX", []byte("\x00MusicBrainz Album Type\x00album"))...)
	b = append(b, frame("POPM", []byte("owner\x00\xcc\x00\x00\x00\x0f"))...)
	tag := append(append([]byte("ID3\x03\x00\x00"), syncBytes(len(b))...), b...)
	legacy := make([]byte, 128)
	copy(legacy, "TAGOld")
	path := fixture(t, "mp3", append(append(tag, mp3Fixture(8000)...), legacy...))
	r, e := Read(path)
	if e != nil || !slices.Equal(r.Tags["ARTIST"], []string{"A", "B\ufeffC"}) || r.Tags.First("ORIGINALDATE") != "1987" || r.Tags.First("RATING") != "0.8" || r.Tags.First("RELEASETYPE") != "album" {
		t.Fatal(e, r.Tags)
	}
	report, e := DescribePhysical(t.Context(), r, Patch{Tags: Tags{"TITLE": {"mine"}}}, Patch{Tags: Tags{"TITLE": {"match"}}})
	if e != nil {
		t.Fatal(e)
	}
	var owner, v1 bool
	for _, x := range report.Fields {
		owner = owner || strings.Contains(x.Original, "owner · 204/255 · 播放 15")
		v1 = v1 || strings.HasPrefix(x.Source, "ID3v1") && x.Original == "Old" && x.Draft == "mine" && x.Candidate == "match"
	}
	if !owner || !v1 {
		t.Fatal(report)
	}
	r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"RATING": {"0.2"}}}, true)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []byte{4, 3} {
		p, _, e := PrepareID3(t.Context(), r, v)
		if e != nil {
			t.Fatal(e)
		}
		r, _, e = Save(t.Context(), r, p, true)
		if e != nil {
			t.Fatal(e)
		}
		b, _ := os.ReadFile(path)
		if !bytes.Contains(b, []byte("owner\x00\x33\x00\x00\x00\x0f")) || bytes.Contains(b, []byte("RATING")) || bytes.Contains(b, []byte("TORY")) != (v == 3) || r.Tags.First("ORIGINALDATE") != "1987" {
			t.Fatal(v, r.Tags)
		}
	}
}

func TestPhysicalMultipleRatings(t *testing.T) {
	accounts := [][]byte{[]byte("alpha\x00\x33\x00\x00\x00\x0b"), []byte("beta\x00\xcc\x00\x00\x00\x0d")}
	var frames []byte
	for _, owner := range accounts {
		frames = append(frames, []byte("POPM")...)
		frames = append(be.AppendUint32(frames, uint32(len(owner))), 0, 0)
		frames = append(frames, owner...)
	}
	data := append(append([]byte("ID3\x03\x00\x00"), syncBytes(len(frames))...), frames...)
	data = append(data, mp3Fixture(8000)...)
	path := fixture(t, "mp3", data)
	r, e := Read(path)
	if e != nil || r.popmCount != 2 || len(r.Tags["RATING"]) != 2 {
		t.Fatal(e, r.Tags)
	}
	if _, _, e = Save(t.Context(), r, Patch{Tags: Tags{"RATING": {"0.5"}}}, true); e == nil {
		t.Fatal("merged POPM owners")
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, data) {
		t.Fatal("blocked edit touched file", err)
	}
	p, _, e := PrepareID3(t.Context(), r, 4)
	if e != nil {
		t.Fatal(e)
	}
	r, _, e = Save(t.Context(), r, p, true)
	if e != nil || r.popmCount != 2 {
		t.Fatal(e, r.Tags)
	}
	b, e := os.ReadFile(path)
	if e != nil || bytes.Contains(b, []byte("RATING")) || !bytes.Contains(b, accounts[0]) || !bytes.Contains(b, accounts[1]) {
		t.Fatal("conversion changed POPM owners", e)
	}
}

func TestPhysicalCommentRolesAndTotals(t *testing.T) {
	b, _ := editCommentBlock(nil, Patch{Tags: Tags{"ALBUM ARTIST": {"Name"}, "PERFORMER": {"One (Piano)", "Two (Piano)", "B (Guitar)"}, "TRACKNUMBER": {"03/10"}, "TOTALTRACKS": {"12"}}})
	f := flacFixture()
	f = append(append(append([]byte{}, f[:42]...), b...), f[42:]...)
	r, e := Read(fixture(t, "flac", f))
	if e != nil || !r.Tags.ConflictingValue("TRACKTOTAL") || r.Tags.First("ALBUMARTIST") != "Name" || len(r.Tags["PERFORMER:PIANO"]) != 2 {
		t.Fatal(r.Tags, e)
	}
	report, e := DescribePhysical(t.Context(), r, Patch{}, Patch{})
	if e != nil || !slices.ContainsFunc(report.Fields, func(x PhysicalField) bool { return strings.HasSuffix(x.Source, "TOTALTRACKS") && x.Note != "" }) {
		t.Fatal(report, e)
	}
	r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TRACKTOTAL": {"14"}, "PERFORMER:PIANO": {"A", "C"}}}, true)
	if e != nil || !slices.Equal(r.performers, []string{"A (Piano)", "C (Piano)", "B (Guitar)"}) || r.Tags.First("TRACKNUMBER") != "03" || len(r.Tags["TRACKTOTAL"]) != 1 || r.Tags.First("PERFORMER:GUITAR") != "B" || len(r.Tags["PERFORMER:PIANO"]) != 2 {
		t.Fatal(e, r.Tags)
	}
}

func TestPhysicalAppleReconcile(t *testing.T) {
	for _, n := range []int{500, smallAppleList + 1} {
		verifyAppleReconcile(t, n)
	}
}

func verifyAppleReconcile(t *testing.T, n int) {
	t.Helper()
	original := appleText("MixedCase", []string{"mine"})
	id := appleText("Acoustid Id", []string{"old"})
	cover := appleBox("covr", bytes.Repeat([]byte{2}, n))
	movie := func(items []byte) []byte {
		meta := append(make([]byte, 4), appleBox("ilst", items)...)
		meta = append(meta, appleBox("free", make([]byte, 99))...)
		return appleBox("moov", appleBox("udta", appleBox("meta", meta)))
	}
	items := append(bytes.Clone(original), id...)
	old, err := snapshotApple(fixture(t, "m4a", movie(items)), Tags{})
	if err != nil {
		t.Fatal(err)
	}
	items = append(items, appleText("MIXEDCASE", []string{"mine"})...)
	items = append(items, cover...)
	audio := appleBox("mdat", []byte("unaltered"))
	b := append(movie(items), audio...)
	path := fixture(t, "m4a", b)
	if err := reconcileApple(t.Context(), path, old, Tags{"ACOUSTID_ID": {"new"}}, true); err != nil {
		t.Fatal(err)
	}
	after, e := snapshotApple(path, nil)
	if e != nil || !matchesApple(after.custom, [][]byte{original, appleText("Acoustid Id", []string{"new"})}) {
		t.Fatal(e, after.custom)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Contains(got, cover) || !bytes.HasSuffix(got, audio) || len(got) != len(b) {
		t.Fatal("offsets or artwork changed")
	}
}
