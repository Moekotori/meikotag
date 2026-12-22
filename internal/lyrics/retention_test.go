package lyrics

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestTTMLRetainStructure(t *testing.T) {
	raw := `<tt xmlns="http://www.w3.org/ns/ttml" xmlns:ttm="http://www.w3.org/ns/ttml#metadata" xmlns:x="urn:original"><head><styling><style xml:id="red" x:prop="keep"/></styling></head><body><div>
<!--keep--><p x:show="yes" begin='00:01.000' dur="2s" ttm:agent="v1" style="red"><span begin="00:01.000" end="00:02.000">夏</span><span ttm:role="x-translation" xml:lang="en">Summer</span></p>
<p begin="00:04.000" end="00:05.000"><span x:custom="1">old</span></p></div></body></tt>`
	b, e := OpenSheet(map[string][]string{Main: {raw}}, 10000, Main)
	if e != nil {
		t.Fatal(e)
	}
	if b.Source != "TTML" || len(b.Cues) != 2 || len(b.Cues[0].Words) != 1 {
		t.Fatal(b.Source, b.Cues)
	}
	before, e := b.Render("TTML")
	if e != nil || before != raw {
		t.Fatal(e, before)
	}
	c := &b.Cues[0]
	c.Start = 1200
	c.End = 3456
	c.Words[0].Start = 1300
	c.Words[0].End = 2222
	c.Words[0].Text = "冬"
	c.Text = "冬"
	c.Translation = "winter & snow"
	b.Cues[1].Text = "A & B"
	result, err := b.Render("TTML")
	if err != nil || b.RebuildsTTML("TTML") {
		t.Fatal(err, result)
	}
	for _, k := range []string{"<!--keep-->", `x:prop="keep"`, `style="red"`, `xml:lang="en"`, "winter &amp; snow", `x:custom="1">A &amp; B`} {
		if !strings.Contains(result, k) {
			t.Fatalf("missing %s in %s", k, result)
		}
	}
	v, e := b.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	restored, e := RestoreSheet(v)
	if e != nil {
		t.Fatal(e)
	}
	if out, e := restored.Render("TTML"); e != nil || out != result {
		t.Fatal(e, out)
	}
	b.Cues = append(b.Cues, Cue{Text: "structural", Start: 6000})
	if !b.RebuildsTTML("TTML") || len(b.Losses("TTML")) == 0 {
		t.Fatal("structural loss not reported")
	}
}

func TestLargeEchoParts(t *testing.T) {
	b := &Sheet{Source: "LRC", Key: Main, Duration: 5000000}
	for i := range 4001 {
		b.Cues = append(b.Cues, Cue{Start: int64(i) * 1000, End: int64(i)*1000 + 900, Text: fmt.Sprintf("%d", i), Agent: "v1", Translation: "a"})
	}
	if _, e := b.Echo(); !errors.Is(e, ErrEchoLimit) {
		t.Fatal(e)
	}
	n, seq := 0, 0
	err := b.EchoParts(func(data []byte) error {
		n++
		if err := validateEcho(string(data)); err != nil {
			return err
		}
		d, err := readEcho(string(data))
		if err != nil {
			return err
		}
		for _, line := range d.Lines {
			if line.Text != fmt.Sprint(seq) || line.at() != int64(seq)*1000 {
				t.Fatal(line)
			}
			seq++
		}
		return nil
	})
	if err != nil || seq != 4001 || n != 3 {
		t.Fatal(err, seq, n)
	}
}
