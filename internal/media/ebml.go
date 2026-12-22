package media

import (
	"bytes"
	"hash/crc32"
	"io"
	"math"
	"math/bits"
)

// EBML IDs include the marker bit. Sizes and block track numbers don't.
// All offsets in the file reader are absolute, even within a Segment.
type ebRange struct {
	id               uint32
	start, body, end int64
	unknown          bool
}

func ebVint(b []byte, id bool) (uint64, int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n := bits.LeadingZeros8(b[0]) + 1
	if n > len(b) || id && n > 4 {
		return 0, 0
	}
	v := uint64(b[0])
	if !id {
		v &= uint64(0xff >> n)
	}
	for _, c := range b[1:n] {
		v = v<<8 | uint64(c)
	}
	return v, n
}

func ebHeader(b []byte, off, limit int64) (ebRange, error) {
	id, m := ebVint(b, true)
	n, k := ebVint(b[m:], false)
	body := off + int64(m+k)
	if k == 0 || m == 0 || body > limit {
		return ebRange{}, errLayout
	}
	unknown := n == (uint64(1)<<(7*k))-1
	if unknown {
		n = uint64(limit - body)
	}
	if n > uint64(limit-body) {
		return ebRange{}, errLayout
	}
	return ebRange{uint32(id), off, body, body + int64(n), unknown}, nil
}

func ebAt(r io.ReaderAt, off, limit int64) (ebRange, error) {
	var b [12]byte
	if off < 0 || off >= limit {
		return ebRange{}, errLayout
	}
	h := b[:min(12, limit-off)]
	if _, err := r.ReadAt(h, off); err != nil {
		return ebRange{}, err
	}
	return ebHeader(h, off, limit)
}

func ebWalk(r io.ReaderAt, parent ebRange, visit func(ebRange) error) error {
	for pos, count := parent.body, 0; pos < parent.end; count++ {
		el, err := ebAt(r, pos, parent.end)
		if err != nil || el.unknown || count >= 1<<20 {
			return errLayout
		}
		if err = visit(el); err != nil {
			return err
		}
		pos = el.end
	}
	return nil
}

func ebNum(b []byte) uint64 {
	var v uint64
	if len(b) > 8 {
		return 0
	}
	for _, n := range b {
		v = v<<8 | uint64(n)
	}
	return v
}
func ebFloat(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(be.Uint32(b)))
	case 8:
		return math.Float64frombits(be.Uint64(b))
	}
	return 0
}
func ebText(b []byte) string { return string(bytes.TrimRight(b, "\x00")) }

// Materialize only small metadata masters. Unedited fields, including
// noncanonical lengths, are copied directly from raw.
type ebItem struct {
	id        uint32
	raw, data []byte
}

func ebItems(b []byte) ([]ebItem, error) {
	var items []ebItem
	for len(b) > 0 {
		e, err := ebHeader(b, 0, int64(len(b)))
		if err != nil || e.unknown || len(items) >= 65536 {
			return nil, errLayout
		}
		if e.id == 0xbf {
			if len(items) > 0 || e.end-e.body != 4 || le.Uint32(b[e.body:]) != crc32.ChecksumIEEE(b[e.end:]) {
				return nil, errLayout
			}
		}
		items = append(items, ebItem{e.id, b[:e.end], b[e.body:e.end]})
		b = b[e.end:]
	}
	return items, nil
}

func ebValue(items []ebItem, id uint32) []byte {
	for _, v := range items {
		if v.id == id {
			return v.data
		}
	}
	return nil
}

func ebReadItems(r io.ReaderAt, e ebRange, limit int64) ([]ebItem, error) {
	if e.end-e.body > limit {
		return nil, errLayout
	}
	b, err := readAt(r, e.body, e.end-e.body)
	if err != nil {
		return nil, err
	}
	return ebItems(b)
}

func ebUint(v uint64) []byte {
	a := be.AppendUint64(nil, v)
	return a[min(7, bits.LeadingZeros64(v)/8):]
}

func ebSize(n int64, width int) []byte {
	for width < 8 && n >= 1<<(7*width)-1 {
		width++
	}
	if width < 1 || width > 8 || n < 0 || n >= 1<<(7*width)-1 {
		return nil
	}
	return be.AppendUint64(nil, uint64(n)|(1<<(7*width)))[8-width:]
}

func ebEncode(id uint32, data []byte) []byte {
	out := make([]byte, 0, len(data)+12)
	out = append(out, ebUint(uint64(id))...)
	out = append(out, ebSize(int64(len(data)), 1)...)
	return append(out, data...)
}

func ebCRC(items []ebItem, payload []byte) []byte {
	if len(items) > 0 && items[0].id == 0xbf {
		return append(ebEncode(0xbf, le.AppendUint32(nil, crc32.ChecksumIEEE(payload))), payload...)
	}
	return payload
}

// A Void is at least two bytes. For a one-byte remainder, lengthen the
// preceding size field by one instead of leaving an invalid gap.
func ebFit(id uint32, data []byte, room int64) ([]byte, bool) {
	if room < 2 || room > maxBlock || int64(len(data)) > room {
		return nil, false
	}
	prefix := ebUint(uint64(id))
	size := ebSize(int64(len(data)), 1)
	left := int(room) - len(prefix) - len(size) - len(data)
	if left < 0 {
		return nil, false
	}
	if left == 1 {
		size = ebSize(int64(len(data)), len(size)+1)
		left = 0
	}
	b := make([]byte, 0, room)
	b = append(b, prefix...)
	b = append(b, size...)
	b = append(b, data...)
	if left > 0 {
		b = append(b, ebVoid(int64(left))...)
	}
	return b, true
}

func ebVoid(room int64) []byte {
	if room < 2 || room > maxBlock {
		return nil
	}
	width := min(int(room)-1, 8)
	b := make([]byte, room)
	b[0] = 0xec
	copy(b[1:], ebSize(room-1-int64(width), width))
	return b
}
