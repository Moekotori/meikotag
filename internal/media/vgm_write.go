package media

import (
	"bufio"
	"compress/gzip"
	"context"
	"io"
	"math"
	"os"
	"unicode/utf16"
)

var gd3Keys = [...]string{"TITLE", "TITLE:ORIGINAL", "ALBUM", "ALBUM:ORIGINAL", "GAME_SYSTEM", "GAME_SYSTEM:ORIGINAL", "ARTIST", "ARTIST:ORIGINAL", "DATE", "ENCODEDBY", "COMMENT"}

// Edit only a terminal GD3 block. Do not move a data stream, loop target
// or extension payload. For a VGZ, all offsets refer to the expanded stream.
func vgmChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	var src io.Reader = io.NewSectionReader(f, 0, old.Size)
	if old.vgz {
		g, e := gzip.NewReader(src)
		if e != nil {
			return nil, e
		}
		g.Multistream(false)
		defer g.Close()
		src = g
	}
	var h [64]byte
	if _, e := io.ReadFull(src, h[:]); e != nil {
		return nil, e
	}
	end := 4 + int64(le.Uint32(h[4:]))
	at := end
	if off := le.Uint32(h[20:]); off != 0 {
		at = 20 + int64(off)
	}
	if at < 65 || at > end {
		return nil, errLayout
	}
	if old.vgz && at > 4<<20 || end-at > 12+(256<<10) {
		return nil, errCompanion
	}
	var raw []byte
	if at != end {
		var e error
		if old.vgz {
			if _, e = io.CopyN(io.Discard, src, at-64); e != nil {
				return nil, e
			}
			raw = make([]byte, end-at)
			_, e = io.ReadFull(src, raw)
		} else {
			raw, e = readAt(f, at, end-at)
		}
		if e != nil {
			return nil, e
		}
		if len(raw) < 12 || string(raw[:4]) != "Gd3 " || le.Uint32(raw[4:]) != 0x100 || int64(le.Uint32(raw[8:])) != end-at-12 {
			return nil, errCompanion
		}
		raw = raw[12:]
	}
	next := []byte("Gd3 \x00\x01\x00\x00\x00\x00\x00\x00")
	for i, key := range gd3Keys {
		var field []byte
		if at != end {
			n := 0
			for n+2 <= len(raw) && le.Uint16(raw[n:]) != 0 {
				n += 2
			}
			if n+2 > len(raw) {
				return nil, errLayout
			}
			field, raw = raw[:n], raw[n+2:]
		}
		if v, ok := changedValue(p, key); ok {
			if len(v) > 256<<10 {
				return nil, errCompanion
			}
			if i < 8 && i%2 == 0 && v == "" && (old.Tags.First(gd3Keys[i+1]) != "" || len(raw) >= 2 && le.Uint16(raw) != 0) {
				if orig, changed := changedValue(p, gd3Keys[i+1]); !changed || orig != "" {
					return nil, errCompanion
				}
			}
			for _, u := range utf16.Encode([]rune(v)) {
				next = le.AppendUint16(next, u)
			}
		} else {
			next = append(next, field...)
		}
		next = append(next, 0, 0)
	}
	if len(raw) > 0 {
		return nil, errCompanion
	}
	if len(next)-12 > 256<<10 || at+int64(len(next))-4 > math.MaxUint32 {
		return nil, errCompanion
	}
	le.PutUint32(next[8:], uint32(len(next)-12))
	return []splice{{4, 8, le.AppendUint32(nil, uint32(at+int64(len(next))-4))}, {20, 24, le.AppendUint32(nil, uint32(at-20))}, {at, end, next}}, nil
}

// Recompress a single gzip member in bounded memory. Read through its CRC
// before accepting the new file, including when the old stream had no GD3.
func writeVGZ(ctx context.Context, dst, src *os.File, parts []splice) error {
	in := bufio.NewReader(src)
	g, e := gzip.NewReader(in)
	if e != nil {
		return e
	}
	defer g.Close()
	g.Multistream(false)
	z, e := gzip.NewWriterLevel(dst, gzip.BestSpeed)
	if e != nil {
		return e
	}
	z.Header = g.Header
	defer z.Close()
	stream := cancellable{ctx, g}
	var pos int64
	for _, p := range parts {
		if p.start < pos || p.end < p.start || p.end > (4<<20)+(256<<10)+12 {
			return errLayout
		}
		if _, e = io.CopyN(z, stream, p.start-pos); e != nil {
			return e
		}
		if _, e = io.CopyN(io.Discard, stream, p.end-p.start); e != nil {
			return e
		}
		if _, e = z.Write(p.data); e != nil {
			return e
		}
		pos = p.end
	}
	var extra [1]byte
	if n, err := stream.Read(extra[:]); n != 0 || err != io.EOF {
		return errLayout
	}
	if _, e = in.ReadByte(); e != io.EOF {
		return errLayout
	}
	return z.Close()
}
