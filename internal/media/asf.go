package media

import (
	"context"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf16"
)

// The base ASF tag is handled by TagLib. Its property map omits additional
// lyric lanes and flattens the Author string. Keep the individual artists in
// WM/ARTISTS, with one primary descriptor and the rest in Metadata Library.
const (
	asfHead      = "\x30\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c"
	asfFile      = "\xa1\xdc\xab\x8c\x47\xa9\xcf\x11\x8e\xe4\x00\xc0\x0c\x20\x53\x65"
	asfExtra     = "\x40\xa4\xd0\xd2\x07\xe3\xd2\x11\x97\xf0\x00\xa0\xc9\x5e\xa8\x50"
	asfExtension = "\xb5\x03\xbf\x5f\x2e\xa9\xcf\x11\x8e\xe3\x00\xc0\x0c\x20\x53\x65"
	asfLibrary   = "\x94\x1c\x23\x44\x98\x94\xd1\x49\xa1\x41\x1d\x13\x4e\x45\x70\x54"
)

func isASF(format string) bool { return format == "WMA" || format == "ASF" }

type asfDescriptor struct {
	raw        []byte
	name, text string
}
type asfTable struct {
	start, end int
	library    bool
	records    []asfDescriptor
}
type asfLayout struct {
	header                []byte
	extension, properties int
	primary, secondary    *asfTable
}

func decodeASF(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = le.Uint16(b[2*i:])
	}
	return strings.TrimRight(string(utf16.Decode(u)), "\x00")
}
func encodeASF(s string) []byte {
	b := make([]byte, 0, 2*len(s)+2)
	for _, c := range utf16.Encode([]rune(s)) {
		b = le.AppendUint16(b, c)
	}
	return append(b, 0, 0)
}

func parseASFLanes(b []byte, start int, library bool) (*asfTable, error) {
	if len(b) < 26 {
		return nil, errLayout
	}
	t := &asfTable{start: start, end: start + len(b), library: library}
	count := int(le.Uint16(b[24:]))
	buf := b[26:]
	for range count {
		var name, value []byte
		var typ uint16
		raw := buf
		if library {
			if len(buf) < 12 {
				return nil, errLayout
			}
			n, m := int(le.Uint16(buf[4:])), int(le.Uint32(buf[8:]))
			typ = le.Uint16(buf[6:])
			if le.Uint32(buf) != 0 {
				typ = 0xffff
			} // per-stream and translated metadata
			if 12+n+m > len(buf) {
				return nil, errLayout
			}
			name, value, buf = buf[12:12+n], buf[12+n:12+n+m], buf[12+n+m:]
		} else {
			if len(buf) < 6 {
				return nil, errLayout
			}
			n := int(le.Uint16(buf))
			if 6+n > len(buf) {
				return nil, errLayout
			}
			typ = le.Uint16(buf[2+n:])
			m := int(le.Uint16(buf[4+n:]))
			if 6+n+m > len(buf) {
				return nil, errLayout
			}
			name, value, buf = buf[2:2+n], buf[6+n:6+n+m], buf[6+n+m:]
		}
		d := asfDescriptor{raw: raw[:len(raw)-len(buf)]}
		if typ == 0 && len(name)%2 == 0 && len(value)%2 == 0 {
			d.name = strings.ToUpper(decodeASF(name))
			if asfKey(d.name) != "" {
				d.text = decodeASF(value)
			}
		}
		t.records = append(t.records, d)
	}
	if len(buf) != 0 {
		return nil, errLayout
	}
	return t, nil
}

