package media

import (
	"bytes"
	"os"
)

// HCA headers have a separate CRC16 covering the whole header. Audio
// block CRCs, loop points and all codec parameters are left intact.
func hcaCRC(b []byte) uint16 {
	var c uint16
	for _, v := range b {
		c ^= uint16(v) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = (c << 1) ^ 0x8005
			} else {
				c <<= 1
			}
		}
	}
	return c
}

func hcaComment(h []byte) (int, string, error) {
	at := 40
	if string(h[24:28]) == "dec\x00" {
		at = 36
	}
	limit := len(h) - 2
	for _, field := range []struct {
		id string
		n  int
	}{{"vbr\x00", 8}, {"ath\x00", 6}, {"loop", 16}, {"ciph", 6}, {"rva\x00", 8}} {
		if at+4 <= limit && string(h[at:at+4]) == field.id {
			if at+field.n > limit || field.id == "ciph" && be.Uint16(h[at+4:]) != 0 {
				return 0, "", errLayout
			}
			at += field.n
		}
	}
	if at > limit {
		return 0, "", errCompanion
	}
	pos := at
	var note string
	if at+5 <= limit && string(h[at:at+4]) == "comm" {
		n := int(h[at+4])
		at += 5
		if at+n > limit {
			return 0, "", errLayout
		}
		text := bytes.TrimRight(h[at:at+n], "\x00")
		if bytes.IndexByte(text, 0) >= 0 {
			return 0, "", errCompanion
		}
		note = fixedField(text)
		at += n
	}
	if at+4 <= limit && string(h[at:at+4]) == "pad\x00" {
		at += 4
	}
	if len(bytes.Trim(h[at:limit], "\x00")) != 0 {
		return 0, "", errCompanion
	}
	return pos, note, nil
}

func hcaChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, min(8192, old.Size))
	if e != nil {
		return nil, e
	}
	if len(h) < 36 {
		return nil, errLayout
	}
	size := int(be.Uint16(h[6:]))
	if size < 36 || size > len(h) {
		return nil, errLayout
	}
	h = h[:size]
	at, current, e := hcaComment(h)
	if e != nil {
		return nil, e
	}
	if current != old.Tags.First("COMMENT") || hcaCRC(h) != 0 {
		return nil, errLayout
	}
	v := p.Tags.First("COMMENT")
	if len(v) > 254 || fixedField([]byte(v)) != v {
		return nil, errCompanion
	}
	n := 0
	if v != "" {
		n = 6 + len(v)
	}
	if extra := at + n + 2 - size; extra > 0 {
		if old.Size != int64(size)+int64(be.Uint32(h[16:]))*int64(be.Uint16(h[28:])) {
			return nil, errCompanion
		}
		size += (extra + 31) &^ 31
		if size > 8192 {
			return nil, errCompanion
		}
	}
	next := make([]byte, size)
	copy(next, h[:at])
	be.PutUint16(next[6:], uint16(size))
	if v != "" {
		copy(next[at:], "comm")
		next[at+4] = byte(len(v) + 1)
		copy(next[at+5:], v)
		at += n
	}
	if at+4 <= size-2 {
		copy(next[at:], "pad\x00")
	}
	be.PutUint16(next[size-2:], hcaCRC(next[:size-2]))
	return []splice{{0, int64(len(h)), next}}, nil
}
