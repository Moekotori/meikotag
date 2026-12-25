package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

var le, be = binary.LittleEndian, binary.BigEndian
var errLayout = errors.New("无法安全识别文件区块，已保留原文件")

func readAt(f io.ReaderAt, off, n int64) ([]byte, error) {
	if off < 0 || n < 0 || n > maxBlock {
		return nil, errLayout
	}
	b := make([]byte, n)
	_, err := f.ReadAt(b, off)
	return b, err
}

var id3Keys = map[string]string{
	"TCMP": "COMPILATION", "MVNM": "MOVEMENT", "MVIN": "MOVEMENTNUMBER",
	"TIT2": "TITLE", "TPE1": "ARTIST", "TALB": "ALBUM", "TPE2": "ALBUMARTIST", "TRCK": "TRACKNUMBER",
	"TPOS": "DISCNUMBER", "TDRC": "DATE", "TYER": "DATE", "TCOM": "COMPOSER", "TCON": "GENRE",
	"TEXT": "LYRICIST", "TBPM": "BPM", "TCOP": "COPYRIGHT", "TPUB": "LABEL", "TSRC": "ISRC",
	"TIT1": "GROUPING", "TIT3": "SUBTITLE", "TPE3": "CONDUCTOR", "TPE4": "REMIXER",
	"TSOT": "TITLESORT", "TSOP": "ARTISTSORT", "TSOA": "ALBUMSORT", "TSO2": "ALBUMARTISTSORT",
	"TLAN": "LANGUAGE", "TMOO": "MOOD", "TKEY": "INITIALKEY", "TENC": "ENCODEDBY",
	"TSSE": "ENCODING", "TDOR": "ORIGINALDATE", "TORY": "ORIGINALDATE", "TDRL": "RELEASEDATE", "TOAL": "ORIGINALALBUM",
	"TOPE": "ORIGINALARTIST", "TSOC": "COMPOSERSORT", "TMED": "MEDIA", "USLT": "LYRICS", "COMM": "COMMENT",
}

func syncSize(b []byte) int64 {
	if len(b) < 4 || (b[0]|b[1]|b[2]|b[3])&128 != 0 {
		return -1
	}
	return int64(b[0])<<21 | int64(b[1])<<14 | int64(b[2])<<7 | int64(b[3])
}
func syncBytes(n int) []byte {
	return []byte{byte(n>>21) & 127, byte(n>>14) & 127, byte(n>>7) & 127, byte(n) & 127}
}
func decodeText(enc byte, b []byte) string {
	switch enc {
	case 0, 3:
		return id3Bytes(enc, b)
	case 1, 2:
		var order binary.ByteOrder = be
		if enc == 1 {
			order = le
		}
		if len(b) >= 2 {
			switch be.Uint16(b) {
			case 0xfeff:
				order = be
				b = b[2:]
			case 0xfffe:
				order = le
				b = b[2:]
			}
		}
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = order.Uint16(b[i*2:])
		}
		return strings.TrimRight(string(utf16.Decode(u)), "\x00")
	}
	return ""
}
func splitText(enc byte, b []byte) (string, []byte) {
	if enc == 0 || enc == 3 {
		raw, rest, _ := bytes.Cut(b, []byte{0})
		return decodeText(enc, raw), rest
	}
	for i := 0; i+1 < len(b); i += 2 {
		if b[i] == 0 && b[i+1] == 0 {
			return decodeText(enc, b[:i]), b[i+2:]
		}
	}
	return decodeText(enc, b), nil
}
func encodeText(enc byte, v string, stop bool) []byte {
	var b []byte
	if enc == 1 {
		b = []byte{255, 254}
		for _, u := range utf16.Encode([]rune(v)) {
			b = le.AppendUint16(b, u)
		}
		if stop {
			b = append(b, 0, 0)
		}
	} else {
		b = []byte(v)
		if stop {
			b = append(b, 0)
		}
	}
	return b
}