func (l *asfLayout) objects(start, end int, extension bool) error {
	for at := start; at < end; {
		if end-at < 24 {
			return errLayout
		}
		b := l.header[at:end]
		size := int(le.Uint64(b[16:]))
		if size < 24 || size > len(b) {
			return errLayout
		}
		var err error
		switch string(b[:16]) {
		case asfFile:
			if extension || size < 48 || l.properties != 0 {
				return errLayout
			}
			l.properties = at
		case asfExtra:
			if extension || l.primary != nil {
				return errLayout
			}
			l.primary, err = parseASFLanes(b[:size], at, false)
		case asfExtension:
			if extension || size < 46 || int(le.Uint32(b[42:])) != size-46 || l.extension != 0 {
				return errLayout
			}
			l.extension = at
			err = l.objects(at+46, at+size, true)
		case asfLibrary:
			if !extension || l.secondary != nil {
				return errLayout
			}
			l.secondary, err = parseASFLanes(b[:size], at, true)
		}
		if err != nil {
			return err
		}
		at += size
	}
	return nil
}
func asfHeader(f *os.File) (*asfLayout, error) {
	first, e := readAt(f, 0, 30)
	if e != nil || string(first[:16]) != asfHead {
		return nil, errLayout
	}
	size := int64(le.Uint64(first[16:]))
	if size < 30 || size > maxBlock {
		return nil, errLayout
	}
	b, e := readAt(f, 0, size)
	if e != nil {
		return nil, e
	}
	l := &asfLayout{header: b}
	if e = l.objects(30, len(b), false); e != nil {
		return nil, e
	}
	return l, nil
}

func asfKey(name string) string {
	switch name {
	case "WM/GENRE":
		return "GENRE"
	case "WM/ALBUMARTIST":
		return "ALBUMARTIST"
	case "WM/ARTISTS":
		return "ARTISTS"
	}
	if strings.HasPrefix(name, "WM/LYRICS_") {
		return logicalName(name[3:])
	}
	if k, ok := strings.CutPrefix(name, "X-MEIKOTAG/"); ok {
		return logicalName(k)
	}
	return ""
}
func readASFAux(r *Record) {
	f, err := os.Open(r.Path)
	if err != nil {
		return
	}
	defer f.Close()
	l, err := asfHeader(f)
	if err != nil {
		return
	}
	keys := make(Tags)
	for _, t := range []*asfTable{l.primary, l.secondary} {
		if t == nil {
			continue
		}
		for _, d := range t.records {
			if k := asfKey(d.name); k != "" && d.text != "" {
				keys[k] = append(keys[k], d.text)
			}
		}
	}
	for k, v := range keys {
		if k == "ARTISTS" && len(v) > 1 && r.Tags.First("ARTIST") == strings.Join(v, " / ") {
			r.Tags["ARTIST"] = v
			delete(r.Tags, "ARTISTS")
		} else {
			r.Tags[k] = v
		}
	}
}
func asfPatches(old Record, p Tags) (Tags, Tags) {
	standard, extra := p.Copy(), Tags{}
	for k, vs := range p {
		if strings.HasPrefix(k, "LYRICS:") {
			name := "WM/" + diskName(k)
			if !strings.HasPrefix(name, "WM/LYRICS_") {
				name = "X-MeikoTag/" + diskName(k)
			}
			extra[name] = vs
			delete(standard, k)
		}
	}
	for _, field := range [][2]string{{"GENRE", "WM/Genre"}, {"ALBUMARTIST", "WM/AlbumArtist"}, {"ARTISTS", "WM/ARTISTS"}} {
		k, name := field[0], field[1]
		vs, changed := p[k]
		if !changed {
			vs = old.Tags[k]
		}
		if len(vs) > 1 || len(old.Tags[k]) > 1 {
			extra[name] = vs
		}
	}
	artists, ok := p["ARTIST"]
	if !ok {
		artists = old.Tags["ARTIST"]
	}
	if len(artists) > 1 || len(old.Tags["ARTIST"]) > 1 {
		if len(artists) > 1 {
			standard["ARTIST"] = []string{strings.Join(artists, " / ")}
			extra["WM/ARTISTS"] = artists
		} else {
			extra["WM/ARTISTS"] = nil
		}
	}
	return standard, extra
}
func (t *asfTable) render(changes Tags) ([]byte, error) {
	guid := asfExtra
	if t.library {
		guid = asfLibrary
	}
	b := append([]byte(guid), make([]byte, 10)...)
	count := 0
	names := map[string]bool{}
	for k := range changes {
		names[strings.ToUpper(k)] = true
	}
	for _, d := range t.records {
		if names[d.name] {
			continue
		}
		b = append(b, d.raw...)
		count++
	}
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		n := encodeASF(name)
		if len(n) > 65535 {
			return nil, errLayout
		}
		for i, v := range changes[name] {
			val := encodeASF(v)
			if (i > 0 || len(val) > 65535) != t.library {
				continue
			}
			if t.library {
				b = append(b, 0, 0, 0, 0)
				b = le.AppendUint16(b, uint16(len(n)))
				b = append(b, 0, 0)
				b = le.AppendUint32(b, uint32(len(val)))
				b = append(b, n...)
			} else {
				b = le.AppendUint16(b, uint16(len(n)))
				b = append(b, n...)
				b = append(b, 0, 0)
				b = le.AppendUint16(b, uint16(len(val)))
			}
			b = append(b, val...)
			count++
		}
	}
	if count > 65535 || len(b) > maxBlock {
		return nil, errLayout
	}
	le.PutUint64(b[16:], uint64(len(b)))
	le.PutUint16(b[24:], uint16(count))
	return b, nil
}

