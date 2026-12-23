package media

import (
	"bytes"
	"go.senan.xyz/taglib"
	"os"
	"slices"
	"testing"
)

func TestID3EditionRoundTrip(t *testing.T) {
	audio := mp3Fixture(8000)
	path := fixture(t, "mp3", audio)
	r, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	tags := Tags{"TITLE": {"夜航"}, "ARTIST": {"Artist A", "Artist B"}, "DATE": {"2001-12-31"}, "TRACKNUMBER": {"03"}, "TRACKTOTAL": {"12"}, "DISCNUMBER": {"1/2"}, "COMPILATION": {"1"}, "RELEASECOUNTRY": {"JP"}, "ARRANGER": {"原编曲"}, "PRODUCER": {"J"}, "PERFORMER:GUITAR": {"G"}, "WORK": {"作品"}, "MOVEMENT": {"Andante"}, "MOVEMENTNUMBER": {"2"}, "MOVEMENTTOTAL": {"4"}}
	r, _, err = Save(t.Context(), r, Patch{Tags: tags}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []byte{3, 4} {
		data, _ := os.ReadFile(path)
		p, _, e := PrepareID3(t.Context(), r, v)
		if e != nil {
			t.Fatal(e)
		}
		next, rec, e := Save(t.Context(), r, p, true)
		if e != nil || next.ID3Version() != v {
			t.Fatal(e, next.Tags)
		}
		bak, _ := os.ReadFile(rec.Backup)
		saved, _ := os.ReadFile(path)
		if !bytes.Equal(bak, data) || !bytes.HasSuffix(saved, audio) {
			t.Fatal("backup or audio changed")
		}
		if bytes.Contains(saved, []byte("TDAT")) != (v == 3) || bytes.Contains(saved, []byte("IPLS")) != (v == 3) {
			t.Fatal("wrong frames")
		}
		text, e := TextFields(next.Summary)
		if e != nil || text.First("MOVEMENTTOTAL") != "4" || text.First("MOVEMENTNUMBER") != "2" || text.First("ARRANGER") != "原编曲" || text.First("TRACKTOTAL") != "12" || text.First("DATE") != "2001-12-31" || text.First("COMPILATION") != "1" || text.First("RELEASECOUNTRY") != "JP" {
			t.Fatal(text, e)
		}
		ext, e := taglib.ReadTags(path)
		if e != nil || !slices.Equal(ext["TRACKNUMBER"], []string{"03/12"}) || !slices.Equal(ext["DISCNUMBER"], []string{"1/2"}) {
			t.Fatal(ext, e)
		}
		r = next
	}
	r, _, err = Save(t.Context(), r, Patch{Tags: Tags{"ARRANGER": {"New"}, "TRACKNUMBER": {"07"}, "DISCTOTAL": nil}}, true)
	if err != nil || r.Tags.First("PRODUCER") != "J" || r.Tags.First("PERFORMER:GUITAR") != "G" || r.Tags.First("TRACKTOTAL") != "12" || r.Tags.First("DISCNUMBER") != "1" {
		t.Fatal(err, r.Tags)
	}
	p, _, e := PrepareID3(t.Context(), r, 3)
	if e != nil {
		t.Fatal(e)
	}
	r, _, e = Save(t.Context(), r, p, true)
	if e != nil {
		t.Fatal(e)
	}
	r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"DATE": {"2025"}}}, true)
	if e != nil {
		t.Fatal(e)
	}
	ext, e := taglib.ReadTags(path)
	if e != nil || !slices.Equal(ext["DATE"], []string{"2025"}) || !slices.Equal(ext["ARRANGER"], []string{"New"}) {
		t.Fatal(ext, e)
	}
	if _, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TRACKNUMBER": {"3/5"}, "TRACKTOTAL": {"6"}}}, true); e == nil {
		t.Fatal("conflicting totals permitted")
	}
}

