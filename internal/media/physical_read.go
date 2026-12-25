package media

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
)

func (p *physicalTable) readPhysical(ctx context.Context, f *os.File) error {
	r := p.record
	switch {
	case r.nativeMP3 || isChunked(r.Format):
		scratch := Record{Summary: r.Summary, Tags: Tags{}}
		l := layout{src: f, r: &scratch, full: true, preparing: true}
		var err error
		if r.nativeMP3 {
			err = l.mp3()
		} else {
			err = l.inspect()
		}
		if err != nil {
			return err
		}
		version := fmt.Sprintf("ID3v2.%d · ", l.tag.version)
		for _, fr := range l.tag.frames {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := string(fr.raw[:4])
			body := fr.raw[10:]
			if name == "APIC" {
				continue
			}
			if name == "POPM" {
				p.add("RATING", version+name, popmDescription(body))
				continue
			}
			if name == "TXXX" && len(body) > 0 {
				desc, _ := splitText(body[0], body[1:])
				name += " · " + desc
			}
			sub := Record{Tags: Tags{}}
			t := idTag{version: l.tag.version}
			t.decodeFrame(string(fr.raw[:4]), body, &sub, true)
			if t.year != "" {
				p.add("DATE", version+name, t.year)
				continue
			}
			if t.clock != "" || t.dayMonth != "" {
				p.add("DATE", version+name, t.clock+t.dayMonth)
				continue
			}
			if len(sub.Tags) == 0 {
				p.add(name, version+name, fmt.Sprintf("二进制 · %d 字节", len(body)))
				continue
			}
			for k, values := range sub.Tags {
				p.add(k, version+name, previewValues(values))
			}
		}
		if l.v1 != nil {
			legacy := Record{Tags: Tags{}}
			readV1(l.v1, &legacy, true)
			for _, key := range []string{"TITLE", "ARTIST", "ALBUM", "DATE", "COMMENT", "TRACKNUMBER", "GENRE"} {
				if v := legacy.Tags.First(key); v != "" {
					p.add(key, "ID3v1 · "+key, v)
				}
			}
		}
	case r.flac:
		for at, n := int64(4), 0; n < 10000; n++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			h, err := readAt(f, at, 4)
			if err != nil {
				return err
			}
			size := int64(be.Uint32(h) & 0xffffff)
			if h[0]&127 == 4 {
				raw, e := readAt(f, at+4, size)
				if e != nil {
					return e
				}
				if e = p.addComments(raw); e != nil {
					return e
				}
			}
			if h[0]&128 != 0 {
				return nil
			}
			at += 4 + size
		}
		return errLayout
	case r.oggFLAC:
		h, e := readHeaders(f)
		if e != nil {
			return e
		}
		return p.addComments(h.packets[1][4:])
	case vorbisComments(r.Format):
		b, e := oggCommentPacket(ctx, f)
		if e != nil {
			return e
		}
		return p.addComments(b)
	case isMP4(r.Format):
		m, e := inspectMP4(f)
		if e != nil {
			return e
		}
		for _, v := range m.custom {
			key := v.key()
			if key == "" {
				key = v.owner + ":" + v.name
			}
			desc := previewValues(v.values)
			if v.opaque {
				desc = fmt.Sprintf("非文本 · %d 字节", len(v.raw))
			}
			header := "----:" + v.owner + ":" + v.name
			if key == "PERFORMER" && !v.opaque {
				for _, value := range v.values {
					k, _ := contributor(value)
					p.add(k, header, value)
				}
			} else {
				p.add(key, header, desc)
			}
		}
	}
	return nil
}

func (p *physicalTable) addComments(raw []byte) error {
	if len(raw) < 8 {
		return errLayout
	}
	pos := 4 + int(le.Uint32(raw))
	if pos+4 > len(raw) {
		return errLayout
	}
	n := le.Uint32(raw[pos:])
	pos += 4
	for range n {
		if pos+4 > len(raw) {
			return errLayout
		}
		size := int(le.Uint32(raw[pos:]))
		pos += 4
		if pos+size > len(raw) {
			return errLayout
		}
		k, v, ok := bytes.Cut(raw[pos:pos+size], []byte{'='})
		pos += size
		if !ok || len(k) > 256 {
			continue
		}
		key := commentName(strings.ToUpper(string(k)))
		if key == "METADATA_BLOCK_PICTURE" || key == "COVERART" {
			continue
		}
		s, e := commentText(v)
		if e != nil {
			return e
		}
		if key == "PERFORMER" {
			key, _ = contributor(s)
		}
		p.add(key, "Vorbis · "+string(k), s)
		if p.limit <= 0 || len(p.Fields) >= 8192 {
			p.Warning = "项目过多，仅显示前一部分"
			break
		}
	}
	return nil
}

func oggCommentPacket(ctx context.Context, f *os.File) ([]byte, error) {
	buf := make([]byte, maxPage)
	var packet []byte
	var serial uint32
	first := true
	for i := 0; i < 4096; i++ {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		page, e := getPage(f, buf)
		if e != nil {
			return nil, e
		}
		if i == 0 {
			serial = le.Uint32(page[14:])
		}
		if le.Uint32(page[14:]) != serial {
			continue
		}
		crc := le.Uint32(page[22:])
		clear(page[22:26])
		if crc != oggCRC(page) {
			return nil, errLayout
		}
		pos := 27 + int(page[26])
		for _, size := range page[27:pos] {
			if len(packet)+int(size) > maxBlock {
				return nil, errLayout
			}
			packet = append(packet, page[pos:pos+int(size)]...)
			pos += int(size)
			if size == 255 {
				continue
			}
			if first {
				first = false
				packet = nil
				continue
			}
			packet = bytes.TrimPrefix(packet, []byte("OpusTags"))
			packet = bytes.TrimPrefix(packet, []byte("\x03vorbis"))
			return packet, nil
		}
	}
	return nil, errLayout
}