type idFrame struct {
	key string
	raw []byte
}
type idTag struct {
	year, dayMonth, clock string
	credits               []personCredit
	badRoles              bool
	version               byte
	frames                []idFrame
	unsafe                bool
	coverKind             byte
	primaryFrame          int // one-based, kept separate from user-defined TXXX keys
}

func parseID3(data []byte, r *Record, full bool) (idTag, error) {
	var t idTag
	if len(data) < 10 || string(data[:3]) != "ID3" {
		return t, errLayout
	}
	t.version = data[3]
	n := syncSize(data[6:10])
	if n < 0 || n > int64(len(data)-10) || t.version < 3 || t.version > 4 {
		return t, errLayout
	}
	body := data[10 : 10+n]
	if data[5] != 0 {
		t.unsafe = true // tag-level unsynchronisation, CRCs and footers need their own encoder
		if data[5]&0x40 != 0 && len(body) >= 4 {
			skip := int64(be.Uint32(body)) + 4
			if t.version == 4 {
				skip = syncSize(body)
			}
			if skip < 4 || skip > int64(len(body)) {
				return t, errLayout
			}
			body = body[skip:]
		}
	}
	for len(body) >= 10 {
		if len(t.frames) > 8192 && mpegAudio(r.Format) {
			return t, errLayout
		}
		if body[0] == 0 {
			break
		}
		id := string(body[:4])
		size := int64(be.Uint32(body[4:]))
		if t.version == 4 {
			size = syncSize(body[4:])
		}
		if size < 0 || size > int64(len(body)-10) {
			return t, errLayout
		}
		frame := body[:10+size]
		b := frame[10:]
		body = body[10+size:]
		var key string
		if frame[9] != 0 {
			t.unsafe = true
			key = id3Keys[id]
		} else {
			key = t.decodeFrame(id, b, r, full)
		}
		if full {
			t.frames = append(t.frames, idFrame{key, frame})
		}
	}
	if len(bytes.Trim(body, "\x00")) != 0 {
		t.unsafe = true
	}
	t.finishFields(r)
	return t, nil
}

// Text projections call this directly without rebuilding a synthetic tag.
// Only the full parser supplies APIC and retains raw frames.
func (t *idTag) decodeFrame(id string, b []byte, r *Record, full bool) string {
	key := id3Keys[id]
	if len(b) > 0 {
		enc := b[0]
		switch {
		case id == "POPM":
			r.popmCount++
			if i := ratingOffset(b); i >= 0 {
				key = "RATING"
				r.Tags[key] = append(r.Tags[key], displayRating(b[i]))
			}
		case peopleFrame(id):
			t.people(id, b, r)
		case id == "TYER":
			if t.year != "" {
				r.Tags.addDistinct("DATE", t.year)
			}
			t.year = decodeText(enc, b[1:])
		case id == "TDAT" || id == "TIME":
			key = "DATE"
			if id == "TDAT" {
				t.dayMonth = decodeText(enc, b[1:])
			} else {
				t.clock = decodeText(enc, b[1:])
			}
		case id == "TORY" || id == "TDOR" || id == "MVNM" || id == "MVIN" || id == "TCMP":
			r.Tags.addDistinct(key, decodeText(enc, b[1:]))
		case id == "USLT" || id == "COMM":
			if len(b) >= 4 {
				enc = frameOrder(enc, b[4:])
				desc, rest := splitText(enc, b[4:])
				if desc != "" {
					key += ":" + desc
				}
				if len(r.Tags[key]) > 0 {
					key += ":" + string(b[1:4])
				}
				if full || key == "LYRICS" {
					r.Tags[key] = append(r.Tags[key], decodeText(enc, rest))
				}
			}
		case id == "APIC":
			_, rest, _ := bytes.Cut(b[1:], []byte{0})
			if len(rest) > 0 && (!r.HasCover || rest[0] == 3 && t.coverKind != 3) {
				r.HasCover = true
				if full {
					_, art := splitText(enc, rest[1:])
					t.coverKind = rest[0]
					if len(art) <= MaxCover {
						r.Cover = art
					}
					t.primaryFrame = len(t.frames) + 1
				}
			}
		case id == "UFID" && bytes.HasPrefix(b, []byte(mbOwner)):
			// A UFID owned by another application is opaque, even if its
			// identifier happens to be a valid recording UUID.
			key = "MUSICBRAINZ_TRACKID"
			value := bytes.TrimRight(b[len(mbOwner):], "\x00")
			if !utf8.Valid(value) || bytes.IndexByte(value, 0) >= 0 {
				t.unsafe = true
			} else {
				r.Tags.addID3Values(key, string(value))
			}
		case id == "TXXX":
			enc = frameOrder(enc, b[1:])
			desc, rest := splitText(enc, b[1:])
			key = id3CustomKey(desc)
			if key != "" {
				r.Tags.addID3Values(key, decodeValues(enc, rest)...)
			}
		case strings.HasPrefix(id, "T") && key != "":
			r.Tags[key] = append(r.Tags[key], decodeValues(enc, b[1:])...)
		case id == "SYLT":
			if len(b) > 6 && b[4] == 2 {
				enc = frameOrder(enc, b[6:])
				desc, rest := splitText(enc, b[6:])
				key = "SYLT:" + string(b[1:4]) + ":" + desc
				var text strings.Builder
				for len(rest) > 4 {
					var line string
					line, rest = splitText(enc, rest)
					if len(rest) < 4 {
						break
					}
					ms := be.Uint32(rest)
					rest = rest[4:]
					fmt.Fprintf(&text, "[%02d:%02d.%03d]%s\n", ms/60000, ms/1000%60, ms%1000, strings.ReplaceAll(line, "\n", " "))
				}
				if text.Len() > 0 {
					r.Tags[key] = []string{strings.TrimSuffix(text.String(), "\n")}
				}
			}
		}
	}
	return key
}

