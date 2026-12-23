package media

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// CAF has big-endian chunk lengths and no alignment bytes. Keep the original
// spelling and order of information entries that the user didn't change.
type cafInfo struct {
	start, end                       int64
	audioStart, audioBytes           int64
	flags, packetBytes, packetFrames uint32
	validFrames                      int64
	priming                          uint32
	keys                             []string
	names                            map[string]string
	values                           Tags
}

var cafNames = map[string]string{
	"TITLE": "title", "ARTIST": "artist", "ALBUM": "album", "GENRE": "genre",
	"COMPOSER": "composer", "LYRICIST": "lyricist", "COPYRIGHT": "copyright",
	"TRACKNUMBER": "track number", "DATE": "year", "BPM": "tempo",
}

func readCAF(f *os.File, r *Record, full bool) error {
	info, err := inspectCAF(f, r)
	if err != nil {
		return err
	}
	for k, v := range info.values {
		if IsLyrics(k) && v[0] != "" {
			r.HasLyrics = true
		}
		if full || k == "TITLE" || k == "ARTIST" || k == "ALBUM" {
			r.Tags[k] = v
		}
	}
	return nil
}

func inspectCAF(f *os.File, r *Record) (cafInfo, error) {
	var info cafInfo
	w := borrowWindow(f)
	defer w.release()
	h, err := readAt(w, 0, 52)
	if err != nil || string(h[:12]) != "caff\x00\x01\x00\x00desc" || be.Uint64(h[12:]) != 32 {
		return info, errLayout
	}
	rate := math.Float64frombits(be.Uint64(h[20:]))
	r.Codec = strings.ToUpper(strings.TrimSpace(string(h[28:32])))
	packetBytes, packetFrames := int64(be.Uint32(h[36:])), int64(be.Uint32(h[40:]))
	info.flags, info.packetBytes, info.packetFrames = be.Uint32(h[32:]), uint32(packetBytes), uint32(packetFrames)
	r.Channels = int(be.Uint32(h[44:]))
	r.Bits = int(be.Uint32(h[48:]))
	if !(rate >= 1 && rate <= 10_000_000) || r.Channels < 1 || r.Channels > 65535 || r.Codec == "" {
		return info, errLayout
	}
	r.Rate = int(math.Round(rate))
	data, frames := int64(-1), int64(-1)
	info.start, info.end = 52, 52
	for off, steps := int64(52), 0; off < r.Size; steps++ {
		h, err := readAt(w, off, 12)
		if err != nil || steps >= 10000 {
			return info, errLayout
		}
		kind, n := string(h[:4]), int64(be.Uint64(h[4:]))
		pos := off + 12
		if kind == "data" && n == -1 {
			n = r.Size - pos
		}
		if n < 0 || n > r.Size-pos {
			return info, errLayout
		}
		switch kind {
		case "desc":
			return info, errLayout
		case "data":
			if n <= 4 || data >= 0 {
				return info, errLayout
			}
			data = n - 4 // edit count precedes the audio
			info.audioStart, info.audioBytes = pos+4, data
		case "pakt":
			if n < 24 || frames >= 0 {
				return info, errLayout
			}
			p, e := readAt(w, pos, 24)
			if e != nil {
				return info, e
			}
			frames = int64(be.Uint64(p[8:]))
			info.priming = be.Uint32(p[16:])
			if frames < 0 {
				return info, errLayout
			}
		case "info":
			if info.names != nil || n < 4 || n > MaxText {
				return info, errLayout
			}
			b, e := readAt(w, pos, n)
			if e != nil {
				return info, e
			}
			info.start, info.end = off, pos+n
			if e = info.parse(b); e != nil {
				return info, e
			}
		}
		off = pos + n
	}
	if data < 1 {
		return info, errLayout
	}
	if frames < 0 {
		if packetBytes == 0 || packetFrames == 0 || data%packetBytes != 0 || data/packetBytes > math.MaxInt64/packetFrames {
			return info, errLayout
		}
		frames = data / packetBytes * packetFrames
	}
	info.validFrames = frames
	ms := float64(frames) * 1000 / rate
	if ms >= math.MaxInt64 {
		return info, errLayout
	}
	r.Millis = int64(math.Round(ms))
	return info, nil
}

func (info *cafInfo) parse(b []byte) error {
	info.names = map[string]string{}
	info.values = Tags{}
	count := be.Uint32(b)
	if count > 65536 {
		return errLayout
	}
	b = b[4:]
	for range count {
		name, rest, ok := bytes.Cut(b, []byte{0})
		if !ok || len(name) == 0 || !utf8.Valid(name) {
			return errLayout
		}
		v, tail, ok := bytes.Cut(rest, []byte{0})
		if !ok || !utf8.Valid(v) {
			return errLayout
		}
		b = tail
		k := strings.ToUpper(string(name))
		switch k {
		case "TRACK NUMBER":
			k = "TRACKNUMBER"
		case "YEAR":
			k = "DATE"
		case "TEMPO":
			k = "BPM"
		}
		if _, dup := info.names[k]; dup {
			return errLayout
		}
		info.keys = append(info.keys, k)
		info.names[k] = string(name)
		info.values[k] = []string{string(v)}
	}
	return nil
}

func cafChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	if p.ChangeCover {
		return nil, errors.New("CAF 暂仅支持文本标签和歌词，请取消封面改动")
	}
	info, err := inspectCAF(f, &old)
	if err != nil {
		return nil, err
	}
	if info.names == nil {
		info.names = map[string]string{}
		info.values = Tags{}
	}
	for _, k := range slices.Sorted(maps.Keys(p.Tags)) {
		v := p.Tags[k]
		if len(v) > 1 {
			return nil, fmt.Errorf("CAF 的 %s 请用逗号分隔并保存为单个值", k)
		}
		if _, ok := info.names[k]; !ok {
			name := cafNames[k]
			if name == "" {
				name = k
			}
			info.keys = append(info.keys, k)
			info.names[k] = name
		}
		info.values[k] = v
	}
	b := make([]byte, 16)
	count := uint32(0)
	for _, k := range info.keys {
		if v := info.values[k]; len(v) > 0 {
			b = append(b, info.names[k]...)
			b = append(b, 0)
			b = append(b, v[0]...)
			b = append(b, 0)
			count++
		}
	}
	if len(b)-12 > MaxText {
		return nil, errors.New("CAF 文本标签总大小超过 4 MiB")
	}
	copy(b, "info")
	be.PutUint64(b[4:], uint64(len(b)-12))
	be.PutUint32(b[12:], count)
	if count == 0 {
		b = nil
	}
	return []splice{{info.start, info.end, b}}, nil
}
