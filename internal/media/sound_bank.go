package media

import (
	"bytes"
	"os"
	"strconv"
)

// A sound bank is a single library entry. Multi-sound archives expose
// track count, not the first sound's duration or sample rate as a total.
func readBank(f *os.File, r *Record, b []byte) error {
	if len(b) < 68 || string(b[:3]) != "FSB" || b[3] < '2' || b[3] > '5' {
		return errLayout
	}
	r.Codec = string(b[:4])
	tracks := int64(le.Uint32(b[4:]))
	headers, data := int64(le.Uint32(b[8:])), int64(le.Uint32(b[12:]))
	base, names := int64(16), int64(0)
	switch b[3] {
	case '3':
		base = 24
	case '4':
		base = 48
	case '5':
		version := le.Uint32(b[4:])
		if version > 1 || le.Uint32(b[24:]) == 0 {
			return errLayout
		}
		base = 64 - 4*int64(version)
		tracks, headers = headers, data
		names, data = int64(le.Uint32(b[16:])), int64(le.Uint32(b[20:]))
	}
	if tracks < 1 || headers < tracks*8 || data == 0 || base+headers+names+data != r.Size {
		return errLayout
	}
	r.setDiscTag("TRACKTOTAL", strconv.FormatInt(tracks, 10))
	if b[3] == '5' {
		return bank5(f, r, b, base, headers, names, data, tracks)
	}
	if headers < 64+(tracks-1)*8 || int64(len(b)) < base+64 {
		return errLayout
	}
	h := b[base:]
	if n := int64(le.Uint16(h)); n < 64 || n > headers || int64(le.Uint32(h[36:])) > data {
		return errLayout
	}
	if tracks > 1 {
		return nil
	}
	r.setDiscTag("TITLE", fixedField(h[2:32]))
	return streamInfo(r, r.Codec, int(le.Uint32(h[52:])), int(le.Uint16(h[62:])), int64(le.Uint32(h[32:])))
}

func bank5(f *os.File, r *Record, b []byte, base, headers, names, data, tracks int64) error {
	if int64(len(b)) < base+8 || (names != 0 && names < tracks*4) {
		return errLayout
	}
	mode := le.Uint64(b[base:])
	clock := mode >> 1 & 15
	if clock > 10 || int64(mode>>7&0x7ffffff)*32 >= data {
		return errLayout
	}
	if tracks > 1 {
		return nil
	}
	rate := [...]int{4000, 8000, 11000, 11025, 16000, 22050, 24000, 32000, 44100, 48000, 96000}[clock]
	ch := [...]int{1, 2, 6, 8}[mode>>5&3]
	at := base + 8
	more := mode&1 == 1
	for i := 0; more; i++ {
		if i >= 64 || at+4 > base+headers {
			return errLayout
		}
		p, e := headerAt(f, b, at, 4)
		if e != nil {
			return e
		}
		u := le.Uint32(p)
		at += 4
		n := int64(u >> 1 & 0xffffff)
		more = u&1 != 0
		if at+n > base+headers {
			return errLayout
		}
		switch u >> 25 {
		case 1, 2:
			v, e := headerAt(f, b, at, min(n, 4))
			if e != nil || n == 0 {
				return errLayout
			}
			if u>>25 == 1 {
				ch = int(v[0])
			} else if n == 4 {
				rate = int(le.Uint32(v))
			} else {
				return errLayout
			}
		}
		at += n
	}
	if names > 0 {
		p, e := headerAt(f, b, base+headers, 4)
		if e != nil {
			return e
		}
		offset := int64(le.Uint32(p))
		if offset < 4 || offset >= names {
			return errLayout
		}
		name, e := headerAt(f, b, base+headers+offset, min(1024, names-offset))
		if e != nil {
			return e
		}
		r.setDiscTag("TITLE", fixedField(name))
	}
	return streamInfo(r, r.Codec, rate, ch, int64(mode>>34))
}

func readHCA(_ *os.File, r *Record, b []byte) error {
	if len(b) < 36 || string(b[:4]) != "HCA\x00" || string(b[8:12]) != "fmt\x00" || (string(b[24:28]) != "comp" && string(b[24:28]) != "dec\x00") {
		return errLayout
	}
	off := int(be.Uint16(b[6:]))
	blocks, stride := int64(be.Uint32(b[16:])), int64(be.Uint16(b[28:]))
	if off < 36 || off > len(b) || stride < 8 || int64(off)+blocks*stride > r.Size {
		return errLayout
	}
	_, note, e := hcaComment(b[:off])
	r.noEmbedded = e == errCompanion
	if e == errLayout {
		return e
	}
	if e == nil {
		r.setDiscTag("COMMENT", note)
	} else if _, c, ok := bytes.Cut(b[30:off], []byte("ciph")); ok && (len(c) < 2 || be.Uint16(c) != 0) {
		return errLayout
	}
	n := blocks*1024 - int64(be.Uint16(b[20:])) - int64(be.Uint16(b[22:]))
	if n <= 0 {
		return errLayout
	}
	return streamInfo(r, "CRI HCA", int(be.Uint32(b[12:])&0xffffff), int(b[12]), n)
}
