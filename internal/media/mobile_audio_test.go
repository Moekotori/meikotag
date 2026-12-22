package media

import (
	"bytes"
	"testing"
)

func TestMobileAudioGuard(t *testing.T) {
	box := func(id string, data []byte) []byte {
		b := be.AppendUint32(nil, uint32(8+len(data)))
		return append(append(b, id...), data...)
	}
	build := func(kind string) []byte {
		return box("trak", box("mdia", box("hdlr", append(make([]byte, 8), kind...))))
	}
	track := build("soun")
	for _, data := range [][]byte{track, build("vide"), bytes.Repeat(track, 2), append(bytes.Clone(track), box("mvex", nil)...), track[1:], append(bytes.Clone(track), 0xff)} {
		v := box("moov", data)
		r := Record{Summary: Summary{Path: fixture(t, "3gp", v), Stamp: Stamp{Size: int64(len(v))}}}
		if e := checkMobileAudio(&r); (e == nil) != bytes.Equal(data, track) {
			t.Fatalf("unexpected track check %x: %v", data, e)
		}
	}
}
