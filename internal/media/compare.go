package media

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
)

// ContentID is evidence about encoded bytes, never about perceptual similarity.
// Unknown layouts still get a whole-file digest. A zero Payload means unavailable.
type ContentID struct{ File, Payload [32]byte }

func CompareContent(ctx context.Context, t Summary, buf []byte) (ContentID, error) {
	var id ContentID
	if len(buf) == 0 {
		return id, io.ErrShortBuffer
	}
	if ctx.Err() != nil {
		return id, ctx.Err()
	}
	f, e := os.Open(t.Path)
	if e != nil {
		return id, e
	}
	defer f.Close()
	stamp, e := regularStamp(f.Stat())
	if e != nil || stamp != t.Stamp {
		return id, ErrChanged
	}
	spans, kind := compareSpans(f, t)
	full, audio := sha256.New(), sha256.New()
	io.WriteString(audio, kind)
	for pos := int64(0); pos < t.Size; {
		if err := ctx.Err(); err != nil {
			return id, err
		}
		b := buf[:min(int64(len(buf)), t.Size-pos)]
		if _, e = f.ReadAt(b, pos); e != nil {
			return id, e
		}
		full.Write(b)
		end := pos + int64(len(b))
		for len(spans) > 0 {
			s := spans[0]
			if s.file >= end {
				break
			}
			stop := s.file + s.end - s.start
			if stop > pos {
				audio.Write(b[max(pos, s.file)-pos : min(stop, end)-pos])
			}
			if stop > end {
				break
			}
			spans = spans[1:]
		}
		pos = end
	}
	if e = sameFile(t.Path, t.Stamp); e != nil {
		return id, e
	}
	copy(id.File[:], full.Sum(nil))
	if kind != "" {
		copy(id.Payload[:], audio.Sum(nil))
	}
	return id, nil
}

func compareSpans(f *os.File, t Summary) ([]pcmSpan, string) {
	var start int64
	if StudioPCM(t.Format) || t.Format == "WAV" || t.Format == "AIFF" || t.Format == "CAF" || t.Format == "AU" || t.Format == "SND" {
		if d, err := OpenPCM(f); err == nil {
			return d.spans, fmt.Sprintf("PCM/%d/%d/%d/%d/%v/%t/", d.rate, d.bits, d.channels, d.codec, d.order, d.signed8)
		}
		return nil, ""
	}
	switch t.Format {
	case "FLAC":
		var h [4]byte
		if _, e := f.ReadAt(h[:], 0); e != nil || string(h[:]) != "fLaC" {
			return nil, ""
		}
		start = 4
		for n := 0; ; n++ {
			if n >= 10000 {
				return nil, ""
			}
			if _, e := f.ReadAt(h[:], start); e != nil {
				return nil, ""
			}
			start += 4 + int64(be.Uint32(h[:])&0xffffff)
			if h[0]&128 != 0 {
				break
			}
		}
	case "MP3":
		var h [10]byte
		if _, e := f.ReadAt(h[:], 0); e != nil {
			return nil, ""
		}
		if string(h[:3]) == "ID3" {
			start = 10 + syncSize(h[6:])
			if start < 10 {
				return nil, ""
			}
		}
		if _, e := f.ReadAt(h[:2], start); e != nil || h[0] != 255 || h[1]&224 != 224 {
			return nil, ""
		}
	default:
		return nil, ""
	}
	if start >= t.Size {
		return nil, ""
	}
	return []pcmSpan{{file: start, end: t.Size - start}}, fmt.Sprintf("%s/%d/%d/", t.Format, t.Rate, t.Bits)
}
