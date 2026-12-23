package media

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestID3PreflightDetails(t *testing.T) {
	frame := func(id, text string) []byte {
		head := append([]byte(id), syncBytes(len(text))...)
		return append(append(head, 0, 0), text...)
	}
	file := func(t *testing.T, version byte, body []byte) Record {
		head := append([]byte{'I', 'D', '3', version, 0, 0}, syncBytes(len(body))...)
		path := fixture(t, "mp3", slices.Concat(head, body, mp3Fixture(8000)))
		r, err := Read(path)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, v := range [][]byte{
		frame("TDAT", "\x003112"),
		slices.Concat(frame("TYER", "\x002008"), frame("TDAT", "\x003112"), frame("TIME", "\x002457")),
		slices.Concat(frame("TYER", "\x002008"), frame("TDAT", "\x003102")),
		slices.Concat(frame("TYER", "\x002008"), frame("TYER", "\x002009")),
	} {
		bad := file(t, 3, v)
		if _, _, err := PrepareID3(t.Context(), bad, 4); err == nil {
			t.Fatal("bad date accepted", v)
		}
	}
	body := slices.Concat(frame("TXXX", "\x03Custom Field\x00One\x00Two"), frame("TPE1", "\x03A\x00B"), frame("TMCL", "\x03Bass Guitar\x00Mark"), frame("TDRC", "\x032004-01-01T10:35"), frame("PRIV", "example\x00\x01\xff"))
	r := file(t, 4, body)
	for _, v := range []byte{3, 4} {
		p, msg, err := PrepareID3(t.Context(), r, v)
		if err != nil || !strings.Contains(msg, "ARTIST") || !strings.Contains(msg, "2004-01-01T10:35") {
			t.Fatal(err, msg)
		}
		if _, _, err = Save(t.Context(), r, p, false); err == nil {
			t.Fatal("conversion without backup")
		}
		r, _, err = Save(t.Context(), r, p, true)
		if err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(r.Path)
	if err != nil || !bytes.Contains(data, []byte("Custom Field")) || !bytes.Contains(data, []byte("Bass Guitar")) || !bytes.Contains(data, []byte("example\x00\x01\xff")) {
		t.Fatal("descriptor or private metadata changed", err)
	}
}
