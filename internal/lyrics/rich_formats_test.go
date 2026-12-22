package lyrics

import (
	"strings"
	"testing"
)

func TestWebVTTWordClock(t *testing.T) {
	src := "WEBVTT\n\nNOTE example <00:01.250>\n\nverse\n00:01.000 --> 00:02.000 align:start\n<v A><c.green>Hi &amp; </c><00:01.500>你<00:01.800><00:01.900>好</v>"
	out, err := Shift(src, 150)
	if err != nil || !strings.Contains(out, "NOTE example <00:01.250>") || !strings.Contains(out, "<00:00:01.650>") || !strings.Contains(out, "align:start") {
		t.Fatal(out, err)
	}
	for _, kind := range []string{"VTT", "TTML", "增强 LRC", "ASS", "YRC", EchoJSON} {
		raw, e := Convert(out, kind)
		rows, _, err := readRows(raw)
		if err != nil || e != nil || len(rows) != 1 || rows[0].Text != "Hi & 你好" || len(rows[0].Words) != 3 || rows[0].Words[1].Start != 1650 || rows[0].Words[1].End != 1950 || rows[0].Words[2].Start != 2050 {
			t.Fatal(kind, raw, rows, err, e)
		}
	}
}
func TestTTMLRichTiming(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-16"?>
<tt
 xmlns:ttp="http://www.w3.org/ns/ttml#parameter" xmlns:ttm="http://www.w3.org/ns/ttml#metadata" ttp:frameRate="25" ttp:tickRate="100">
<head><metadata><ttm:agent xml:id="v1" type="person"><ttm:name>明 &amp; 亮</ttm:name></ttm:agent></metadata></head>
<body><div song-part="Verse"><p begin="00:00:01:05" dur="100t" ttm:agent="v1"><span begin="30f" end="150t">青</span><span begin="1500ms" dur="0.7s">空</span><span ttm:role="x-translation">Blue<br/>sky</span><span ttm:role="x-bg">啊</span></p></div></body></tt>`
	raw, e := Shift(src, 100)
	if e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"原文", "TTML", EchoJSON} {
		out, err := Convert(raw, kind)
		rows, err2 := OpenSheet(map[string][]string{Main: {out}}, 0, Main)
		if err != nil || err2 != nil || len(rows.Cues) != 1 {
			t.Fatal(kind, err, err2, out)
		}
		c := rows.Cues[0]
		if c.Text != "青空" || c.AgentName != "明 & 亮" || c.Part != "Verse" || c.Translation != "Blue\nsky" || c.Backing != "啊" || c.Start != 1300 || c.End != 2300 || len(c.Words) != 2 || c.Words[1].Start != 1600 {
			t.Fatal(kind, c, out)
		}
		if p := Parse(out); len(p) != 1 || p[0].Text != "青空\nBlue\nsky" || p[0].End != 2300 {
			t.Fatal(p)
		}
		if lrc, e := Convert(out, "LRC"); e != nil || lrc != "[00:01.300]青空" {
			t.Fatal(lrc, e)
		}
	}
}
