package media

import (
	"bytes"
	"os"
	"strings"
)

type auAudio struct {
	start, size int64
	codec       uint16
}

// Sun/NeXT AU uses big-endian samples and may indicate an unknown length
// (a stream recorded without backpatching the header).
func inspectAU(r *Record, b []byte) (auAudio, error) {
	var a auAudio
	if len(b) < 24 || string(b[:4]) != ".snd" {
		return a, errLayout
	}
	a.start, a.size = int64(be.Uint32(b[4:])), int64(be.Uint32(b[8:]))
	if a.size == 0xffffffff {
		a.size = r.Size - a.start
	}
	r.Rate, r.Channels = int(be.Uint32(b[16:])), int(be.Uint32(b[20:]))
	if a.start < 24 || a.size < 1 || a.size > r.Size-a.start || r.Rate < 1 || r.Rate > 768000 || r.Channels < 1 || r.Channels > 32 {
		return a, errLayout
	}
	switch code := be.Uint32(b[12:]); code {
	case 1:
		a.codec, r.Codec, r.Bits = 7, "ULAW", 8
	case 2, 3, 4, 5:
		a.codec, r.Codec, r.Bits = 1, "PCM", 8*int(code-1)
	case 6, 7:
		a.codec, r.Codec, r.Bits = 3, "FLOAT", 32*int(code-5)
	case 27:
		a.codec, r.Codec, r.Bits = 6, "ALAW", 8
	case 23, 24, 25, 26:
		r.Codec = "ADPCM"
		return a, nil
	default:
		return a, errLayout
	}
	frame := int64(r.Channels * r.Bits / 8)
	if a.size%frame != 0 {
		return a, errLayout
	}
	r.Millis = a.size / frame * 1000 / int64(r.Rate)
	r.Kbps = int(frame) * r.Rate * 8 / 1000
	return a, nil
}

func readAU(f *os.File, r *Record, head []byte) error {
	a, err := inspectAU(r, head)
	if err != nil {
		return err
	}
	if a.start <= 24 || a.start > 65536 {
		return nil
	}
	if a.start > int64(len(head)) {
		head, err = readAt(f, 0, a.start)
		if err != nil {
			return err
		}
	}
	annotation, _, _ := bytes.Cut(head[24:a.start], []byte{0})
	for line := range bytes.SplitSeq(annotation, []byte{'\n'}) {
		key, val, ok := bytes.Cut(line, []byte{'='})
		if !ok {
			continue
		}
		k := strings.ToUpper(strings.TrimSpace(string(key)))
		switch k {
		case "TRACK":
			k = "TRACKNUMBER"
		case "TITLE", "ARTIST", "ALBUM", "GENRE", "COMMENT", "COPYRIGHT", "DATE", "LYRICS":
		default:
			continue
		}
		r.setDiscTag(k, strings.TrimSpace(legacy(val)))
	}
	return nil
}
