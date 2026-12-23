package lyrics

import (
	"encoding/binary"
	"testing"

	"meikotag/internal/charset"
)

func TestRMITrackEncoding(t *testing.T) {
	var voice []byte
	for _, word := range []string{"君", "の", "名", "は"} {
		b, _ := charset.Codec("Shift JIS").NewEncoder().Bytes([]byte(word))
		voice = append(voice, 60, 0xff, 5, byte(len(b)))
		voice = append(voice, b...)
	}
	track := midiSample(480, voice)
	b := []byte("RIFF\x00\x00\x00\x00RMIDJUNK\x01\x00\x00\x00X\x00data")
	b = binary.LittleEndian.AppendUint32(b, uint32(len(track)))
	b = append(b, track...)
	if len(b)%2 != 0 {
		b = append(b, 0)
	}
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	doc, e := importMIDI(b, "")
	lines := Parse(doc.Text)
	if e != nil || !Supported("song.RMI") || Writable("song.rmi") || len(lines) != 1 || lines[0].Text != "君の名は" || doc.Encoding != "MIDI · Shift JIS" {
		t.Fatal(e, doc, lines)
	}
	if _, e := importMIDI(b[:len(b)-1], ""); e == nil {
		t.Fatal("truncation")
	}
}
