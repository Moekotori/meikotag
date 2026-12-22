package lyrics

import (
	"strings"
	"testing"
)

func TestMoreLyricFormats(t *testing.T) {
	const raw = "[1000,500](1000,220,0)春(1250,250,0)风\n[2000,500](2000,500,0)雨"
	for _, kind := range ExtraFormats() {
		t.Run(kind, func(t *testing.T) {
			out, e := Convert(raw, kind)
			if e != nil || !Supported("song."+Extension(kind)) || Detect(out) != kind {
				t.Fatalf("%s %v %s", Detect(out), e, out)
			}
			moved, e := Shift(out, 100)
			if e != nil {
				t.Fatal(e)
			}
			rows, _, e := readRows(moved)
			if e != nil || len(rows) != 2 || rows[0].Text != "春风" || rows[0].Start != 1100 || rows[0].End != 1600 || rows[1].Start != 2100 || rows[1].Text != "雨" {
				t.Fatal(e, rows, moved)
			}
			switch kind {
			case "TRC", "ASS", "LYS", "JSON3", "YTT", "LQE", "KSC", "SPL", "Lyrics JSON", "Lyrics YAML":
				w := rows[0].Words
				if len(w) != 2 || w[0].Start != 1100 || w[1].Start != 1350 || w[1].Text != "风" || kind != "JSON3" && kind != "YTT" && kind != "KSC" && w[0].End != 1320 {
					t.Fatal(w, moved)
				}
			}
			if _, err := Convert("无时间", kind); err == nil {
				t.Fatal("missing time")
			}
		})
	}
}
func TestKaraokeOverridesAndSubViewer(t *testing.T) {
	const raw = `Dialogue: 0,0:00:01.00,0:00:02.50,Main,,0,0,0,,{\an5\k10}{\kf20}a{\i1}b,{\ko30}c\N{\K40}d`
	book, e := OpenSheet(map[string][]string{Main: {raw}}, 0, Main)
	if e != nil || len(book.Cues) != 1 {
		t.Fatal(book, e)
	}
	c := book.Cues[0]
	if c.Text != "ab,c\nd" || len(c.Words) != 3 || c.Words[0].Start != 1100 || c.Words[0].Text != "ab," || c.Words[2].End != 2000 {
		t.Fatal(c)
	}
	for _, kind := range []string{"SUB", "ASS", "BCC", "LYL", "JSON3", "SBV"} {
		out, e := book.Render(kind)
		lines := Parse(out)
		if e != nil || len(lines) != 1 || lines[0].Text != c.Text {
			t.Fatal(kind, e, out, lines)
		}
	}
	if lines := Parse("[SUBTITLE]\n00:00:01.00,00:00:02.00\n夏[br]天"); len(lines) != 1 || lines[0].Text != "夏\n天" {
		t.Fatal(lines)
	}
	if Detect("1 2 3 唱") != "纯文本" {
		t.Fatal("incorrect label detection")
	}
	doc, e := ExportEcho(map[string][]string{Main: {raw}}, 0)
	if e != nil || !strings.Contains(doc, `"startMs": 1100`) {
		t.Fatal(doc, e)
	}
}
