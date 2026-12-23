package media

import (
	"bytes"
	"testing"
)

func TestLyricsAndCredits(t *testing.T) {
	if IsLyrics("LYRICIST") || IsLyrics("ORIGINALLYRICIST") || !IsLyrics("UNSYNCEDLYRICS") || !IsLyrics("SYLT:zho:同步") {
		t.Fatal("lyric classification")
	}
	before := Record{Summary: Summary{Format: "WAV"}}
	patch := Patch{Tags: Tags{"SYLT:zho:同步": {"[0:2.1]嗨\r\n[0:04.33]早\n"}}}
	after := Record{Tags: Tags{"SYLT:zho:同步": {"[00:02.100]嗨\n[00:04.330]早"}}}
	if err := verify(before, after, patch); err != nil {
		t.Fatal(err)
	}
	after.Tags["SYLT:zho:同步"] = []string{"[00:02.000]嗨\n[00:04.330]早"}
	if err := verify(before, after, patch); err == nil {
		t.Fatal("lost timestamp")
	}
}
func TestKeepUSRLanguageAndOrder(t *testing.T) {
	data := []byte{}
	for _, v := range []struct{ lang, line string }{{"jpn", "風"}, {"zho", "风"}} {
		payload := append([]byte{3}, v.lang...)
		payload = append(payload, 0)
		payload = append(payload, v.line...)
		data = append(data, "USLT"...)
		data = append(data, syncBytes(len(payload))...)
		data = append(data, 0, 0)
		data = append(data, payload...)
	}
	head := append([]byte("ID3\x04\x00\x00"), syncBytes(len(data))...)
	original := Record{Tags: make(Tags)}
	tag, err := parseID3(append(head, data...), &original, true)
	if err != nil {
		t.Fatal(err)
	}
	p := Patch{Tags: Tags{"LYRICS": {"雪"}}}
	parts, err := tag.apply(p)
	if err != nil {
		t.Fatal(err)
	}
	out := bytes.Join(parts, nil)
	changed := Record{Tags: make(Tags)}
	_, err = parseID3(out, &changed, true)
	if err != nil || changed.Tags.First("LYRICS") != "雪" || changed.Tags.First("LYRICS:zho") != "风" || !bytes.Contains(out, []byte("jpn\x00雪")) {
		t.Fatal(changed.Tags, err)
	}
}
