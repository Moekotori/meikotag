package organize

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"meikotag/internal/media"
)

func collectionSong(path, title string) Song {
	return Identify(media.Summary{Path: path, Title: title, Artist: "空色", Album: "星空", Millis: 224000}, nil)
}

func TestHealthRejectsConflictingTotals(t *testing.T) {
	h := Health{}
	h.Check(0, media.Record{Summary: media.Summary{Album: "A"}, Tags: media.Tags{
		"TRACKNUMBER": {"1"}, "TRACKTOTAL": {"10", "12"}, "COMPILATION": {"0", "1"}, "DISCOGS_RELEASE_ID": {"1", "2"},
	}}, false)
	result, err := h.Results(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range result {
		found[f.Kind] = true
	}
	if !found["轨号异常"] || !found["发行信息冲突"] || !found["标识冲突"] || found["疑似缺轨"] {
		t.Fatal(result)
	}
}

func TestCollectionEvidence(t *testing.T) {
	a, b := collectionSong("a", "Summer Sky"), collectionSong("b", "Summer Sky")
	live := collectionSong("c", "Summer Sky (Live)")
	other := b
	other.Path = "alt"
	other.Album = "Single"
	other.album = "single"
	dup, err := Duplicates(t.Context(), []Song{a, b, live, other}, nil)
	if err != nil || len(dup) != 3 || dup[0].Kind != LikelyCopies || dup[1].Kind != Editions || dup[2].Kind != Releases {
		t.Fatal(dup, err)
	}
	check := func(want string, songs ...Song) {
		t.Helper()
		f, e := Transfers(t.Context(), songs, 1)
		if e != nil || len(f) != 1 || f[0].Kind != want {
			t.Fatal(want, f, e)
		}
	}
	check(Reliable, a, b)
	check(Verify, a, b, b)
	check(Editions, a, live)
	check(Releases, a, other)
	check(Unpaired, a, a)
	b.Millis += 600
	check(Verify, a, b)
	b.Millis += 5000
	check(Editions, a, b)
	a.ISRC = "a"
	b.ISRC = "b"
	check(Editions, a, b)
	c := collectionSong("c", "海")
	d := collectionSong("d", "海")
	f, e := Transfers(t.Context(), []Song{a, c, d}, 2)
	if e != nil || f[0].Kind != Unpaired || f[1].Kind != Reliable || f[1].Members[1] != 2 {
		t.Fatal(f, e)
	}
	f, e = Transfers(t.Context(), []Song{c, c, d}, 2)
	if e != nil || f[0].Kind != Verify || f[1].Kind != Verify {
		t.Fatal(f, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = Transfers(ctx, []Song{c, d}, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCollectionTransferFields(t *testing.T) {
	src := media.Record{Tags: media.Tags{"GENRE": {"City Pop"}, "RATING": {"5"}, "ARTIST": {"A", "B"}, "COMMENT": {"old"}, "REPLAYGAIN_TRACK_GAIN": {"-5"}, "MUSICBRAINZ_TRACKID": {"conflict"}, "LYRICS": {"orig"}}}
	dst := media.Record{Tags: media.Tags{"RATING": {"4"}, "COMMENT": {"draft"}, "LYRICS": {"local"}}}
	draft := media.Patch{Tags: media.Tags{"COMMENT": {"draft"}}}
	opt := TransferOptions{Text: true, Personal: true, Lyrics: true}
	p, e := opt.Propose(src, dst, draft)
	if e != nil || len(p.Tags) != 2 || len(p.Tags["ARTIST"]) != 2 || p.Tags.First("GENRE") == "" {
		t.Fatal(e, p)
	}
	opt.Overwrite = true
	p, e = opt.Propose(src, dst, draft)
	if e != nil || len(p.Tags) != 4 || p.Tags.First("RATING") != "5" || p.Tags.First("LYRICS") != "orig" {
		t.Fatal(e, p)
	}
}
func TestCollectionHealth(t *testing.T) {
	var h Health
	for i, n := range []string{"1/3", "3/3", "1/2", "1/2"} {
		disc := i/2 + 1
		tags := media.Tags{"TRACKNUMBER": {n}, "DISCNUMBER": {fmt.Sprintf("%d/3", disc)}, "LYRICS": {"[00:09.20]test"}}
		h.Check(i, media.Record{Summary: media.Summary{Path: filepath.Join("record", fmt.Sprintf("CD%d", disc), "file.flac"), Album: "summer", Title: "Hello", Artist: "A", Millis: 2000, HasLyrics: true}, Tags: tags}, true)
	}
	rows, e := h.Results(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.Kind]++
		if row.Kind == "疑似缺轨" && (!strings.Contains(row.Note, "2 轨") || len(row.Members) != 4) {
			t.Fatal(row)
		}
	}
	if counts["疑似缺轨"] != 1 || counts["轨号重复"] != 1 || counts["疑似缺碟"] != 1 || counts["歌词异常"] != 4 {
		t.Fatal(rows)
	}
}

func BenchmarkCollectionPairs(b *testing.B) {
	const n = 10000
	songs := make([]Song, n*2)
	for i := range n {
		name := fmt.Sprintf("track %d", i)
		songs[i] = collectionSong("new/"+name, name)
		songs[len(songs)-1-i] = collectionSong("old/"+name, name)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		results, err := Transfers(b.Context(), songs, n)
		if err != nil || len(results) != n || results[0].Kind != Reliable || results[n-1].Kind != Reliable {
			b.Fatal(err)
		}
	}
}

func TestDuplicateEditions(t *testing.T) {
	a := collectionSong("original", "归途")
	for _, suffix := range []string{"Live", "Cover", "Karaoke", "Inst.", "Remix", "Demo", "Nightcore", "不插电", "纯音乐", "翻唱", "重制版", "伴奏", "现场版", "Acoustic", "Unplugged", "カラオケ", "2021 Remaster", "Live at Tokyo"} {
		b := collectionSong("alternative", "归途 ("+suffix+")")
		songs := []Song{a, b}
		rows, err := Duplicates(t.Context(), songs, nil)
		if err != nil || len(rows) != 1 || rows[0].Kind != Editions {
			t.Errorf("duplicates %s: %v %v", suffix, rows, err)
		}
		rows, err = Transfers(t.Context(), songs, 1)
		if err != nil || len(rows) != 1 || rows[0].Kind != Editions {
			t.Errorf("transfer %s: %v %v", suffix, rows, err)
		}
	}
}
