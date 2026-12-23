package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// A splice replaces [start,end). All other bytes, including unknown chunks,
// are copied verbatim, using 64-bit offsets even on files larger than 4 GiB.
type byteOrder interface {
	binary.ByteOrder
	binary.AppendByteOrder
}
type splice struct {
	start, end int64
	data       []byte
}
type layout struct {
	src                      *os.File
	r                        *Record
	full                     bool
	preparing                bool
	artOnly                  bool
	tag                      idTag
	v1                       []byte
	idStart, idEnd, appendAt int64
	parentSizeAt, parentLen  int64
	dstIndexSize             int64
	info                     []splice
	aiffText                 []splice
	wide, large              bool
	ds64                     int64
	bext, endPad             int64
	order                    byteOrder
	kind                     string
	pcm                      *PCMDecoder
}

func (l *layout) inspect() error {
	h, err := readAt(l.src, 0, min(40, l.r.Size))
	if err != nil {
		return err
	}
	if len(h) < 10 {
		return errLayout
	}
	l.order = le
	l.kind = string(h[:4])
	switch l.kind {
	case "FORM":
		return l.aiff(h)
	case "PSF\x12":
		if l.r.Format != "DSF" || l.preparing || l.artOnly || l.pcm != nil {
			return errLayout
		}
		l.r.Format = dreamcast
		return l.r.readExtra(l.src, readPSF, l.full, TagPath(l.r.Path))
	case "DSD ":
		return l.dsf(h)
	case "FRM8":
		return l.dff(h)
	case "RIFF", "RIFX", "RF64", "BW64", "riff":
		return l.wave(h)
	default:
		if l.r.Format == "DSD" {
			return l.r.readDisc(l.src, l.full, TagPath(l.r.Path))
		}
		if l.r.Format != "AAC" {
			return errLayout
		}
		l.kind = "ADTS"
		start := int64(0)
		if string(h[:3]) == "ID3" {
			start = 10 + syncSize(h[6:10])
			if err = l.id3(0, start, 0, start); err != nil {
				return err
			}
		}
		return l.adts(start)
	}
}
func (l *layout) id3(off, n, start, end int64) error {
	if n < 10 || l.idEnd != 0 {
		return errLayout
	}
	l.idStart, l.idEnd = start, end
	if l.artOnly {
		return scanID3(l.src, off, n, l.r, true)
	}
	if !l.full {
		if e := scanID3(l.src, off, n, l.r, false); e == nil {
			return nil
		}
	}
	b, err := readAt(l.src, off, n)
	if err != nil {
		return err
	}
	l.tag, err = parseID3(b, l.r, l.full)
	return err
}
func (l *layout) dsf(h []byte) error {
	if len(h) < 28 || le.Uint64(h[4:]) != 28 {
		return errLayout
	}
	l.r.Format = "DSF"
	l.r.Codec = "DSD"
	l.r.Bits = 1
	size := l.r.Size
	pointer := int64(le.Uint64(h[20:]))
	if pointer < 0 || pointer > size {
		return errLayout
	}
	if pointer != 0 {
		size = pointer
	}
	data := false
	for off, steps := int64(28), 0; off+12 <= size && steps < 10000; steps++ {
		ch, err := readAt(l.src, off, 12)
		if err != nil {
			return err
		}
		n := int64(le.Uint64(ch[4:]))
		if n < 12 || n > size-off {
			return errLayout
		}
		switch string(ch[:4]) {
		case "fmt ":
			if n < 48 {
				return errLayout
			}
			b, err := readAt(l.src, off+12, 36)
			if err != nil {
				return err
			}
			l.r.Channels = int(le.Uint32(b[12:]))
			l.r.Rate = int(le.Uint32(b[16:]))
			bits := le.Uint32(b[20:])
			if bits == 1 || bits == 8 {
				l.r.Stream.LSB = bits == 1
				l.r.Stream.Block = int(le.Uint32(b[32:]))
				l.r.Stream.Samples = int64(le.Uint64(b[24:]))
			}
			if l.r.Rate > 0 {
				l.r.Millis = int64(le.Uint64(b[24:])) * 1000 / int64(l.r.Rate)
			}
		case "data":
			l.r.Stream.Offset, l.r.Stream.Size = off+12, n-12
			data = true
		}
		off += n
	}
	if !data {
		return errLayout
	}
	l.appendAt = size
	if pointer != 0 {
		head, err := readAt(l.src, pointer, 10)
		if err != nil {
			return err
		}
		total := syncSize(head[6:]) + 10
		if total < 10 || total > l.r.Size-pointer {
			return errLayout
		}
		return l.id3(pointer, total, pointer, pointer+total)
	}
	return nil
}
func (l *layout) dff(h []byte) error {
	if len(h) < 16 || string(h[12:16]) != "DSD " {
		return errLayout
	}
	l.r.Format = "DFF"
	l.r.Codec = "DSD"
	l.r.Bits = 1
	l.appendAt = int64(be.Uint64(h[4:])) + 12
	if l.appendAt > l.r.Size || l.appendAt < 16 {
		return errLayout
	}
	var sound, dstFrames int64
	var walk func(int64, int64, bool) error
	walk = func(off, limit int64, inProp bool) error {
		for steps := 0; off+12 <= limit; steps++ {
			if steps >= 65536 {
				return errLayout
			}
			hdr, err := readAt(l.src, off, 12)
			if err != nil {
				return err
			}
			n := int64(be.Uint64(hdr[4:]))
			pos := off + 12
			if n < 0 || n > limit-pos {
				return errLayout
			}
			next := pos + n
			if n%2 != 0 && next < limit {
				next++
			}
			switch string(hdr[:4]) {
			case "ID3 ", "id3 ":
				if err = l.id3(pos, n, off, next); err != nil {
					return err
				}
				if inProp {
					l.parentSizeAt = limit - l.parentLen - 8
				}
			case "PROP":
				if !inProp && n >= 4 {
					l.parentLen = n
					if err = walk(pos+4, pos+n, true); err != nil {
						return err
					}
				}
			case "FS  ":
				if n >= 4 {
					b, e := readAt(l.src, pos, 4)
					if e != nil {
						return e
					}
					l.r.Rate = int(be.Uint32(b))
				}
			case "CHNL":
				if n >= 2 {
					b, e := readAt(l.src, pos, 2)
					if e != nil {
						return e
					}
					l.r.Channels = int(be.Uint16(b))
				}
			case "DSD ":
				l.r.Stream.Offset, l.r.Stream.Size, l.r.Stream.Block = pos, n, 1
				sound = n
			case "DST ":
				sound = n
				l.r.Codec = "DST"
				if n >= 18 {
					t, e := readAt(l.src, pos, 18)
					if e != nil {
						return e
					}
					if string(t[:4]) == "FRTE" && be.Uint64(t[4:]) == 6 && be.Uint16(t[16:]) == 75 {
						dstFrames = int64(be.Uint32(t[12:]))
						l.r.Stream.Offset, l.r.Stream.Size = pos, n
					}
				}
			case "DSTI":
				if l.r.Stream.Index != 0 && l.preparing {
					return errLayout
				}
				l.r.Stream.Index, l.dstIndexSize = pos, n
			}
			off = next
		}
		return nil
	}
	if err := walk(16, l.appendAt, false); err != nil {
		return err
	}
	if sound == 0 {
		return errLayout
	}
	if l.r.Codec == "DST" && dstFrames > 0 && dstFrames <= sound/12 && l.r.Rate > 0 && l.r.Rate%75 == 0 {
		l.r.Millis = dstFrames * 1000 / 75
		l.r.Stream.Samples = dstFrames * int64(l.r.Rate/75)
		if l.dstIndexSize != dstFrames*12 {
			l.r.Stream.Index = 0
		}
	}
	if l.r.Codec == "DSD" && l.r.Rate > 0 && l.r.Channels > 0 {
		l.r.Millis = sound * 8000 / int64(l.r.Rate) / int64(l.r.Channels)
	}
	return nil
}

