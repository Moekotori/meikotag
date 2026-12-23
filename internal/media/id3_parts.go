package media

// The first segment owns the ID3 header. Small writes share the current
// segment. Large frames and picture bodies remain immutable until copySections
// has written them. Limit capacity so later appends cannot modify their source.
type id3Parts [][]byte

func (parts *id3Parts) add(data []byte) {
	if len(data) == 0 {
		return
	}
	if len(data) >= 8192 {
		*parts = append(*parts, data[:len(data):len(data)])
		return
	}
	i := len(*parts) - 1
	if i < 0 || cap((*parts)[i]) == len((*parts)[i]) {
		*parts = append(*parts, make([]byte, 0, max(128, len(data))))
		i++
	}
	(*parts)[i] = append((*parts)[i], data...)
}

func (parts id3Parts) size() int {
	n := 0
	for _, data := range parts {
		n += len(data)
	}
	return n
}

// All insertions at idStart precede the one range consuming the old tag.
// The stable splice ordering also keeps the container header and padding
// outside the ID3 length.
func (l *layout) spliceID3(parts []splice, id string, tag id3Parts) []splice {
	size := tag.size()
	header, pad := l.chunkHeader(id, size)
	if l.endPad > 0 {
		header = append(make([]byte, l.endPad), header...)
	}
	add := func(b []byte) {
		if len(b) > 0 {
			parts = append(parts, splice{l.idStart, l.idStart, b})
		}
	}
	add(header)
	for _, data := range tag {
		add(data)
	}
	if pad > 0 {
		add(make([]byte, pad))
	}
	parts[len(parts)-1].end = l.idEnd
	return parts
}
