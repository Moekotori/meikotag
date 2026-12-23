package lyrics

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestSheetFormats(t *testing.T) {
	raw := "[ar:海岸]\n[offset:100]\n[00:01.100]海と光\n[00:04.100]Second verse"
	s, e := OpenSheet(map[string][]string{Main: {raw}, Trans: {"[00:01.000]Sea"}}, 8000, Main)
	if e != nil || len(s.Cues) != 2 || s.Cues[0].Start != 1000 || s.Cues[0].Translation != "Sea" {
		t.Fatal(s, e)
	}
	if e = s.Segment(0, true, 0); e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{EchoJSON, "TTML", "增强 LRC", "YRC", "QRC", "KRC", "SRT", "VTT"} {
		t.Run(kind, func(t *testing.T) {
			out, e := s.Render(kind)
			if e != nil {
				t.Fatal(e)
			}
			q, e := OpenSheet(map[string][]string{Main: {out}}, 8000, Main)
			if e != nil || len(q.Cues) != 2 || q.Cues[0].Text != "海と光" || q.Cues[1].Start != 4000 {
				t.Fatalf("%s : %+v, %v", out, q, e)
			}
			if kind == "SRT" || kind == "VTT" {
				return
			}
			if len(q.Cues[0].Words) != 3 || q.Cues[0].Words[1].Start != 2000 || q.Cues[0].Words[2].End != 4000 {
				t.Fatal(kind, q.Cues[0], out)
			}
			if (kind == "TTML" || kind == EchoJSON) && q.Cues[0].Translation != "Sea" {
				t.Fatal(kind, q.Cues[0])
			}
		})
	}
	p, e := s.Patch()
	if e != nil || len(p) != 1 || tagValue(p, Word) == "" {
		t.Fatal(p, e)
	}
	q := s.Clone()
	if e = q.Shift(0, 2, 75); e != nil {
		t.Fatal(e)
	}
	q.Cues[0].Set(Main, "風と光")
	if q.Cues[0].Words[0].Text != "風" || s.Cues[0].Words[0].Text != "海" || s.Cues[0].Words[0].Start != 1000 {
		t.Fatal(q, s)
	}
	p, e = q.Patch()
	if e != nil || !strings.Contains(p[Trans][0], "01.075") || !strings.Contains(p[Main][0], "[ar:海岸]") {
		t.Fatal(p, e)
	}
	if e = q.Split(0, 1); e != nil {
		t.Fatal(e)
	}
	if len(q.Cues) != 3 || q.Cues[1].Start != 2075 || q.Cues[0].Translation != "Sea" {
		t.Fatal(q.Cues)
	}
	if e = q.Join(0); e != nil || q.Cues[0].Text != "風と光" || len(q.Cues[0].Words) != 3 {
		t.Fatal(q.Cues, e)
	}
}
func TestSheetEchoRetainsParts(t *testing.T) {
	const raw = `{"schema":"echo.lyrics","version":1,"private":{"rating":7},"offsetMs":100,"lines":[{"timeMs":1200,"text":"海","words":[{"text":"海","startMs":1300,"endMs":1800,"id":"wordA"}],"agentId":"v1","songPart":"verse","romanization":"umi","romanizationWords":[{"text":"umi","startMs":1320}],"backgroundVocals":[{"text":"ah","timeMs":1400,"words":[{"text":"ah","startMs":1420}]}],"alternateTexts":[{"language":"zh","text":"海洋"}]}]}`
	s, e := OpenSheet(map[string][]string{Main: {raw}}, 8000, Main)
	if e != nil || s.Cues[0].Backing != "ah" || s.Cues[0].Part != "verse" {
		t.Fatal(s, e)
	}
	if p, e := s.Patch(); e != nil || len(p) != 0 {
		t.Fatal(p, e)
	}
	s.Cues[0].Translation = "sea"
	if e = s.Shift(0, 1, 300); e != nil {
		t.Fatal(e)
	}
	p, e := s.Patch()
	if e != nil {
		t.Fatal(e)
	}
	out := tagValue(p, Main)
	for _, want := range []string{`"timeMs":1500`, `"timeMs":1700`, `"startMs":1600`, `"startMs":1720`, `"startMs":1620`, `"id":"wordA"`, `"translation":"sea"`, `"rating":7`, "海洋"} {
		if !json.Valid([]byte(out)) || !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
}
func TestSheetConvertKeepsEmbeddedTracks(t *testing.T) {
	raw := `{"schema":"echo.lyrics","version":1,"lines":[{"timeMs":1000,"text":"蓝天","agentName":"M","translation":"sky","words":[{"startMs":1000,"endMs":1200,"text":"蓝"},{"startMs":1200,"endMs":1900,"text":"天"}]}]}`
	s, err := OpenSheet(map[string][]string{Main: {raw}}, 2000, Main)
	if err != nil {
		t.Fatal(err)
	}
	if s.Lanes()[Trans] != "[00:01.000]sky" {
		t.Fatal(s.Lanes())
	}
	s.Mode = Separated
	p, err := s.Patch()
	if err != nil || tagValue(p, Word) != "[00:01.000]<00:01.000>蓝<00:01.200>天<00:01.900>" || tagValue(p, Trans) != "[00:01.000]sky" {
		t.Fatal(p, err)
	}
	doc, err := buildEcho(p, 2000)
	if err != nil || !strings.Contains(doc, `"agentName":"M"`) {
		t.Fatal(doc, err)
	}
	p[Word] = []string{"[00:00.500]<00:00.500>其它"}
	s, err = OpenSheet(p, 2000, Main)
	if err != nil || !s.Blocked(Word) {
		t.Fatal(s, err)
	}
	s.Cues[0].Words = slices.Clone(s.Cues[0].Words)
	s.Cues[0].Words[1].End = 1810
	if _, err := s.Patch(); err == nil {
		t.Fatal("an edited word lane could have been discarded")
	}
	s.Mode = "增强 LRC"
	if p, err := s.Patch(); err != nil || len(p[Word]) != 0 || !strings.Contains(tagValue(p, Main), "01.810") {
		t.Fatal(p, err)
	}
}

func TestSheetPreserveUnmatchedTracks(t *testing.T) {
	tags := map[string][]string{Main: {"[00:01.000]A\n[00:02.000]B", "other-language"}, Trans: {"[00:01.000]译文"}, Roman: {"[00:00.010]off"}}
	s, e := OpenSheet(tags, 4000, Main)
	if e != nil || !s.Blocked(Roman) {
		t.Fatal(s, e)
	}
	next, e := s.ReplaceMain("[00:01.000]D\n[00:02.000]E")
	if e != nil || next.Cues[0].Translation != "译文" {
		t.Fatal(next, e)
	}
	p, e := next.Patch()
	if e != nil || p[Main][1] != "other-language" || p[Roman] != nil || p[Trans] != nil {
		t.Fatal(p, e)
	}
	if err := next.Attach(Roman, tags[Roman][0], true); err != nil || next.Cues[0].Roman != "off" || len(next.Notes) > 0 {
		t.Fatal(next, err)
	}
	if got := Pieces("Á👩‍🎤海", true); !slices.Equal(got, []string{"Á", "👩‍🎤", "海"}) {
		t.Fatal(got)
	}
	for _, v := range []string{"00:60.00", "abc", "1:98:00", "-55"} {
		if _, err := ReadTime(v); err == nil {
			t.Fatal(v)
		}
	}
}

func TestSheetAttachIsAtomic(t *testing.T) {
	book, err := OpenSheet(nil, 3000, Main)
	if err != nil {
		t.Fatal(err)
	}
	book.Cues = nil
	if err := book.Attach(Word, "[00:01.000]<00:01.000>甲\n[00:02.000]乙", false); err == nil || len(book.Cues) != 0 {
		t.Fatalf("failed import left rows behind: %+v, err %v", book.Cues, err)
	}
	if err := book.Attach(Word, "[00:03.000]<00:03.000>重试", false); err != nil || len(book.Cues) != 1 || book.Cues[0].Text != "重试" {
		t.Fatal(book.Cues, err)
	}
}