var waveTail = []byte{0xf3, 0xac, 0xd3, 0x11, 0x8c, 0xd1, 0, 0xc0, 0x4f, 0x8e, 0xdb, 0x8a}
var infoKeys = map[string]string{"TITL": "TITLE", "IRPD": "ALBUM", "GNRE": "GENRE", "YEAR": "DATE", "INAM": "TITLE", "IART": "ARTIST", "IPRD": "ALBUM", "ICRD": "DATE", "IGNR": "GENRE", "ITRK": "TRACKNUMBER", "IPRT": "TRACKNUMBER", "ICMT": "COMMENT", "ICOP": "COPYRIGHT", "ISFT": "ENCODING", "IWRI": "LYRICIST", "IMUS": "COMPOSER", "IENG": "ENGINEER", "ILNG": "LANGUAGE", "IPUB": "LABEL", "ISBJ": "SUBTITLE"}

func (l *layout) wave(h []byte) error {
	if len(h) < 12 {
		return errLayout
	}
	r := l.r
	l.large = l.kind == "RF64" || l.kind == "BW64"
	l.wide = l.kind == "riff"
	off, head, align := int64(12), int64(8), int64(2)
	r.Format = "WAV"
	if l.kind == "RIFX" {
		l.order = be
		r.Format = l.kind
	}
	if l.large {
		r.Format = l.kind
	}
	l.appendAt = r.Size
	if l.wide {
		if len(h) < 40 || string(h[24:28]) != "wave" || !bytes.Equal(h[28:40], waveTail) {
			return errLayout
		}
		off, head, align = 40, 24, 8
		r.Format = "W64"
		if n := int64(le.Uint64(h[16:])); n >= 40 && n <= r.Size {
			l.appendAt = n
		}
	} else {
		if string(h[8:12]) != "WAVE" {
			return errLayout
		}
		if !l.large {
			if n := int64(l.order.Uint32(h[4:])) + 8; n >= 20 && n <= r.Size {
				l.appendAt = n
			}
		}
	}
	var extended, data, byteRate, block, fact int64
	var gotData bool
	infos := make(Tags)
	var bwf []byte
	for steps := 0; off+head <= l.appendAt; steps++ {
		if steps > 65536 {
			return errLayout
		}
		hdr, err := readAt(l.src, off, head)
		if err != nil {
			return err
		}
		name := string(hdr[:4])
		pos := off + head
		n := int64(l.order.Uint32(hdr[4:]))
		if l.wide {
			n = int64(le.Uint64(hdr[16:])) - 24
		}
		if name == "data" && n == 0xffffffff {
			if l.large && extended > 0 {
				n = extended
			} else {
				return errLayout
			}
		}
		if n < 0 || n > l.appendAt-pos {
			return errLayout
		}
		next := pos + (n+align-1)/align*align
		if pos+n == l.appendAt {
			next = l.appendAt
		}
		switch name {
		case "ds64":
			if n >= 24 {
				b, e := readAt(l.src, pos, 24)
				if e != nil {
					return e
				}
				l.ds64 = pos
				extended = int64(le.Uint64(b[8:]))
				if limit := int64(le.Uint64(b)) + 8; limit >= next && limit <= r.Size {
					l.appendAt = limit
				}
			}
		case "fmt ":
			if n < 16 {
				return errLayout
			}
			b, e := readAt(l.src, pos, min(n, 40))
			if e != nil {
				return e
			}
			codec := l.order.Uint16(b)
			r.Channels = int(l.order.Uint16(b[2:]))
			r.Rate = int(l.order.Uint32(b[4:]))
			byteRate = int64(l.order.Uint32(b[8:]))
			block = int64(l.order.Uint16(b[12:]))
			r.Bits = int(l.order.Uint16(b[14:]))
			if codec == 65534 && len(b) >= 40 {
				codec = l.order.Uint16(b[24:])
				if bits := l.order.Uint16(b[18:]); bits > 0 {
					r.Bits = int(bits)
				}
			}
			if l.pcm != nil {
				if l.pcm.block != 0 {
					return errLayout
				}
				l.pcm.codec, l.pcm.block, l.pcm.bits = codec, int(block), int(l.order.Uint16(b[14:]))
				l.pcm.fmtAt, l.pcm.fmtSize = pos, n
			}
			switch codec {
			case 1:
				r.Codec = "PCM"
			case 2:
				r.Codec = "MS ADPCM"
			case 17:
				r.Codec = "IMA ADPCM"
			case 3:
				r.Codec = "IEEE Float"
			case 6:
				r.Codec = "A-Law"
			case 7:
				r.Codec = "µ-Law"
			default:
				r.Codec = fmt.Sprintf("WAVE 0x%04X", codec)
			}
		case "fact":
			if n >= 4 {
				b, e := readAt(l.src, pos, 4)
				if e != nil {
					return e
				}
				fact = int64(l.order.Uint32(b))
				if l.pcm != nil {
					l.pcm.declared = fact
				}
			}
		case "data":
			if l.pcm != nil && n > 0 {
				l.pcm.add(pos, n)
			}
			data += n
			gotData = true
		case "ID3 ", "id3 ", "ID32":
			if n > 0 && l.pcm == nil {
				if err = l.id3(pos, n, off, next); err != nil {
					return err
				}
			}
		case "LIST", "list":
			if !l.artOnly && n >= 4 && n < 4<<20 {
				b, e := readAt(l.src, pos, n)
				if e != nil {
					return e
				}
				if string(b[:4]) == "INFO" {
					l.info = append(l.info, splice{off, next, b})
					_, _ = l.patchInfo(b, infos, nil)
				}
			}
		case "bext":
			if n >= 330 {
				l.bext = pos
				bwf, err = readAt(l.src, pos, 330)
				if err != nil {
					return err
				}
			}
		}
		off = next
	}
	if !gotData || r.Rate == 0 || l.large && l.ds64 == 0 {
		return errLayout
	}
	if off != l.appendAt {
		l.tag.unsafe = true
	} else if off%align != 0 && l.idEnd == 0 {
		// Some recorders omit the pad bytes on their final data chunk.
		// Materialise them before appending, outside the sound payload.
		l.endPad = align - off%align
	}
	if byteRate == 0 {
		byteRate = int64(r.Rate) * block
	}
	if byteRate > 0 {
		r.Millis = data * 1000 / byteRate
		r.Kbps = int(byteRate * 8 / 1000)
	}
	if (r.Codec == "MS ADPCM" || r.Codec == "IMA ADPCM") && fact > 0 && fact < 0xffffffff {
		r.Millis = sampleTime(fact, r.Rate)
	}
	for k, v := range infos {
		if r.Tags.First(k) == "" {
			r.Tags[k] = v
		}
	}
	if bwf != nil {
		for k, b := range map[string][]byte{"BWF_DESCRIPTION": bwf[:256], "BWF_ORIGINATOR": bwf[256:288], "BWF_DATE": bwf[320:330]} {
			if v := strings.TrimSpace(legacy(b)); v != "" && r.Tags.First(k) == "" {
				r.Tags[k] = []string{v}
			}
		}
	}
	return nil
}

