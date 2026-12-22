package lyrics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEchoCompanionTimelines(t *testing.T) {
	for _, v := range []struct {
		kind, raw string
		words     int
	}{
		{"SPL", "[00:01.000]青[00:01.250]空[00:01.500]", 2},
		{"TRC", "[00:01.000]<250>青<250>空", 2},
		{"LYL", "[1000,1500]青空", 0},
		{"LYS", "[4]青(1000,250)空(1250,250)", 2},
		{"LQE", "[Lyricify Quick Export]\n[lyrics: format@Lyricify Syllable]\n[4]青(1000,250)空(1250,250)\n[7]啊(1300,70)\n[translation: format@LRC]\n[00:01]Sky", 2},
		{"KSC", "karaoke.add('00:01.000','00:01.500','青空','250,250');", 2},
		{"MPL2", "[10][15]青空", 0},
		{"SBV", "0:00:01.000,0:00:01.500\n青空", 0},
		{"SAMI", `<SAMI><BODY><SYNC Start=1000><P>青空<SYNC Start=1500><P>&nbsp;</BODY></SAMI>`, 0},
		{"JSON3", `{"events":[{"tStartMs":1000,"dDurationMs":500,"segs":[{"utf8":"青"},{"utf8":"空","tOffsetMs":250}]}]}`, 2},
		{"BCC", `{"body":[{"from":1.0,"to":1.5,"content":"青空"}],"misc":true}`, 0},
		{"YTT", `<timedtext><body><p t="1000" d="500"><s>青</s><s t="250">空</s></p></body></timedtext>`, 2},
		{"YTT", `<transcript><text start="1" dur="0.5">青空</text></transcript>`, 0},
		{"Lyrics YAML", "lines:\n  - text: '青空'\n    start_ms: 1000\n    end_ms: 1500\n    words:\n      - text: '青'\n        start_ms: 1000\n      - text: '空'\n        start_ms: 1250", 2},
		{"Lyrics JSON", `{"lines":[{"startMs":1000,"endMs":1500,"words":[{"startMs":1000,"text":"青"},{"startMs":1250,"text":"空"}]}]}`, 2},
	} {
		t.Run(v.kind, func(t *testing.T) {
			if got := Detect(v.raw); got != v.kind {
				t.Fatal(got)
			}
			moved, err := Shift(v.raw, 100)
			if err != nil {
				t.Fatal(err)
			}
			lines := Parse(moved)
			if len(lines) != 1 || lines[0].Start != 1100 || lines[0].End != 1600 || lines[0].Text != "青空" {
				t.Fatalf("moved %q -> %+v", moved, lines)
			}
			out, err := ExportEcho(map[string][]string{"LYRICS": {moved}}, 2500)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := readEcho(out)
			if err != nil || len(doc.Lines) != 1 || len(doc.Lines[0].Words) != v.words || *doc.Lines[0].End != 1600 {
				t.Fatal(out, err)
			}
			if v.words > 0 && *doc.Lines[0].Words[1].Time != 1350 {
				t.Fatal(out)
			}
			if v.kind == "LQE" && (doc.Lines[0].Translation != "Sky" || len(doc.Lines[0].Background) != 1 || doc.Lines[0].Agent != "v1") {
				t.Fatal(out)
			}
			if v.kind == "BCC" && !strings.Contains(moved, "misc") {
				t.Fatal(moved)
			}
		})
	}
}
func TestSidecarLookup(t *testing.T) {
	stem := filepath.Join(t.TempDir(), "[演奏] 01.夏")
	for _, suffix := range []string{"lrc", "echo-lyrics.json", "tlrc", "rlrc", "lyricsfile.yaml", "yaml", "png", "json", "xx.tmp", "sub", "lab"} {
		if err := os.WriteFile(stem+"."+suffix, []byte("source"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files := FindSidecars(t.Context(), stem+".flac")
	if len(files) != 7 || Companion(files[3]) != "LYRICS:TRANSLATION" || Companion(files[4]) != "LYRICS:ROMANIZATION" || !strings.HasSuffix(files[5], ".sub") || !strings.HasSuffix(files[6], ".lab") {
		t.Fatal(files)
	}
}
