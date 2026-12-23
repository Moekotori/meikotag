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

func TestMixedTimedText(t *testing.T) {
	for _, tc := range []struct {
		kind, source, text string
		second             int64
	}{
		{"YTT", `<timedtext><body><p t="1000" d="2000">前<s>甲</s> &amp; <s t="250">乙</s>后<br/>行</p></body></timedtext>`, "前甲 & 乙后\n行", 1250},
		{"YTT", `<timedtext><body><p data-t="8" t = "1000" d = "2000"><s>A</s> <s t = "250">B</s>!</p></body></timedtext>`, "A B!", 1250},
		{"TRC", "[00:01.000]前<250>甲<250>乙", "前甲乙", 1250},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			for _, delta := range []int64{0, 150} {
				raw := tc.source
				if delta > 0 {
					var err error
					raw, err = Shift(raw, delta)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(tc.source, "data-t") && !strings.Contains(raw, `data-t="8"`) {
						t.Fatal("modified private attribute", raw)
					}
				}
				rows := PreviewCues(raw, "")
				if len(rows) != 1 || rows[0].Text != tc.text || rows[0].Start != 1000+delta || len(rows[0].Words) != 2 || rows[0].Words[1].Start != tc.second+delta || WordText(rows[0].Words) != tc.text {
					t.Fatalf("preview lost text or timing: %+v", rows)
				}
				encoded, err := ExportEcho(map[string][]string{Main: {raw}}, 4000)
				if err != nil {
					t.Fatal(err)
				}
				doc, err := readEcho(encoded)
				if err != nil || len(doc.Lines) != 1 || doc.Lines[0].Text != tc.text {
					t.Fatal("export lost text", encoded, err)
				}
			}
		})
	}
}

func TestEchoTrackOverlay(t *testing.T) {
	const vocal = "[4]青(1000,250)空(1250,250)\n[7]啊(1300,70)\n[8]哦(1350,90)"
	got, err := ExportEcho(map[string][]string{Main: {vocal}, Trans: {"[00:01.000]Sky"}}, 3000)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := readEcho(got)
	if err != nil || len(doc.Lines) != 1 {
		t.Fatal(got, err)
	}
	line := doc.Lines[0]
	if line.Agent != "v1" || line.Translation != "Sky" || len(line.Background) != 2 || line.Background[1].Text != "哦" ||
		len(line.Words) != 2 || clockOf(line.Words[1].Time, 0) != 1250 {
		t.Error("lost backing vocals or word timing", got)
	}
	if _, err := ExportEcho(map[string][]string{Main: {vocal}, Word: {"[00:01.000]<00:01.000>冲突"}}, 3000); err == nil {
		t.Fatal("word timing for unrelated text")
	}
}

func TestEchoOriginalKeepsVoices(t *testing.T) {
	const raw = `{"schema":"echo.lyrics","version":1,"offsetMs":100,"lines":[{"timeMs":1100,"agentId":"a","text":"甲","backgroundVocals":[{"timeMs":1300,"text":"和"}]},{"timeMs":1100,"agentId":"b","text":"乙"}]}`
	split, err := EchoTracks(raw)
	if err != nil {
		t.Fatal(err)
	}
	split["LYRICS:ECHO"] = []string{raw}
	got, err := ExportEcho(split, 3000)
	if err != nil || got != raw {
		t.Fatal("changed original voices or timing", got, err)
	}
	split[Trans] = []string{"[00:01.000]A"}
	if _, err := ExportEcho(split, 3000); err == nil {
		t.Fatal("guessed which singer should receive the edit")
	}
}

func TestRepeatedCueLanes(t *testing.T) {
	const plain = "[00:01.000]甲\n[00:01.000]乙"
	const translated = "[00:01.000]A\n[00:01.000]B"
	for _, kind := range []string{"tracks", "LQE"} {
		tags := map[string][]string{Main: {plain}, Trans: {translated}, Roman: {"[00:01.000]jia"}}
		if kind == "LQE" {
			tags = map[string][]string{Main: {"[Lyricify Quick Export]\n[translation: format@LRC]\n" + translated + "\n[lyrics: format@LRC]\n" + plain + "\n[pronunciation: format@LRC]\n[00:01.000]jia"}}
		}
		sheet, err := OpenSheet(tags, 3000, Main)
		if err != nil || len(sheet.Cues) != 2 || sheet.Cues[0].Translation != "A" || sheet.Cues[1].Translation != "B" || sheet.Cues[0].Roman != "jia" || sheet.Cues[1].Roman != "" {
			t.Errorf("%s editor: %+v %v", kind, sheet, err)
		}
		raw, err := ExportEcho(tags, 3000)
		if err != nil {
			t.Error(kind, err)
			continue
		}
		d, err := readEcho(raw)
		if err != nil || len(d.Lines) != 2 || d.Lines[0].Translation != "A" || d.Lines[1].Translation != "B" || d.Lines[0].Roman != "jia" || d.Lines[1].Roman != "" {
			t.Error(kind, raw, err)
		}
	}
	const words = "[00:01.000]<00:01.000>甲<00:01.200>\n[00:01.000]<00:01.050>乙<00:01.300>"
	for _, tags := range []map[string][]string{{Main: {plain}, Word: {words}}, {Main: {words}}, {Word: {words}}} {
		raw, err := ExportEcho(tags, 3000)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := readEcho(raw)
		if err != nil || len(doc.Lines) != 2 || doc.Lines[0].wordText() != "甲" || doc.Lines[1].wordText() != "乙" || clockOf(doc.Lines[1].Words[0].Time, 0) != 1050 {
			t.Error("word timing", raw, err)
		}
	}
	if _, err := ExportEcho(map[string][]string{Main: {plain}, Word: {words + "\n[00:01.000]<00:01.400>丙"}}, 3000); err == nil {
		t.Fatal("extra word timing silently overwritten")
	}
	if _, err := ExportEcho(map[string][]string{Main: {plain}, Trans: {translated + "\n[00:01.000]C"}}, 3000); err == nil {
		t.Fatal("extra translation silently overwritten")
	}
}

func BenchmarkTRCLine(b *testing.B) {
	for _, tc := range []struct {
		name  string
		words int
	}{{"Normal", 12}, {"Long", 1024}} {
		b.Run(tc.name, func(b *testing.B) {
			raw := "[00:01.000]" + strings.Repeat("<30>字", tc.words)
			b.ReportAllocs()
			for b.Loop() {
				lines := structured("TRC", raw)
				if len(lines) != 1 || len(lines[0].Words) != tc.words {
					b.Fatal("wrong word count")
				}
			}
		})
	}
}
