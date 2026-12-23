package media

import (
	"bytes"
	"os"
)

// DTS-HD master files can store a zero-terminated FILEINFO block on
// either side of the stream. Raw core + extension frames cannot.
func dtsChunks(f *os.File, r *Record, b []byte) (splice, error) {
	var found bool
	var pos int64
	info := splice{start: r.Size, end: r.Size}
	for count := 0; pos < r.Size; count++ {
		if count >= 128 || pos > r.Size-16 {
			return splice{}, errLayout
		}
		h, e := headerAt(f, b, pos, 16)
		if e != nil {
			return splice{}, e
		}
		id := string(h[:8])
		n := int64(be.Uint64(h[8:]))
		if pos == 0 && id != "DTSHDHDR" || n < 0 || n > r.Size-pos-16 {
			return splice{}, errLayout
		}
		if n < 4 {
			r.noEmbedded = true
		}
		pos += 16
		switch id {
		case "STRMDATA":
			if n < 16 || found {
				return splice{}, errLayout
			}
			p, e := headerAt(f, b, pos, 16)
			if e != nil {
				return splice{}, e
			}
			core := dtsCore(p)
			if core.rate > 0 && core.size >= 12 && int64(core.size) <= n {
				r.Rate, r.Channels = core.rate, core.channels
			} else if be.Uint32(p) != 0x64582025 {
				return splice{}, errLayout
			}
			r.Codec, found = "DTS-HD", true
		case "FILEINFO":
			if info.start != r.Size || n > 65536 || n < 4 {
				r.noEmbedded = true
				break
			}
			data, e := headerAt(f, b, pos, n)
			if e != nil {
				return splice{}, e
			}
			v, tail, ok := bytes.Cut(data, []byte{0})
			if !ok || len(bytes.Trim(tail, "\x00")) != 0 {
				r.noEmbedded = true
				break
			}
			r.setDiscTag("COMMENT", fixedField(v))
			info = splice{start: pos - 16, end: pos + n}
		}
		pos += n
	}
	if !found {
		return splice{}, errLayout
	}
	return info, nil
}

func dtsInfoChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	r := Record{Summary: old.Summary, Tags: Tags{}}
	info, e := dtsChunks(f, &r, nil)
	if e != nil {
		return nil, e
	}
	v := p.Tags.First("COMMENT")
	if r.noEmbedded || len(v) >= 65536 || fixedField([]byte(v)) != v {
		return nil, errCompanion
	}
	if info.end == old.Size && v == "" {
		return []splice{info}, nil
	}
	// A field ahead of other chunks may have absolute pointers after it.
	// Keep its full slot, including the terminator and padding.
	n := int64((len(v) + 4) &^ 3)
	if info.end != old.Size {
		n = info.end - info.start - 16
		if int64(len(v)) >= n {
			return nil, errCompanion
		}
	}
	info.data = make([]byte, 16+n)
	copy(info.data, "FILEINFO")
	be.PutUint64(info.data[8:], uint64(n))
	copy(info.data[16:], v)
	return []splice{info}, nil
}
