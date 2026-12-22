package media

import (
	"errors"
	"io"
	"math"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	mkSegment = 0x18538067
	mkInfo    = 0x1549a966
	mkTracks  = 0x1654ae6b
	mkTags    = 0x1254c367
	mkFiles   = 0x1941a469
	mkSeek    = 0x114d9b74
	mkCluster = 0x1f43b675
	mkTitle   = 0x7ba9
)

type mkIndex struct {
	segment        ebRange
	slots          map[uint32]ebRange
	trailing       []ebRange
	info, tags     []ebItem
	web, protected bool
	track, uid     uint64
	private        []byte
	scale          uint64
	cover          int
}

func matroska(format string) bool { return format == "MKA" || format == "WEBM" || format == "WEBA" }

func readMatroska(r *Record, full bool) error {
	f, err := os.Open(r.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = inspectMK(f, r, full)
	return err
}

// Reject video, ambiguous targets, protected content and unknown cluster
// boundaries. Skipping over Clusters avoids searching inside encoded audio.
func inspectMK(f *os.File, r *Record, full bool) (*mkIndex, error) {
	w := &window{f: f}
	header, err := ebAt(w, 0, r.Size)
	if err != nil || header.id != 0x1a45dfa3 || header.unknown {
		return nil, errLayout
	}
	attrs, err := ebReadItems(w, header, 65536)
	if err != nil {
		return nil, err
	}
	doc := ebText(ebValue(attrs, 0x4282))
	if doc != "matroska" && doc != "webm" {
		return nil, errLayout
	}
	seg, err := ebAt(w, header.end, r.Size)
	if err != nil || seg.id != mkSegment || seg.end != r.Size {
		return nil, errLayout
	}
	m := &mkIndex{web: doc == "webm", segment: seg, slots: map[uint32]ebRange{}, cover: -1}
	clusters := 0
	err = ebWalk(w, seg, func(e ebRange) error {
		switch e.id {
		case mkTags, mkFiles:
			m.trailing = append(m.trailing, e)
		case 0xec:
		default:
			m.trailing = nil
		}
		switch e.id {
		case mkCluster:
			clusters++
		case mkInfo, mkTracks, mkTags, mkFiles, mkSeek:
			if m.slots[e.id].id != 0 {
				return errLayout
			}
			m.slots[e.id] = e
		case 0xbf:
			m.protected = true
		}
		return nil
	})
	if err != nil || clusters == 0 || m.slots[mkInfo].id == 0 || m.slots[mkTracks].id == 0 {
		return nil, errLayout
	}
	m.info, err = ebReadItems(w, m.slots[mkInfo], MaxText)
	if err != nil {
		return nil, err
	}
	m.scale = ebNum(ebValue(m.info, 0x2ad7b1))
	if m.scale == 0 {
		m.scale = 1000000
	}
	duration := ebFloat(ebValue(m.info, 0x4489)) * float64(m.scale) / 1e6
	if !(duration >= 0 && duration < math.MaxInt64) {
		return nil, errLayout
	}
	r.Millis = int64(math.Round(duration))
	if err = m.audioTrack(w, r); err != nil {
		return nil, err
	}
	if slot := m.slots[mkTags]; slot.id != 0 {
		m.tags, err = ebReadItems(w, slot, maxBlock)
		if err != nil {
			return nil, err
		}
		if err = m.readTags(r, full); err != nil {
			return nil, err
		}
	}
	if title := ebText(ebValue(m.info, mkTitle)); title != "" {
		if !utf8.ValidString(title) {
			return nil, errLayout
		}
		r.Tags["TITLE"] = []string{title}
	}
	if slot := m.slots[mkFiles]; slot.id != 0 {
		if err = m.readCover(w, slot, r, full); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *mkIndex) audioTrack(w io.ReaderAt, r *Record) error {
	tracks, err := ebReadItems(w, m.slots[mkTracks], maxBlock)
	if err != nil {
		return err
	}
	for _, track := range tracks {
		if track.id != 0xae {
			continue
		}
		items, err := ebItems(track.data)
		if err != nil {
			return err
		}
		if m.track != 0 || ebNum(ebValue(items, 0x83)) != 2 {
			return errors.New("仅支持不含视频的单音轨 Matroska 或 WebM 文件")
		}
		if ebValue(items, 0x6d80) != nil {
			return errors.New("暂不支持加密或压缩轨道封装")
		}
		m.track = ebNum(ebValue(items, 0xd7))
		m.uid = ebNum(ebValue(items, 0x73c5))
		if m.track == 0 || m.uid == 0 {
			return errLayout
		}
		m.private = ebValue(items, 0x63a2)
		codec := ebText(ebValue(items, 0x86))
		if !strings.HasPrefix(codec, "A_") || !utf8.ValidString(codec) {
			return errLayout
		}
		r.Codec = codec[2:]
		audio, err := ebItems(ebValue(items, 0xe1))
		if err != nil {
			return err
		}
		rate := ebFloat(ebValue(audio, 0xb5))
		if b := ebValue(audio, 0x78b5); b != nil {
			rate = ebFloat(b)
		}
		if !(rate >= 1 && rate <= 10000000) {
			return errLayout
		}
		r.Rate = int(math.Round(rate))
		r.Bits = int(ebNum(ebValue(audio, 0x6264)))
		r.Channels = 1
		if b := ebValue(audio, 0x9f); b != nil {
			r.Channels = int(ebNum(b))
		}
		if r.Channels <= 0 || r.Channels > 65535 || r.Bits < 0 || r.Bits > 65535 {
			return errLayout
		}
	}
	if m.track == 0 {
		return errLayout
	}
	return nil
}

func (m *mkIndex) readCover(w io.ReaderAt, slot ebRange, r *Record, full bool) error {
	best := 0
	var picture ebRange
	i := 0
	err := ebWalk(w, slot, func(e ebRange) error {
		if e.id != 0x61a7 {
			return nil
		}
		defer func() { i++ }()
		var name, mime string
		var data ebRange
		err := ebWalk(w, e, func(field ebRange) error {
			switch field.id {
			case 0x466e, 0x4660:
				if field.end-field.body > 4096 {
					return errLayout
				}
				v, err := readAt(w, field.body, field.end-field.body)
				if err != nil {
					return err
				}
				if field.id == 0x466e {
					name = strings.ToLower(ebText(v))
				} else {
					mime = strings.ToLower(ebText(v))
				}
			case 0x465c:
				data = field
			}
			return nil
		})
		if err != nil {
			return err
		}
		if !strings.HasPrefix(mime, "image/") || data.id == 0 || data.body == data.end {
			return nil
		}
		// A booklet, artist portrait or illustration is not interchangeable
		// with a front cover. Never replace an arbitrary image attachment.
		score := 0
		if dot := strings.LastIndexByte(name, '.'); dot > 0 {
			name = name[:dot]
		}
		switch name {
		case "cover":
			score = 3
		case "front", "folder":
			score = 2
		case "cover_land", "small_cover", "small_cover_land":
			score = 1
		}
		if score > best {
			best, picture, m.cover = score, data, i
		}
		return nil
	})
	if err != nil {
		return err
	}
	if best > 0 {
		r.HasCover = true
		r.CoverIndex = m.cover
		if full && picture.end-picture.body <= MaxCover {
			r.Cover, err = readAt(w, picture.body, picture.end-picture.body)
		}
	}
	return err
}
