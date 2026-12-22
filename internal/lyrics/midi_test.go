package lyrics

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func midiSample(div uint16, tracks ...[]byte) []byte {
	b := []byte("MThd\x00\x00\x00\x06\x00")
	if len(tracks) == 1 {
		b = append(b, 0)
	} else {
		b = append(b, 1)
	}
	b = binary.BigEndian.AppendUint16(b, uint16(len(tracks)))
	b = binary.BigEndian.AppendUint16(b, div)
	for _, data := range tracks {
		b = append(b, "MTrk"...)
		b = binary.BigEndian.AppendUint32(b, uint32(len(data)+4))
		b = append(b, data...)
		b = append(b, 0, 0xff, 0x2f, 0)
	}
	return b
}
func TestMIDIImport(t *testing.T) {
	// Quarter = 480 ticks. Change from 120 bpm to 60 bpm at tick 480.
	timing := []byte{0x83, 0x60, 0xff, 0x51, 3, 0x0f, 0x42, 0x40}
	vocals := []byte{0, 0x90, 0x40, 0x7f, 0, 0x41, 0x30, 0, 0xf0, 2, 0x7e, 0xf7}
	vocals = append(vocals, "\x00\xff\x05\x03春\x83\x60\xff\x05\x03天\x83\x60\xff\x05\x04\r风\x81\x70\xff\x05\x01\n"...)
	data := midiSample(480, timing, vocals)
	dir := t.TempDir()
	for _, ext := range []string{".MID", ".midi", ".kar"} {
		p := filepath.Join(dir, "song"+ext)
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		doc, err := Open(p, "")
		if err != nil || !Supported(p) || Writable(p) || Detect(doc.Text) != EchoJSON {
			t.Fatal(err, p, doc)
		}
		got, _, err := readRows(doc.Text)
		if err != nil || len(got) != 2 || got[0].Text != "春天" || got[0].Start != 0 || got[0].End != 1500 || len(got[0].Words) != 2 || got[0].Words[1].Start != 500 || got[1].Start != 1500 || got[1].End != 2000 {
			t.Fatal(err, got, doc.Text)
		}
		if err = Export(p, doc.Text); err == nil {
			t.Fatal("allowed binary overwrite")
		}
		if v, err := os.ReadFile(p); err != nil || !bytes.Equal(data, v) {
			t.Fatal("changed input")
		}
	}
	for i := 0; i < len(data); i++ {
		if _, err := importMIDI(data[:i], ""); err == nil {
			t.Fatal("truncation", i)
		}
	}
}

func TestKaraokeTrack(t *testing.T) {
	track := []byte("\x00\xff\x01\x03@LX\x00\xff\x01\x03\\Ca\x64\xff\x01\x02f\xe9\x64\xff\x01\x03/OK")
	doc, e := importMIDI(midiSample(0xe728, track), "Windows-1252") // 25 frames/s, 40 ticks/frame
	lines := Parse(doc.Text)
	if e != nil || len(lines) != 2 || lines[0].Text != "Café" || lines[0].End != 200 || lines[1].Text != "OK" || lines[1].Start != 200 {
		t.Fatal(e, doc, lines)
	}
	for _, bad := range [][]byte{{0, 0x90, 1}, {0, 2, 3}, {128, 128, 128, 128, 0}, {0, 0xff, 1, 2, 'h', 'i'}, {0, 0xff, 0x51, 3, 0, 0, 0}} {
		if _, e := importMIDI(midiSample(480, bad), ""); e == nil {
			t.Fatal("not lyrics", bad)
		}
	}
}
