package lyrics

import (
	"strings"
	"testing"
)

func TestJSONTimelineFields(t *testing.T) {
	const raw = `{"lyrics":{"lines":[{"startTimeMs":"1000","endTimeMs":"0","words":"夜空","flags":{"startTimeMs":205}},{"startTimeMs":"1300","endTimeMs":"1510","words":"星"}]}, "extra" : {"startTimeMs" : 5e1, "words":"ok"}}`
	v, err := Shift(raw, 70)
	if err != nil || !strings.Contains(v, `"startTimeMs":"1070","endTimeMs":"0"`) || !strings.Contains(v, `"flags":{"startTimeMs":205}`) || !strings.HasSuffix(v, `"extra" : {"startTimeMs" : 5e1, "words":"ok"}}`) {
		t.Fatalf("%v  %s", err, v)
	}
	rows, _, e := readRows(v)
	if e != nil || len(rows) != 2 || rows[0].Text != "夜空" || rows[0].Start != 1070 || rows[0].End != 0 || rows[1].End != 1580 {
		t.Fatal(e, rows)
	}
	for _, raw := range []string{`{"body":[{"from":1e0,"to":2.5,"content":"hey"}],"extra":{"from":100}}`, `{"events":[{"tStartMs":1000,"segs":[{"utf8":"hey","tOffsetMs":25}]}],"extra":{"tStartMs":100}}`} {
		v, err := Shift(raw, -125)
		rows := Parse(v)
		if err != nil || len(rows) != 1 || rows[0].Start != 875 || !strings.HasSuffix(v, ":100}}") {
			t.Fatal(v, err, rows)
		}
	}
}
func TestBundledLyrics(t *testing.T) {
	const raw = `{"lrc":{"lyric":"[00:01,000]春风"},"tlyric":{"lyric":"[00:01.000]breeze"},"yrc":{"lyric":"[1000,700](1000,300,2)春(1300,400,1)风"},"romalrc":{"lyric":"[00:01]chun feng"},"extra":{"lyric":"[00:00]untouched"}}`
	shifted, e := Shift(raw, 150)
	if e != nil || Detect(shifted) != bundleJSON || !strings.Contains(shifted, "[00:00]untouched") {
		t.Fatal(e, shifted)
	}
	for _, target := range []string{EchoJSON, "Lyrics JSON", "Lyrics YAML", "LQE", "TTML"} {
		text, e := Convert(shifted, target)
		c, _, err := readRows(text)
		if err != nil || e != nil || len(c) != 1 || c[0].Start != 1150 || c[0].End != 1850 || c[0].Text != "春风" || c[0].Translation != "breeze" || c[0].Roman != "chun feng" || len(c[0].Words) != 2 || c[0].Words[1].Start != 1450 {
			t.Fatal(target, e, err, c, text)
		}
	}
	if v, e := Convert(`{"syncedLyrics":"[00:00.500]初雪","plainLyrics":"初雪"}`, "TXT"); e != nil || v != "初雪" {
		t.Fatal(v, e)
	}
	if _, e := Convert(`{"lrc":{"lyric":"[00:01]夏"},"tlyric":{"lyric":"[00:09]summer"}}`, "TTML"); e == nil {
		t.Fatal("unmatched translation discarded")
	}
}
func TestMicroDVDFrameShift(t *testing.T) {
	src := "{1}{1}25.00\n{25}{50}{y:i}春|风\n{60}{}雨"
	moved, e := Shift(src, 200)
	got := Parse(moved)
	if e != nil || !strings.HasPrefix(moved, "{1}{1}25.00\n{30}{55}") || len(got) != 2 || got[0].Text != "春\n风" || got[0].Start != 1200 || got[1].Start != 2600 || got[1].End != 0 {
		t.Fatal(e, moved, got)
	}
	if _, e := Shift(src, 1); e == nil {
		t.Fatal("sub-frame shift")
	}
}
