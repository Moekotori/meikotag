package organize

import (
	"meikotag/internal/media"
	"slices"
	"strings"
	"testing"
)

func TestGridEmptyAndSplit(t *testing.T) {
	rows, err := ParseCells("\ufeff作曲\t编曲\r\n" + strings.Repeat("A\t\r\n", 10) + "\r\n\"C\nD\"\tE\r\n")
	if err != nil || len(rows) != 13 || rows[11][0] != "" || rows[12][0] != "C\nD" || rows[12][1] != "E" {
		t.Fatal(rows, err)
	}
	keys, err := CellColumns(rows[0])
	if err != nil || !slices.Equal(keys, []string{"COMPOSER", "ARRANGER"}) {
		t.Fatal(keys, err)
	}
	for _, k := range [][]string{{"作曲", "composer"}, {"@TIME"}, {"LYRICS"}, {""}} {
		if _, err := CellColumns(k); err == nil {
			t.Fatal("accepted", k)
		}
	}
	for _, text := range []string{"a\tb\nc\n", "\"open", "a\x00b", strings.Repeat("X\n", 2002)} {
		if _, err := ParseCells(text); err == nil {
			t.Fatal("accepted", len(text))
		}
	}
	empty, err := CellPatch(media.Tags{"COMPOSER": {"A"}}, media.Tags{"COMPOSER": nil, "ARRANGER": {"X"}}, true)
	if err != nil || len(empty.Tags) != 1 || empty.Tags.First("ARRANGER") != "X" {
		t.Fatal(empty, err)
	}
	o := SplitOptions{Credit: true, Disc: true, Version: true, CreditField: "FEATURING", VersionField: "VERSION"}
	if err := o.Check(); err != nil {
		t.Fatal(err)
	}
	before := media.Tags{"TITLE": {"夜航 (Live)"}, "ARTIST": {"A feat. B"}, "ALBUM": {"Y - Disc 02"}}
	p, note, err := o.Propose(before)
	for k, v := range map[string]string{"TITLE": "夜航", "ARTIST": "A", "ALBUM": "Y", "DISCNUMBER": "2", "FEATURING": "B", "VERSION": "Live"} {
		if p.Tags.First(k) != v || err != nil || note != "" {
			t.Fatal(k, p, note, err)
		}
	}
	o.Keep = true
	double, _, err := o.Propose(media.Tags{"TITLE": {"夜航 (feat. B) (Live)"}})
	if err != nil || double.Tags.First("FEATURING") != "B" || double.Tags.First("VERSION") != "Live" || len(double.Tags["TITLE"]) != 0 {
		t.Fatal(double, err)
	}
	before["FEATURING"] = []string{"C"}
	p, note, err = o.Propose(before)
	if err != nil || note == "" || len(p.Tags) != 2 || p.Tags.First("VERSION") != "Live" || p.Tags.First("DISCNUMBER") != "2" {
		t.Fatal(p, note, err)
	}
}
