package media

import (
	"bytes"
	"os"
)

// An extended Bonk ID3 record consists of a NUL and a space, an ordinary
// ID3v2 block and the little-endian record length plus lower-case footer.
// Any leading encoder identification text stays outside the record.
func bonkHeader(f *os.File, r *Record, b []byte, edit bool) (start, at int64, tag idTag, e error) {
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return 0, 0, tag, errLayout
	}
	start, at = int64(i), int64(i)
	tag.version = 3
	if !bytes.HasPrefix(b[i:], []byte("\x00 ID3")) && !bytes.HasPrefix(b[i:], []byte("\x00BONK\x00")) {
		// Other encoder records may precede the audio header. Keep the
		// original read support without rewriting an unknown prefix.
		idx := bytes.Index(b[i:], []byte("\x00BONK\x00"))
		if idx < 0 {
			return 0, 0, tag, errLayout
		}
		if edit {
			return 0, 0, tag, errCompanion
		}
		r.noEmbedded = true
		at += int64(idx)
	}
	if bytes.HasPrefix(b[i:], []byte("\x00 ID3")) {
		h, e := headerAt(f, b, start+2, 10)
		if e != nil {
			return 0, 0, tag, e
		}
		n := syncSize(h[6:])
		if n < 0 || n > maxBlock-10 || h[3] < 3 || h[3] > 4 {
			return 0, 0, tag, errLayout
		}
		n += 10
		if h[3] == 4 && h[5]&16 != 0 {
			n += 10
		}
		end := start + 2 + n
		tail, e := headerAt(f, b, end, 8)
		if e != nil {
			return 0, 0, tag, e
		}
		if string(tail[4:]) != " id3" || int64(le.Uint32(tail)) != n+10 {
			return 0, 0, tag, errLayout
		}
		if !r.fullRead && h[5] == 0 && !edit {
			e = scanID3(f, start+2, n, r, false)
		} else {
			raw, x := headerAt(f, b, start+2, n)
			if x != nil {
				return 0, 0, tag, x
			}
			tag, e = parseID3(raw, r, r.fullRead)
		}
		if e != nil {
			return 0, 0, tag, e
		}
		at = end + 8
	}
	if at+22 >= r.Size {
		return 0, 0, tag, errLayout
	}
	signature, e := headerAt(f, b, at, 6)
	if e != nil {
		return 0, 0, tag, e
	}
	if string(signature) != "\x00BONK\x00" {
		return 0, 0, tag, errLayout
	}
	return start, at, tag, nil
}

func bonkChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, min(old.Size, 8192))
	if e != nil {
		return nil, e
	}
	r := Record{Summary: old.Summary, Tags: Tags{}, fullRead: true}
	start, end, tag, e := bonkHeader(f, &r, b, true)
	if e != nil {
		return nil, e
	}
	if tag.unsafe {
		return nil, errCompanion
	}
	body, e := tag.apply(p)
	if e != nil {
		return nil, e
	}
	n := body.size() + 10
	if n > maxBlock {
		return nil, errCompanion
	}
	// A trailing seek table may contain absolute byte positions. Keep its
	// original offsets, including the size of the existing ID3 envelope.
	tail, e := readAt(f, old.Size-8, 8)
	if e != nil {
		return nil, e
	}
	if string(tail[4:]) == "info" || string(tail[4:]) == "meta" {
		if int64(n) > end-start {
			return nil, errCompanion
		}
		padding := end - start - int64(n)
		if padding > 0 {
			if padding > maxBlock || int64(n)+padding > maxBlock {
				return nil, errCompanion
			}
			body = append(body, make([]byte, padding))
			n += int(padding)
			copy(body[0][6:10], syncBytes(n-20))
		}
	}
	parts := []splice{{start, start, []byte{0, ' '}}}
	for _, v := range body {
		parts = append(parts, splice{start, start, v})
	}
	footer := append(le.AppendUint32(nil, uint32(n)), " id3"...)
	return append(parts, splice{start, end, footer}), nil
}
