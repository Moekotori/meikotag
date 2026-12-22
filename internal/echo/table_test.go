package echo

import (
	"reflect"
	"strings"
	"testing"

	"meikotag/internal/media"
)

func TestTableV2(t *testing.T) {
	tags := media.Tags{
		"ARTIST": {"两人；组合", `姓\名`, "A/B"},
		"TITLE":  {"曲名\t\"B\""}, "LYRICIST": {"作词者"}, "TRACKNUMBER": {"03/10"},
		"DISCNUMBER": {"1/2"}, "DATE": {"2024-02-29"}, "BPM": {"124.25"},
		"COMMENT": {"x\ny"}, "LYRICS": {"[01:11.234]A\n[02:01.00]B"},
	}
	data, err := EncodeTable([]TableRow{{"1234", "冬.flac", tags}}, true)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := DecodeTable(append([]byte("\ufeff"), data...))
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	r := rows[0]
	if r.ID != "1234" || r.Filename != "冬.flac" || r.Tags.First("TRACKTOTAL") != "10" || r.Tags.First("DISCNUMBER") != "1" {
		t.Fatal(r)
	}
	before := media.Record{Summary: media.Summary{Format: "WAV"}}
	if p := r.Patch(before); !reflect.DeepEqual(p.Tags, tags) {
		t.Fatalf("round trip: %+v", p)
	}
	without, err := EncodeTable(rows, false)
	if err != nil || strings.Contains(string(without), "[01:11") || !strings.Contains(string(without), "作词者") {
		t.Fatal(string(without), err)
	}
	csv, err := DecodeTable([]byte("filename,artist,album,track,year\nx.mp3,AA；BB,,1/12,2026\n"))
	if err != nil || len(csv) != 1 || len(csv[0].Tags["ARTIST"]) != 2 || csv[0].Tags["ALBUM"] != nil || csv[0].Tags.First("TRACKTOTAL") != "12" {
		t.Fatal(csv, err)
	}
}
func TestTableRejectUnsafeRows(t *testing.T) {
	for _, data := range []string{
		"trackId,title,title\n1,a,b",
		"filename,artist\n../other.mp3,band",
		"trackId,title,echoTagFormat\n1,changed,3",
		"trackId,date\n1,2026-02-29",
		"trackId,track,totalTracks\n1,9,5",
		"trackId,bpm\n1,NaN",
		"trackId,artist\n" + strings.Repeat("1,b\n", 201),
		"title,artist\nname,person",
	} {
		if _, err := DecodeTable([]byte(data)); err == nil {
			t.Errorf("accepted %q", data[:min(len(data), 70)])
		}
	}
}
