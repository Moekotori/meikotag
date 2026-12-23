package media

import (
	"bytes"
	"os"
)

// IRCAM/SoX stores code and payload length as two native-order shorts.
// Keep unknown records byte-for-byte. An unfamiliar dialect is readable
// as audio, but must not have its header rewritten as padding.
func ircamNotes(area []byte, order byteOrder) (note []byte, used int, ok bool) {
	for used+4 <= len(area) {
		tag, n := order.Uint16(area[used:]), int(order.Uint16(area[used+2:]))
		if tag == 0 {
			return note, used, len(bytes.Trim(area[used:], "\x00")) == 0
		}
		used += 4
		if n > len(area)-used {
			return nil, 0, false
		}
		if tag == 2 {
			if note != nil {
				return nil, 0, false
			}
			note = area[used : used+n]
			if _, rest, found := bytes.Cut(note, []byte{0}); found && len(bytes.Trim(rest, "\x00")) > 0 {
				return nil, 0, false
			}
		}
		used += n
	}
	return nil, 0, false
}
func ircamChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, 1024)
	if e != nil {
		return nil, e
	}
	layout, e := inspectIRCAM(&Record{}, b)
	if e != nil {
		return nil, e
	}
	order := layout.order
	area := b[16:]
	note, n, ok := ircamNotes(area, order)
	if !ok || fixedField(note) != old.Tags.First("COMMENT") {
		return nil, errCompanion
	}
	v := p.Tags.First("COMMENT")
	if len(v) > len(area)-8 || fixedField([]byte(v)) != v {
		return nil, errCompanion
	}
	next := make([]byte, 0, len(area))
	for pos := 0; pos < n; {
		end := pos + 4 + int(order.Uint16(area[pos+2:]))
		if order.Uint16(area[pos:]) != 2 {
			next = append(next, area[pos:end]...)
		}
		pos = end
	}
	if v != "" {
		next = order.AppendUint16(next, 2)
		next = order.AppendUint16(next, uint16(len(v)))
		next = append(next, v...)
	}
	if len(next) > len(area)-4 {
		return nil, errCompanion
	}
	return []splice{{16, 1024, next[:len(area)]}}, nil
}

func psmChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 12)
	if e != nil {
		return nil, e
	}
	v := p.Tags.First("TITLE")
	if len(v) > 4096 || fixedField([]byte(v)) != v {
		return nil, errCompanion
	}
	var add []byte
	if v != "" {
		add = append(le.AppendUint32([]byte("TITL"), uint32(len(v))), v...)
	}
	var parts []splice
	at := int64(12)
	for range 256 {
		if at+8 > old.Size {
			return nil, errLayout
		}
		header, e := readAt(f, at, 8)
		if e != nil {
			return nil, e
		}
		end := at + 8 + int64(le.Uint32(header[4:]))
		if end > old.Size {
			return nil, errLayout
		}
		switch string(header[:4]) {
		case "TITL":
			if end-at-8 > 4096 || len(parts) != 0 {
				return nil, errCompanion
			}
			parts = append(parts, splice{at, end, add})
		case "SONG":
			if len(parts) == 0 {
				parts = append(parts, splice{at, at, add})
			}
			return sizedParts(parts, 4, int64(le.Uint32(h[4:])), le)
		}
		at = end
	}
	return nil, errLayout
}

// FSB5 sample data offsets are relative to the data region. Keep the
// total movement a multiple of 32, so payload alignment is unchanged.
func bankName(f *os.File, h []byte, v string) ([]splice, error) {
	base := 64 - int64(le.Uint32(h[4:]))*4 + int64(le.Uint32(h[12:]))
	n := int64(le.Uint32(h[16:]))
	if len(v) >= 1024 || n > 65536 || fixedField([]byte(v)) != v {
		return nil, errCompanion
	}
	if n != 0 {
		old, e := readAt(f, base, n)
		if e != nil {
			return nil, e
		}
		if n < 5 || le.Uint32(old) != 4 {
			return nil, errCompanion
		}
		_, tail, ok := bytes.Cut(old[4:], []byte{0})
		if !ok || len(bytes.Trim(tail, "\x00")) != 0 {
			return nil, errCompanion
		}
	}
	size := int(n)
	if size < 5+len(v) {
		size += (len(v) + 5 - size + 31) &^ 31
	}
	name := make([]byte, size)
	le.PutUint32(name, 4)
	copy(name[4:], v)
	return []splice{{16, 20, le.AppendUint32(nil, uint32(size))}, {base, base + n, name}}, nil
}