func (t idTag) apply(p Patch) (id3Parts, error) {
	if t.unsafe {
		return nil, errors.New("此 ID3 含压缩、扩展或无同步标记，已停止改写")
	}
	if p.id3Target != 0 {
		if err := conversionAllowed(t); err != nil {
			return nil, err
		}
		t.version = p.id3Target
	}
	if t.version == 0 {
		t.version = 4
	}
	enc := byte(3)
	if t.version == 3 {
		enc = 1
	}
	out := id3Parts{make([]byte, 10, 128)}
	push := func(id string, b []byte) {
		var header [10]byte
		copy(header[:4], id)
		if t.version == 4 {
			copy(header[4:8], syncBytes(len(b)))
		} else {
			be.PutUint32(header[4:], uint32(len(b)))
		}
		out.add(header[:])
		out.add(b)
	}
	// A descriptor can occur once per language. Replace in place so the
	// first (default) lyric and its language do not switch on a round trip.
	roles, err := t.putPeople(p.Tags, t.version, enc, p.id3Target != 0, push)
	if err != nil {
		return nil, err
	}
	replaced := make(map[string]bool)
	for i, f := range t.frames {
		if string(f.raw[:4]) == "POPM" {
			payload := f.raw[10:]
			if p.id3Target != 0 {
				push("POPM", payload)
				replaced["RATING"] = true
				continue
			}
			if vs, ok := p.Tags["RATING"]; ok {
				n, err := parseRating(vs)
				i := ratingOffset(payload)
				if err != nil || i < 0 || replaced["RATING"] {
					return nil, errors.New("无法确定评分所有者，已停止改写 POPM")
				}
				b := bytes.Clone(payload)
				b[i] = n
				push("POPM", b)
				replaced["RATING"] = true
			} else {
				out.add(f.raw)
			}
			continue
		}
		if p.id3Target != 0 && f.convertCustom(enc, push) {
			replaced[f.key] = true
			continue
		}
		if roles && peopleFrame(string(f.raw[:4])) {
			continue
		}
		if p.Pictures != nil && string(f.raw[:4]) == "APIC" {
			continue
		}
		if p.ChangeCover && i+1 == t.primaryFrame {
			if len(p.Cover) > 0 {
				pic, err := readAPIC(f.raw, t.version)
				if err != nil {
					return nil, err
				}
				pic.Data, pic.raw = p.Cover, nil
				if err = pic.appendAPIC(&out, t.version, enc); err != nil {
					return nil, err
				}
			}
			continue
		}
		vs, change := p.Tags[f.key]
		if !change {
			if p.id3Target != 0 {
				switch id := string(f.raw[:4]); id {
				case "PRIV", "POPM", "PCNT", "UFID":
					push(id, f.raw[10:])
					continue
				default:
					return nil, fmt.Errorf("不能无损转换 %s 帧", id)
				}
			}
			out.add(f.raw)
			continue
		}
		if replaced[f.key] || len(vs) == 0 || len(f.raw) < 14 {
			continue
		}
		id := string(f.raw[:4])
		switch id {
		case "USLT", "COMM":
			desc, _ := splitText(f.raw[10], f.raw[14:])
			for _, v := range vs {
				b := append([]byte{enc}, f.raw[11:14]...)
				b = append(b, encodeText(enc, desc, true)...)
				push(id, append(b, encodeText(enc, v, false)...))
			}
			replaced[f.key] = true
		case "SYLT":
			if len(f.raw) < 16 {
				return nil, errLayout
			}
			b, err := syltPayload(enc, strings.TrimPrefix(f.key, "SYLT:"), vs[0])
			if err != nil {
				return nil, err
			}
			b[5] = f.raw[15]
			push(id, b)
			replaced[f.key] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(p.Tags)) {
		vs := p.Tags[key]
		if replaced[key] || len(vs) == 0 {
			continue
		}
		if role, _ := roleLabel(key); role != "" {
			continue
		}
		if key == "DATE" && t.version == 3 && len(vs) == 1 && writeV23Date(vs[0], enc, push) {
			continue
		}
		if key == "MUSICBRAINZ_TRACKID" {
			if err := validateRecordingID(vs[0]); err != nil {
				return nil, err
			}
			push("UFID", append([]byte(mbOwner), vs[0]...))
			continue
		}
		id := "TXXX"
		for frame, field := range id3Keys {
			if field == key && frame != "TYER" && frame != "TORY" {
				id = frame
				break
			}
		}
		if t.version == 3 && (id == "TDRL" || id == "TDOR" || id == "TMOO") {
			id = "TXXX"
		}
		if key == "DATE" && t.version == 3 && len(vs[0]) == 4 {
			id = "TYER"
		}
		if key == "ORIGINALDATE" && t.version == 3 && len(vs) == 1 && len(vs[0]) == 4 && strings.Trim(vs[0], "0123456789") == "" {
			id = "TORY"
		}
		kind, desc, _ := strings.Cut(key, ":")
		if kind == "SYLT" {
			b, err := syltPayload(enc, desc, vs[0])
			if err != nil {
				return nil, err
			}
			push("SYLT", b)
			continue
		}
		if kind == "LYRICS" || kind == "COMMENT" {
			id = "USLT"
			if kind == "COMMENT" {
				id = "COMM"
			}
			for _, v := range vs {
				b := append([]byte{enc, 'u', 'n', 'd'}, encodeText(enc, desc, true)...)
				push(id, append(b, encodeText(enc, v, false)...))
			}
			continue
		}
		b := []byte{enc}
		if id == "TXXX" {
			b = append(b, encodeText(enc, id3CustomName(key), true)...)
		}
		b = append(b, encodeText(enc, strings.Join(vs, "\x00"), false)...)
		push(id, b)
	}
	if p.Pictures != nil {
		for _, pic := range p.Pictures {
			if err := pic.appendAPIC(&out, t.version, enc); err != nil {
				return nil, err
			}
		}
	} else if p.ChangeCover && t.primaryFrame == 0 && len(p.Cover) > 0 {
		if err := (Picture{Kind: 3, Data: p.Cover}).appendAPIC(&out, t.version, enc); err != nil {
			return nil, err
		}
	}
	size := out.size()
	if size > maxBlock {
		return nil, errLayout
	}
	copy(out[0], "ID3")
	out[0][3] = t.version
	copy(out[0][6:10], syncBytes(size-10))
	return out, nil
}