// This is called only on the staging file. Move the packet area in bounded
// chunks so the audio is not kept in memory even for long ASF recordings.
func resizeASF(ctx context.Context, f *os.File, from, end, delta int64) error {
	if delta == 0 {
		return nil
	}
	buf := bufPool.Get().(*[]byte)
	defer bufPool.Put(buf)
	for left := end - from; left > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(left, int64(len(*buf)))
		pos := end - left
		if delta > 0 {
			pos = from + left - n
		}
		part := (*buf)[:n]
		if _, err := f.ReadAt(part, pos); err != nil {
			return err
		}
		if _, err := f.WriteAt(part, pos+delta); err != nil {
			return err
		}
		left -= n
	}
	return f.Truncate(end + delta)
}
func writeASFAux(ctx context.Context, path string, changes Tags) error {
	f, e := os.OpenFile(path, os.O_RDWR, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	l, e := asfHeader(f)
	if e != nil {
		return e
	}
	end, e := f.Seek(0, io.SeekEnd)
	if e != nil {
		return e
	}
	if l.properties == 0 || end < int64(len(l.header)) {
		return errLayout
	}
	tables := []*asfTable{l.primary, l.secondary}
	if len(changes) > 0 && (l.primary == nil || l.secondary == nil) {
		return errLayout
	}
	if len(changes) == 0 {
		_, e = f.WriteAt(le.AppendUint64(nil, uint64(end)), int64(l.properties+40))
		return e
	}
	slices.SortFunc(tables, func(a, b *asfTable) int { return a.start - b.start })
	var payloads [][]byte
	diff := 0
	for _, t := range tables {
		b, err := t.render(changes)
		if err != nil {
			return err
		}
		growth := len(b) - (t.end - t.start)
		diff += growth
		if t.library {
			h := l.header[l.extension:]
			le.PutUint64(h[16:], uint64(int(le.Uint64(h[16:]))+growth))
			le.PutUint32(h[42:], uint32(int(le.Uint32(h[42:]))+growth))
		}
		payloads = append(payloads, b)
	}
	if len(l.header)+diff > maxBlock {
		return errLayout
	}
	le.PutUint64(l.header[16:], uint64(len(l.header)+diff))
	le.PutUint64(l.header[l.properties+40:], uint64(end+int64(diff)))
	b := make([]byte, 0, len(l.header)+diff)
	pos := 0
	for i, t := range tables {
		b = append(b, l.header[pos:t.start]...)
		b = append(b, payloads[i]...)
		pos = t.end
	}
	b = append(b, l.header[pos:]...)
	if e = resizeASF(ctx, f, int64(len(l.header)), end, int64(diff)); e != nil {
		return e
	}
	_, e = f.WriteAt(b, 0)
	return e
}
