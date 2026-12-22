package lyrics

import (
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestTimeFormats(t *testing.T) {
	for _, v := range []struct {
		source, kind string
		at           int64
	}{
		{"[00:01.23]潮", "LRC", 1230},
		{"[00:01.234]<00:01.234>潮<00:01.6>", "增强 LRC", 1234},
		{"[1350,1234](1350,150,0)潮", "YRC", 1350},
		{"[1350,1234]潮(1350,150)", "QRC", 1350},
		{"[1530,1500]<0,1234,0>潮", "KRC", 1530},
		{"1\n00:01:03,250 --> 00:01:05,230\n潮", "SRT", 63250},
		{"WEBVTT\n\n01:04.500 --> 01:06.123\n潮", "VTT", 64500},
		{"Dialogue: 0,0:00:02.30,0:00:04.00,Main,,0,0,0,,潮", "ASS", 2300},
		{`<tt><body><p begin="1.23s" end="2400ms"><span begin="1.23s">潮</span></p></body></tt>`, "TTML", 1230},
	} {
		t.Run(v.kind, func(t *testing.T) {
			if got := Detect(v.source); got != v.kind {
				t.Fatalf("got %s", got)
			}
			doc, err := Decode([]byte(v.source), "")
			if err != nil || doc.Text != v.source {
				t.Fatal(doc, err)
			}
			shifted, e := Shift(doc.Text, 100)
			if e != nil {
				t.Fatal(e)
			}
			lines := Parse(shifted)
			if len(lines) != 1 || lines[0].Start != v.at+100 || lines[0].Text != "潮" {
				t.Fatalf("%q -> %v", shifted, lines)
			}
			if v.kind == "KRC" && !strings.Contains(shifted, "<0,1234,0>") {
				t.Fatal("modified relative word timing")
			}
			for _, kind := range []string{"LRC", "VTT", "SRT", "TTML"} {
				dst, e := Convert(doc.Text, kind)
				if e != nil {
					t.Fatal(e)
				}
				res := Parse(dst)
				if len(res) != 1 || res[0].Start != v.at || res[0].Text != "潮" {
					t.Fatalf("convert %q to %s got %q", doc.Text, kind, dst)
				}
			}
		})
	}
}
func TestEchoDocument(t *testing.T) {
	raw := `{"schema":"echo.lyrics","version":1,"offsetMs":100,"lines":[{"timeMs":1200,"text":"海","endMs":1900,"translation":"sea","words":[{"text":"海","startMs":1350,"endMs":1820}],"backgroundVocals":[{"timeMs":1300,"text":"oh"}],"agentId":"lead","alternateTexts":[{"text":"蓝","role":"phonetic"}]}]}`
	if v := Parse(raw); len(v) != 1 || v[0].Start != 1100 || v[0].End != 1800 {
		t.Fatal(v)
	}
	shifted, e := Shift(raw, -50)
	if e != nil || !strings.Contains(shifted, "backgroundVocals") || !strings.Contains(shifted, "lead") || !strings.Contains(shifted, "phonetic") {
		t.Fatal(e, shifted)
	}
	tracks, e := EchoTracks(shifted)
	if e != nil {
		t.Fatal(e)
	}
	if tracks["LYRICS:WORD"][0] != "[00:01.050]<00:01.200>海<00:01.670>" || tracks["LYRICS:TRANSLATION"][0] != "[00:01.050]sea" {
		t.Fatal(tracks)
	}
	got, e := ExportEcho(tracks, 5600)
	if e != nil || !json.Valid([]byte(got)) {
		t.Fatal(got, e)
	}
	rebuilt, e := EchoTracks(got)
	if e != nil || rebuilt["LYRICS:WORD"][0] != tracks["LYRICS:WORD"][0] {
		t.Fatal(rebuilt, e)
	}
	tracks["LYRICS:ECHO"] = []string{shifted}
	if out, e := ExportEcho(tracks, 5600); e != nil || out != shifted {
		t.Fatalf("unexpected original change %v", e)
	}
	tracks["LYRICS:TRANSLATION"] = []string{"[00:01.050]ocean"}
	out, e := ExportEcho(tracks, 5600)
	if e != nil || !strings.Contains(out, "backgroundVocals") || !strings.Contains(out, "phonetic") || !strings.Contains(out, "ocean") {
		t.Fatal(out, e)
	}
}
func TestLegacyAndBinary(t *testing.T) {
	raw, _ := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("夜空"))
	if d, e := Decode(raw, ""); e != nil || d.Text != "夜空" {
		t.Fatal(d, e)
	}
	if _, e := Decode([]byte("krc1not-text"), ""); e == nil {
		t.Fatal("accepted binary data")
	}
}