// Rebuild only the edited INFO subchunks. Preserve unknown subchunks,
// original encodings, padding and broadcast/iXML data byte for byte.
func (l *layout) patchInfo(b []byte, tags Tags, changes Tags) ([]byte, error) {
	out := []byte("INFO")
	for off := 4; off < len(b); {
		if off+8 > len(b) {
			return nil, errLayout
		}
		id := string(b[off : off+4])
		n := int(l.order.Uint32(b[off+4:]))
		end := off + 8 + n
		next := end + n%2
		if end > len(b) {
			return nil, errLayout
		}
		if next > len(b) {
			next = end
		}
		k := infoKeys[id]
		if k != "" && tags != nil {
			// Existing standard INFO chunks win over aliases regardless of order.
			alias := id == "TITL" || id == "IRPD" || id == "GNRE" || id == "YEAR"
			if v := legacy(b[off+8 : end]); v != "" && (!alias || len(tags[k]) == 0) {
				tags[k] = []string{v}
			}
		}
		if v, ok := changes[k]; ok {
			if len(v) > 0 {
				val := append([]byte(strings.Join(v, " / ")), 0)
				out = append(out, id...)
				out = l.order.AppendUint32(out, uint32(len(val)))
				out = append(out, val...)
				if len(val)%2 == 1 {
					out = append(out, 0)
				}
			}
		} else {
			out = append(out, b[off:next]...)
		}
		off = next
	}
	return out, nil
}
func (l *layout) chunk(key string, data []byte) []byte {
	header, pad := l.chunkHeader(key, len(data))
	out := make([]byte, 0, len(header)+len(data)+pad)
	out = append(out, header...)
	out = append(out, data...)
	return out[:len(out)+pad]
}
func (l *layout) chunkHeader(key string, size int) ([]byte, int) {
	if l.kind == "DSD " || l.kind == "ADTS" {
		return nil, 0
	}
	out := []byte(key)
	align := 2
	switch {
	case l.kind == "FRM8":
		out = be.AppendUint64(out, uint64(size))
	case l.wide:
		out = append(out, waveTail...)
		out = le.AppendUint64(out, uint64(24+size))
		align = 8
	default:
		out = l.order.AppendUint32(out, uint32(size))
	}
	return out, (align - (len(out)+size)%align) % align
}
func (l *layout) edits(p Patch) ([]splice, error) {
	var parts []splice
	var regular Tags
	for k, vs := range p.Tags {
		if strings.HasPrefix(k, "BWF_") && l.bext != 0 {
			var pos, n int64
			switch k {
			case "BWF_DESCRIPTION":
				pos, n = l.bext, 256
			case "BWF_ORIGINATOR":
				pos, n = l.bext+256, 32
			case "BWF_DATE":
				pos, n = l.bext+320, 10
			default:
				return nil, errors.New("此广播扩展字段只读")
			}
			v := strings.Join(vs, " / ")
			if int64(len(v)) > n || strings.IndexFunc(v, func(c rune) bool { return c > 126 || c < 32 }) >= 0 {
				return nil, fmt.Errorf("广播扩展字段 %s 最多允许 %d 个可打印 ASCII 字符", k, n)
			}
			data := make([]byte, n)
			copy(data, v)
			parts = append(parts, splice{pos, pos + n, data})
			continue
		}
		if regular == nil {
			regular = Tags{}
		}
		regular[k] = vs
	}
	p.Tags = regular
	if p.Empty() {
		slices.SortFunc(parts, func(a, b splice) int { return int(a.start - b.start) })
		return parts, nil
	}
	wire := p
	var err error
	wire.Tags, err = packedNumbers(l.r.Tags, p.Tags, false)
	if err != nil {
		return nil, err
	}
	tag, err := l.tag.apply(wire)
	if err != nil {
		return nil, err
	}
	id := "id3 "
	if l.kind == "FRM8" || l.kind == "FORM" {
		id = "ID3 "
	}
	if l.idEnd == 0 {
		l.idStart, l.idEnd = l.appendAt, l.appendAt
	}
	parts = l.spliceID3(parts, id, tag)
	if l.v1 != nil && p.id3Target == 0 {
		if data := patchV1(l.v1, p.Tags); data != nil {
			parts = append(parts, splice{l.r.Size - 128, l.r.Size, data})
		}
	}
	if l.kind == "FORM" {
		parts = append(parts, l.aiffSplices(p.Tags)...)
	}
	for _, chunk := range l.info {
		updated, e := l.patchInfo(chunk.data, nil, p.Tags)
		if e != nil {
			return nil, fmt.Errorf("LIST/INFO · %w", e)
		}
		if !bytes.Equal(updated, chunk.data) {
			chunk.data = l.chunk("LIST", updated)
			parts = append(parts, chunk)
		}
	}
	var delta int64
	for _, p := range parts {
		delta += int64(len(p.data)) - (p.end - p.start)
	}
	newEnd := l.appendAt + delta
	put64 := func(pos, n int64, order byteOrder) {
		parts = append(parts, splice{pos, pos + 8, order.AppendUint64(nil, uint64(n))})
	}
	switch {
	case l.kind == "ADTS":
	case l.kind == "DSD ":
		put64(12, l.r.Size+delta, le)
		put64(20, l.idStart, le)
	case l.kind == "FRM8":
		if delta != 0 && l.dstIndexSize != 0 && l.r.Codec == "DST" && (l.r.Stream.Offset == 0 || l.idStart < l.r.Stream.Offset) {
			index, e := l.shiftDSTIndex(delta)
			if e != nil {
				return nil, e
			}
			if index.data != nil {
				parts = append(parts, index)
			}
		}
		put64(4, newEnd-12, be)
		if l.parentSizeAt != 0 {
			put64(l.parentSizeAt, l.parentLen+delta, be)
		}
	case l.wide:
		put64(16, newEnd, le)
	case l.large:
		put64(l.ds64, newEnd-8, le)
	default:
		if newEnd-8 >= 0xffffffff {
			return nil, errors.New("32 位文件容器已超过 4 GiB，不能直接扩大")
		}
		parts = append(parts, splice{4, 8, l.order.AppendUint32(nil, uint32(newEnd-8))})
	}
	slices.SortStableFunc(parts, func(a, b splice) int { return int(a.start - b.start) })
	return parts, nil
}
