package media

import "os"

// Replace NAME/AUTH and related text without interpreting the audio payload.
// IFF metadata precedes BODY. TwinVQ uses the region before its DATA marker.
func voiceChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 16)
	if e != nil {
		return nil, e
	}
	iff := old.Format != "VQF"
	at, end, sizeloc := int64(12), old.Size, int64(4)
	names := []string{"NAME", "AUTH", "(c) ", "ANNO"}
	if !iff {
		at, end, sizeloc = 16, 16+int64(be.Uint32(h[12:])), 12
		names = []string{"NAME", "AUTH", "(c) ", "COMT", "ALBM"}
	}
	keys := map[string]string{"NAME": "TITLE", "AUTH": "ARTIST", "(c) ": "COPYRIGHT", "ALBM": "ALBUM", "COMT": "COMMENT", "ANNO": "COMMENT"}
	place := end
	var parts []splice
	for at < end {
		h, e := readAt(f, at, 8)
		if e != nil {
			return nil, e
		}
		id, n := string(h[:4]), int64(be.Uint32(h[4:]))
		next := at + 8 + n
		if iff && next < end {
			next += n & 1
		}
		if next > end {
			return nil, errLayout
		}
		if id == "BODY" && iff {
			place = at
		}
		if _, changed := p.Tags[keys[id]]; changed {
			if n > 4096 {
				return nil, errCompanion
			}
			parts = append(parts, splice{at, next, nil})
		}
		at = next
	}
	var insert []byte
	for _, name := range names {
		v := p.Tags.First(keys[name])
		if v == "" {
			continue
		}
		if len(v) > 4096 {
			return nil, errCompanion
		}
		insert = be.AppendUint32(append(insert, name...), uint32(len(v)))
		insert = append(insert, v...)
		if iff && len(v)%2 != 0 {
			insert = append(insert, 0)
		}
	}
	if len(insert) > 0 {
		parts = append(parts, splice{place, place, insert})
	}
	return sizedParts(parts, sizeloc, end-sizeloc-4, be)
}
