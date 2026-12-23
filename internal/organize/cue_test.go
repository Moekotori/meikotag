package organize

import (
	"strings"
	"testing"

	"meikotag/internal/charset"
)

func TestCueSheetAndDelimited(t *testing.T) {
	src := "REM GENRE Rock\r\nREM DATE 1998\r\nPERFORMER \"Artist\"\r\nTITLE \"专辑\"\r\nFILE \"one.wav\" WAVE\r\n TRACK 01 AUDIO\r\n TITLE \"夜 03:24\"\r\n INDEX 01 00:00:00\r\n TRACK 02 AUDIO\r\n TITLE \"风\"\r\n PERFORMER \"歌手\"\r\n ISRC CNAAA1234567\r\n INDEX 00 02:30:00\r\n INDEX 01 02:31:15\r\nFILE \"two.wav\" WAVE\r\n TRACK 03 AUDIO\r\n TITLE \"月\"\r\n INDEX 01 00:00:00\r\n"
	tracks, err := Parse(src)
	if err != nil || len(tracks) != 3 || tracks[0].Millis != 151200 || tracks[1].Millis != 0 || tracks[0].Tags.First("TITLE") != "夜 03:24" || tracks[1].Tags.First("ALBUMARTIST") != "Artist" || tracks[1].Tags.First("ARTIST") != "歌手" || tracks[2].Tags.First("ARTIST") != "Artist" || tracks[2].Tags.First("ALBUM") != "专辑" || tracks[2].Tags.First("TRACKNUMBER") != "3" {
		t.Fatal(tracks, err)
	}
	if _, e := Parse(strings.Replace(src, "02:31:15", "02:31:75", 1)); e == nil {
		t.Fatal("invalid CD frame")
	}
	for _, sep := range []string{",", ";", "\t"} {
		rows, e := Parse("track" + sep + "title" + sep + "artist\r\n02" + sep + "\"Dawn, 05:10\"" + sep + "\"A \"\"B\"\"\"\r\n")
		if e != nil || len(rows) != 1 || rows[0].Tags.First("TITLE") != "Dawn, 05:10" || rows[0].Tags.First("ARTIST") != "A \"B\"" {
			t.Fatal(rows, e)
		}
	}
	if _, e := Parse("title,artist\n\"broken,a\n"); e == nil {
		t.Fatal("bad CSV")
	}
	rows, err := Parse("track\ttitle\tartist\talbum\n\tNight\t\tOcean\n")
	if err != nil || len(rows) != 1 || rows[0].Tags.First("TITLE") != "Night" || rows[0].Tags.First("ARTIST") != "" || rows[0].Tags.First("ALBUM") != "Ocean" {
		t.Fatal(rows, err)
	}
}

func TestMoreReversibleRepairs(t *testing.T) {
	for name, s := range map[string]string{"CP1256": "أغنية", "windows-1253": "μουσική", "CP866": "Песня", "ISO-8859-2": "Příběh", "KOI8-U": "Україна", "Mac Roman": "Café", "Windows-874": "เพลง", "ISO-2022-JP": "日本語"} {
		raw, e := charset.Codec(name).NewEncoder().String(s)
		wrong, _ := charset.Codec("Latin-1").NewDecoder().String(raw)
		got, err := Recode(wrong, "Latin-1", name)
		if e != nil || err != nil || got != s {
			t.Fatal(name, e, err, got)
		}
	}
}
