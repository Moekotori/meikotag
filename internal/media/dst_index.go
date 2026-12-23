package media

// A nested ID3 block may move every following DST frame. Relative
// offsets survive as-is. For absolute indexes adjust only the 64-bit
// addresses, preserving lengths and the header/payload convention.
func (l *layout) shiftDSTIndex(delta int64) (splice, error) {
	s := l.r.Stream
	if s.Index == 0 || s.Offset == 0 || s.Samples == 0 || l.dstIndexSize < 12 || l.dstIndexSize > maxBlock || l.dstIndexSize%12 != 0 {
		return splice{}, errLayout
	}
	h, e := readAt(l.src, s.Index, 8)
	if e != nil {
		return splice{}, e
	}
	first := int64(be.Uint64(h))
	if first == 18 || first == 30 {
		return splice{}, nil
	}
	if first != s.Offset+18 && first != s.Offset+30 {
		return splice{}, errLayout
	}
	table, e := readAt(l.src, s.Index, l.dstIndexSize)
	if e != nil {
		return splice{}, e
	}
	var previous int64
	for b := table; len(b) > 0; b = b[12:] {
		v := int64(be.Uint64(b))
		if v < first || v <= previous || v-first > s.Size-30 {
			return splice{}, errLayout
		}
		be.PutUint64(b, uint64(v+delta))
		previous = v
	}
	return splice{s.Index, s.Index + int64(len(table)), table}, nil
}
