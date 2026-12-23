package media

import (
	"bytes"
	"math"
	"os"
)

// OctaMED uses absolute offsets, so existing blocks must not move. When
// there is no expansion record, append a zero-initialized MMD0Exp instead.
func medChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, 52)
	if e != nil {
		return nil, e
	}
	exp, end := int64(be.Uint32(b[32:])), int64(be.Uint32(b[4:]))
	v := p.Tags.First("TITLE")
	if end != old.Size || len(v) > 65535 || b[51] != 0 {
		return nil, errCompanion
	}
	var sizeField, data []byte
	var fix splice
	if end&1 != 0 {
		data = append(data, 0)
	}
	if exp == 0 {
		newExp := end + int64(len(data))
		fix = splice{32, 36, be.AppendUint32(nil, uint32(newExp))}
		data = append(data, make([]byte, 80)...)
		sizeField = data[len(data)-80+44:][:8]
	} else {
		if exp < 52 || exp+52 > end {
			return nil, errLayout
		}
		h, e := readAt(f, exp, 52)
		if e != nil {
			return nil, e
		}
		if be.Uint32(h) != 0 {
			return nil, errCompanion
		}
		sizeField = make([]byte, 8)
		fix = splice{exp + 44, exp + 52, sizeField}
	}
	if v != "" {
		be.PutUint32(sizeField, uint32(end+int64(len(data))))
		be.PutUint32(sizeField[4:], uint32(len(v)))
		data = append(data, v...)
	}
	n := end + int64(len(data))
	if n > math.MaxUint32 {
		return nil, errCompanion
	}
	return []splice{{4, 8, be.AppendUint32(nil, uint32(n))}, fix, {end, old.Size, data}}, nil
}

// NEND is mandatory. A missing auth block can be inserted immediately
// before it. Keep optional extra strings past the four specified fields.
func nsfeChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	var start, end int64
	var raw []byte
	for pos := int64(4); pos < old.Size; {
		h, e := readAt(f, pos, 8)
		if e != nil {
			return nil, e
		}
		n := int64(le.Uint32(h))
		if n > old.Size-pos-8 {
			return nil, errLayout
		}
		switch string(h[4:]) {
		case "auth":
			if start != 0 || n > 65536 {
				return nil, errCompanion
			}
			start, end = pos, pos+8+n
			raw, e = readAt(f, pos+8, n)
			if e != nil {
				return nil, e
			}
		case "NEND":
			if start == 0 {
				start, end = pos, pos
			}
		}
		pos += 8 + n
	}
	if start == 0 {
		return nil, errLayout
	}
	data := []byte("\x00\x00\x00\x00auth")
	for _, k := range []string{"TITLE", "ARTIST", "COPYRIGHT", "ENCODEDBY"} {
		var field []byte
		field, raw, _ = bytes.Cut(raw, []byte{0})
		if v, ok := changedValue(p, k); ok {
			field = []byte(v)
		}
		data = append(append(data, field...), 0)
	}
	data = append(data, raw...)
	if len(data)-8 > 65536 {
		return nil, errCompanion
	}
	le.PutUint32(data, uint32(len(data)-8))
	return []splice{{start, end, data}}, nil
}

// IT stores its optional message via a 32-bit absolute offset. Appending
// a new message avoids relocating instruments, patterns and sample data.
// Files with an OpenMPT trailer use end-relative structures. Keep those
// on the title-only path.
func itChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	value, changed := changedValue(p, "COMMENT")
	if !changed {
		return fixedChanges(f, old, p)
	}
	h, e := readAt(f, 0, 192)
	if e != nil {
		return nil, e
	}
	version := le.Uint16(h[40:])
	if version >= 0x888 && version < 0x1000 || string(h[60:64]) == "OMPT" || len(value) > 65534 || old.Size > 0xffffffff || fixedField([]byte(value)) != value {
		return nil, errCompanion
	}
	var parts []splice
	if title, ok := p.Tags["TITLE"]; ok {
		parts, e = fixedChanges(f, old, Patch{Tags: Tags{"TITLE": title}})
		if e != nil {
			return nil, e
		}
	}
	flags := le.Uint16(h[46:]) &^ 1
	ptr := make([]byte, 6)
	if value != "" {
		flags |= 1
		le.PutUint16(ptr, uint16(len(value)+1))
		le.PutUint32(ptr[2:], uint32(old.Size))
		parts = append(parts, splice{46, 48, le.AppendUint16(nil, flags)}, splice{54, 60, ptr}, splice{old.Size, old.Size, append([]byte(value), 0)})
	} else {
		parts = append(parts, splice{46, 48, le.AppendUint16(nil, flags)}, splice{54, 60, ptr})
	}
	return parts, nil
}

// In KSSX the INFO offset is relative to the extended header. Only a
// single named song can be represented by the library's single title.
func kssTitle(f *os.File, b []byte, size int64) (int64, []byte, error) {
	if len(b) < 32 || string(b[:4]) != "KSSX" || b[14] < 16 || le.Uint16(b[24:]) != le.Uint16(b[26:]) {
		return 0, nil, errCompanion
	}
	base := 16 + int64(b[14])
	at := base + int64(le.Uint32(b[16:]))
	banks := int64(b[13] & 127)
	stride := int64(16384)
	if b[13]&128 != 0 {
		stride = 8192
	}
	if at < base+int64(le.Uint16(b[6:]))+stride*banks || at+27 > size {
		return 0, nil, errCompanion
	}
	h, e := headerAt(f, b, at, min(size-at, 26+256))
	if e != nil {
		return 0, nil, e
	}
	if string(h[:4]) != "INFO" || le.Uint16(h[8:]) != 1 || int(h[16]) != int(le.Uint16(b[24:])) {
		return 0, nil, errCompanion
	}
	title := h[26:]
	n := bytes.IndexByte(title, 0)
	if n < 0 {
		return 0, nil, errCompanion
	}
	// Preserve capacity after shortening the only name. Reuse trailing
	// zero padding only when the INFO record really ends the file.
	if at+int64(len(h)) == size && len(bytes.Trim(title[n:], "\x00")) == 0 {
		n = len(title) - 1
	}
	if n == 0 {
		return 0, nil, errCompanion
	}
	return at + 26, title[:n], nil
}
func kssChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, min(8192, old.Size))
	if e != nil {
		return nil, e
	}
	at, raw, e := kssTitle(f, b, old.Size)
	if e != nil {
		return nil, e
	}
	return slotChanges(f, old, p, []tagSlot{{"TITLE", int(at), len(raw)}})
}
