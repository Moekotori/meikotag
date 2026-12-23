package media

import (
	"context"
	"math"
	"os"
)

func smafChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, min(old.Size, 8192))
	if e != nil {
		return nil, e
	}
	m, h, e := smafMetadata(f, b, old.Size)
	if e != nil {
		return nil, e
	}
	replacement, code, e := m.edit(p)
	if e != nil {
		return nil, e
	}
	delta := int64(len(replacement)) - int64(m.end-m.start)
	if old.Size+delta-8 > math.MaxUint32 {
		return nil, errCompanion
	}
	prefix := make([]byte, 0, int64(len(h))+delta)
	prefix = append(prefix, h[:m.start]...)
	prefix = append(prefix, replacement...)
	prefix = append(prefix, h[m.end:]...)
	be.PutUint32(prefix[4:], uint32(old.Size+delta-8))
	if m.binary {
		pos := 16 + int(be.Uint32(h[12:])) + 4
		newSize := int64(be.Uint32(h[pos:])) + delta
		if newSize > 65535 {
			return nil, errCompanion
		}
		be.PutUint32(prefix[pos:], uint32(newSize))
		be.PutUint32(prefix[m.start-4:], uint32(len(replacement)))
	} else {
		if len(replacement)+5 > 65535 {
			return nil, errCompanion
		}
		prefix[18] = code
		be.PutUint32(prefix[12:], uint32(5+len(replacement)))
	}
	at := int64(len(h))
	parts := []splice{{0, at, prefix}}
	for range 128 {
		if at == old.Size {
			return parts, nil
		}
		if at+2 == old.Size {
			return append(parts, splice{at, old.Size, nil}), nil
		}
		if at+8 > old.Size {
			return nil, errLayout
		}
		hdr, e := headerAt(f, b, at, 8)
		if e != nil {
			return nil, e
		}
		if string(hdr[:4]) == "OPDA" || string(hdr[:4]) == "CNTI" {
			return nil, errCompanion
		}
		at += 8 + int64(be.Uint32(hdr[4:]))
	}
	return nil, errCompanion
}

var smafCRCSteps = func() (lut [256]uint16) {
	for i := range lut {
		v := uint16(i) << 8
		for range 8 {
			if v&0x8000 != 0 {
				v = v<<1 ^ 0x1021
			} else {
				v <<= 1
			}
		}
		lut[i] = v
	}
	return
}()

func smafCRC(crc uint16, b []byte) uint16 {
	for _, v := range b {
		crc = crc<<8 ^ smafCRCSteps[byte(crc>>8)^v]
	}
	return crc
}

// Verify the old checksum and compute the replacement during the same
// streaming audio copy. Some FFmpeg files have no terminal checksum.
func writeSMAF(ctx context.Context, dst, src *os.File, parts []splice) error {
	original, e := readAt(src, 0, parts[0].end)
	if e != nil {
		return e
	}
	before, after := smafCRC(0xffff, original), smafCRC(0xffff, parts[0].data)
	if _, e = dst.Write(parts[0].data); e != nil {
		return e
	}
	block := borrowBlock()
	defer block.release()
	for at := parts[0].end; at < parts[1].start; {
		if e = ctx.Err(); e != nil {
			return e
		}
		chunk := block[:min(int64(len(block)), parts[1].start-at)]
		if _, e = src.ReadAt(chunk, at); e != nil {
			return e
		}
		before, after = smafCRC(before, chunk), smafCRC(after, chunk)
		if _, e = dst.Write(chunk); e != nil {
			return e
		}
		at += int64(len(chunk))
	}
	tail, e := readAt(src, parts[1].start, 2)
	if e != nil {
		return e
	}
	if be.Uint16(tail) != ^before {
		return errLayout
	}
	be.PutUint16(tail, ^after)
	_, e = dst.Write(tail)
	return e
}