func TestID3ConversionRefusesUnknown(t *testing.T) {
	body := []byte("XZZZ\x00\x00\x00\x02\x00\x00ab")
	path := fixture(t, "mp3", slices.Concat(append([]byte("ID3\x03\x00\x00"), syncBytes(len(body))...), body, mp3Fixture(8000)))
	r, e := Read(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = PrepareID3(t.Context(), r, 4); e == nil {
		t.Fatal("unsupported frame accepted")
	}
}
func TestMovementAliases(t *testing.T) {
	old := Tags{"MOVEMENTNAME": {"Allegro"}, "MOVEMENT": {"Adagio"}, "MOVEMENTNUMBER": {"2"}, "MOVEMENTCOUNT": {"4"}, "SHOWWORKMOVEMENT": {"1"}}
	read := mp4Fields(old, false)
	if !slices.Equal(read["MOVEMENT"], []string{"Allegro", "Adagio"}) || !read.ConflictingMetadata() || read.First("SHOWMOVEMENT") != "1" || read.First("MOVEMENTTOTAL") != "4" {
		t.Fatal(read)
	}
	p := Tags{"MOVEMENT": {"New"}, "MOVEMENTNUMBER": {"3"}, "MOVEMENTTOTAL": {"5"}}
	packed, err := packedNumbers(read, p, true)
	wire := mp4Fields(packed, true)
	if err != nil || wire.First("MOVEMENTNAME") != "New" || len(wire["MOVEMENT"]) != 0 || wire.First("MOVEMENTCOUNT") != "5" || wire.First("MOVEMENTNUMBER") != "3" {
		t.Fatal(wire, err)
	}
	id3, err := packedNumbers(read, p, false)
	if err != nil || id3.First("MOVEMENTNUMBER") != "3/5" || len(id3["MOVEMENTTOTAL"]) != 0 {
		t.Fatal(id3, err)
	}
}

func TestMP4NumberPairs(t *testing.T) {
	old := Tags{"TRACKNUMBER": {"3"}, "TRACKTOTAL": {"12"}}
	input := Patch{Tags: Tags{"TRACKNUMBER": {"07"}}}
	p, e := normalizeMP4Numbers(old, input)
	if e != nil || input.Tags.First("TRACKNUMBER") != "07" || old.First("TRACKNUMBER") != "3" {
		t.Fatal(input, old, e)
	}
	wire, e := packedNumbers(old, p.Tags, true)
	if e != nil || wire.First("TRACKNUMBER") != "7/12" || wire.First("TRACKTOTAL") != "" {
		t.Fatal(wire, e)
	}
	for _, v := range []string{"0", "abc", "32768", "-1"} {
		if _, e = normalizeMP4Numbers(old, Patch{Tags: Tags{"TRACKTOTAL": {v}}}); e == nil {
			t.Fatal("invalid total", v)
		}
	}
	partial, e := packedNumbers(old, Tags{"TRACKTOTAL": nil}, true)
	if e != nil || partial.First("TRACKNUMBER") != "3" || partial.First("TRACKTOTAL") != "" {
		t.Fatal(partial, e)
	}
}

func TestFLACAlternateTotals(t *testing.T) {
	b, e := editCommentBlock(nil, Patch{Tags: Tags{"TOTALTRACKS": {"10"}, "TOTALDISCS": {"1"}, "TRACKTOTAL": {"12"}}})
	if e != nil {
		t.Fatal(e)
	}
	r := Record{Tags: Tags{}}
	if e = comments(b[4:], &r, true); e != nil || !r.Tags.ConflictingValue("TRACKTOTAL") || r.Tags.First("DISCTOTAL") != "1" {
		t.Fatal(e, r.Tags)
	}
	b, e = editCommentBlock(b, Patch{Tags: Tags{"TRACKTOTAL": {"12"}}})
	if e != nil || bytes.Contains(b, []byte("TOTALTRACKS=")) || !bytes.Contains(b, []byte("TOTALDISCS=1")) {
		t.Fatal(e, string(b))
	}
}
