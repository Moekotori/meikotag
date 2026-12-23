package media

import (
	"bytes"
	"strconv"
	"strings"
)

func inspectAVR(r *Record, b []byte) (a studioLayout, err error) {
	if len(b) < 128 || string(b[:4]) != "2BIT" {
		return a, errLayout
	}
	switch be.Uint16(b[12:]) {
	case 0:
		r.Channels = 1
	case 0xffff:
		r.Channels = 2
	default:
		return a, errLayout
	}
	r.Bits = int(be.Uint16(b[14:]))
	if r.Bits != 8 && r.Bits != 16 {
		return a, errLayout
	}
	sign := be.Uint16(b[16:])
	if sign != 0 && sign != 0xffff {
		return a, errLayout
	}
	r.Rate = int(be.Uint32(b[22:]) & 0xffffff)
	r.setDiscTag("TITLE", fixedField(b[4:12]))
	a = studioLayout{start: 128, order: be, codec: 1, unsigned: sign == 0, frames: int64(be.Uint32(b[26:]))}
	return a, nil
}

func inspectSDX(r *Record, b []byte) (a studioLayout, err error) {
	if len(b) < 32 || string(b[:4]) != "SDX:" {
		return a, errLayout
	}
	i := bytes.IndexByte(b, 0x1a)
	if i < 4 || i+3 > len(b) || b[i+1] != 1 {
		return a, errLayout
	}
	n := int(b[i+2])
	at := i + 3 + n + 4
	if at+21 > len(b) {
		return a, errLayout
	}
	r.setDiscTag("TITLE", fixedField(b[i+3:i+3+n]))
	r.Bits, r.Rate, r.Channels = int(b[at]), int(le.Uint32(b[at+1:])), 1
	return studioLayout{start: int64(at + 21), order: le, codec: 1, unsigned: true}, nil
}

func inspectRSO(r *Record, b []byte) (a studioLayout, err error) {
	if len(b) < 8 || be.Uint16(b) != 0x100 || int64(be.Uint16(b[2:])) != r.Size-8 {
		return a, errLayout
	}
	r.Rate, r.Channels, r.Bits = int(be.Uint16(b[4:])), 1, 8
	return studioLayout{start: 8, order: be, codec: 1, unsigned: true}, nil
}

func inspectWVE(r *Record, b []byte) (a studioLayout, err error) {
	if len(b) < 32 || string(b[:18]) != "ALawSoundFile**\x00\x0f\x10" || string(b[22:32]) != "\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00" || int64(be.Uint32(b[18:])) != r.Size-32 {
		return a, errLayout
	}
	r.Rate, r.Channels, r.Bits = 8000, 1, 8
	return studioLayout{start: 32, order: be, codec: 6}, nil
}

// PVF1 is binary. The similarly named PVF2 is textual.
func inspectPVF(r *Record, b []byte) (a studioLayout, err error) {
	if !bytes.HasPrefix(b, []byte("PVF1\n")) {
		return a, errLayout
	}
	row, _, ok := bytes.Cut(b[5:], []byte{'\n'})
	if !ok || len(row) > 64 {
		return a, errLayout
	}
	fields := strings.Fields(string(row))
	if len(fields) != 3 {
		return a, errLayout
	}
	for i, p := range []*int{&r.Channels, &r.Rate, &r.Bits} {
		if *p, err = strconv.Atoi(fields[i]); err != nil {
			return a, errLayout
		}
	}
	return studioLayout{start: int64(len(row) + 6), order: be, codec: 1}, nil
}

// SPHERE permits short typed header records followed by padding. A
// compressed Shorten payload must never be presented as linear samples.
func inspectSphere(r *Record, b []byte) (a studioLayout, err error) {
	if len(b) < 16 || !bytes.HasPrefix(b, []byte("NIST_1A\n")) || b[15] != '\n' {
		return a, errLayout
	}
	size, e := strconv.Atoi(strings.TrimSpace(string(b[8:15])))
	if e != nil || size < 16 || size > len(b) {
		return a, errLayout
	}
	a = studioLayout{start: int64(size), order: be, codec: 1}
	done := false
	for raw := range bytes.SplitSeq(b[16:size], []byte{'\n'}) {
		part := strings.Fields(string(raw))
		if len(part) == 1 && part[0] == "end_head" {
			done = true
			break
		}
		if len(part) < 3 {
			continue
		}
		val := part[2]
		switch part[0] {
		case "channel_count", "sample_rate", "sample_n_bytes", "sample_count":
			n, e := strconv.ParseInt(val, 10, 48)
			if e != nil || n <= 0 {
				return a, errLayout
			}
			switch part[0] {
			case "channel_count":
				r.Channels = int(n)
			case "sample_rate":
				r.Rate = int(n)
			case "sample_n_bytes":
				r.Bits = int(n) * 8
			case "sample_count":
				a.frames = n
			}
		case "sample_byte_format":
			switch val {
			case "01", "012", "0123":
				a.order = le
			case "10", "210", "3210", "1":
				a.order = be
			case "mu-law":
				a.codec = 7
			default:
				return a, errLayout
			}
		case "sample_coding":
			switch strings.ToLower(val) {
			case "pcm":
			case "alaw", "a-law":
				a.codec = 6
			case "ulaw", "mu-law", "mulaw":
				a.codec = 7
			default:
				return a, errLayout
			}
		case "utterance_id":
			r.setDiscTag("TITLE", sphereString(raw))
		case "speaker_id":
			r.setDiscTag("ARTIST", sphereString(raw))
		}
	}
	if !done {
		return a, errLayout
	}
	return a, nil
}
