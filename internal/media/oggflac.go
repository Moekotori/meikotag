package media

import (
	"bytes"
	"context"
	"io"
	"os"
)

const maxPage = 27 + 255 + 255*255

func detectOggFLAC(path string) bool {
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	var h [40]byte
	_, e = io.ReadFull(f, h[:])
	return e == nil && string(h[:4]) == "OggS" && h[26] == 1 && string(h[28:33]) == "\x7fFLAC"
}

// Ogg uses a non-reflected CRC. Only page headers and the stream header
// packets are rebuilt; audio packets keep their original segmentation.
var oggTable = func() (table [256]uint32) {
	for i := range table {
		x := uint32(i) << 24
		for range 8 {
			if x>>31 != 0 {
				x = x<<1 ^ 0x04c11db7
			} else {
				x <<= 1
			}
		}
		table[i] = x
	}
	return
}()

func oggCRC(b []byte) uint32 {
	var x uint32
	for _, v := range b {
		x = x<<8 ^ oggTable[byte(x>>24)^v]
	}
	return x
}
func getPage(f io.Reader, buf []byte) ([]byte, error) {
	if _, e := io.ReadFull(f, buf[:27]); e != nil {
		return nil, e
	}
	if string(buf[:4]) != "OggS" || buf[4] != 0 {
		return nil, errLayout
	}
	head := 27 + int(buf[26])
	if _, e := io.ReadFull(f, buf[27:head]); e != nil {
		return nil, e
	}
	end := head
	for _, l := range buf[27:head] {
		end += int(l)
	}
	_, e := io.ReadFull(f, buf[head:end])
	if e != nil {
		return nil, e
	}
	return buf[:end], nil
}

type oggHeaders struct {
	packets     [][]byte
	serial, seq uint32
}

func readHeaders(src *os.File) (oggHeaders, error) {
	var h oggHeaders
	var packet []byte
	total := 0
	buf := make([]byte, maxPage)
	for h.seq < 4096 {
		page, e := getPage(src, buf)
		if e != nil {
			return h, e
		}
		total += len(page)
		if total > maxBlock {
			return h, errLayout
		}
		if h.seq == 0 {
			h.serial = le.Uint32(page[14:])
		}
		if le.Uint32(page[14:]) != h.serial || le.Uint32(page[18:]) != h.seq || (len(packet) != 0) != (page[5]&1 != 0) {
			return h, errLayout
		}
		crc := le.Uint32(page[22:])
		clear(page[22:26])
		if oggCRC(page) != crc {
			return h, errLayout
		}
		h.seq++
		head := 27 + int(page[26])
		pos := head
		for i, l := range page[27:head] {
			packet = append(packet, page[pos:pos+int(l)]...)
			pos += int(l)
			if l == 255 {
				continue
			}
			if len(h.packets) == 0 {
				if len(packet) != 51 || string(packet[:7]) != "\x7fFLAC\x01\x00" || string(packet[9:13]) != "fLaC" || be.Uint32(packet[13:]) != 34 {
					return h, errLayout
				}
			} else if len(packet) < 4 || len(packet) != 4+int(be.Uint32(packet)&0xffffff) {
				return h, errLayout
			}
			h.packets = append(h.packets, packet)
			if len(h.packets) > 65535 {
				return h, errLayout
			}
			if len(h.packets) > 1 && packet[0]&128 != 0 {
				if i != int(page[26])-1 || h.packets[1][0]&127 != 4 {
					return h, errLayout
				}
				return h, nil
			}
			packet = nil
		}
	}
	return h, errLayout
}
func readOggFLAC(r *Record, full bool) error {
	src, e := os.Open(r.Path)
	if e != nil {
		return e
	}
	defer src.Close()
	r.FileKey = fileKey(src)
	h, e := readHeaders(src)
	if e != nil {
		return e
	}
	r.oggFLAC = true
	r.Codec = "FLAC"
	x := be.Uint64(h.packets[0][27:])
	r.Rate = int(x >> 44)
	r.Channels = int(x>>41)&7 + 1
	r.Bits = int(x>>36)&31 + 1
	if r.Rate == 0 {
		return errLayout
	}
	samples := int64(x & 0xfffffffff)
	if samples == 0 {
		b, e := readAt(src, max(0, r.Size-maxPage), min(r.Size, maxPage))
		if e == nil {
			for len(b) >= 27 {
				k := bytes.LastIndex(b, []byte("OggS\x00"))
				if k < 0 {
					break
				}
				if k+27 <= len(b) && b[k+5]&4 != 0 && le.Uint32(b[k+14:]) == h.serial {
					n := int64(le.Uint64(b[k+6:]))
					if n > 0 && n < 1<<48 {
						samples = n
					}
					break
				}
				b = b[:k]
			}
		}
	}
	r.Millis = samples * 1000 / int64(r.Rate)
	idx := 0
	front := false
	for _, pkt := range h.packets[1:] {
		switch pkt[0] & 127 {
		case 4:
			if e = comments(pkt[4:], r, full); e != nil {
				return e
			}
		case 6:
			if len(pkt) < 8 {
				return errLayout
			}
			if full && !front && (!r.HasCover || be.Uint32(pkt[4:]) == 3) {
				r.Cover = flacArt(pkt[4:])
				r.CoverIndex = idx
				front = be.Uint32(pkt[4:]) == 3
			}
			idx++
			r.HasCover = true
		}
	}
	return nil
}
func writePacket(dst io.Writer, b []byte, seq *uint32, serial uint32, buf []byte) error {
	flags := byte(0)
	if *seq == 0 {
		flags = 2
	}
	for {
		segments := min(255, len(b)/255+1)
		head := 27 + segments
		clear(buf[:head])
		copy(buf, "OggS")
		buf[5] = flags
		le.PutUint32(buf[14:], serial)
		le.PutUint32(buf[18:], *seq)
		(*seq)++
		buf[26] = byte(segments)
		last := len(b) < 65025
		if !last {
			le.PutUint64(buf[6:], ^uint64(0))
		}
		for i := range segments {
			buf[27+i] = byte(min(255, len(b)-i*255))
		}
		n := min(len(b), 65025)
		copy(buf[head:], b[:n])
		b = b[n:]
		page := buf[:head+n]
		le.PutUint32(page[22:], oggCRC(page))
		if _, err := dst.Write(page); err != nil {
			return err
		}
		if last {
			return nil
		}
		flags = 1
	}
}
func writeOggFLAC(ctx context.Context, dst, src *os.File, old Record, p Patch) error {
	h, e := readHeaders(src)
	if e != nil {
		return e
	}
	list := [][]byte{h.packets[0]}
	idx := 0
	changed := false
	for _, pkt := range h.packets[1:] {
		pkt[0] &= 127
		switch pkt[0] {
		case 4:
			payload, err := editComment(pkt[4:], p)
			if err != nil {
				return err
			}
			pkt, e = flacBlock(4, payload)
			if e != nil {
				return e
			}
		case 6:
			idx++
			if p.ChangeCover && idx-1 == old.CoverIndex {
				changed = true
				if len(p.Cover) == 0 {
					continue
				}
				pic, err := newPicture(p.Cover)
				if err != nil {
					return err
				}
				pkt, e = flacBlock(6, pic)
				if e != nil {
					return e
				}
			}
		}
		list = append(list, pkt)
	}
	if p.ChangeCover && len(p.Cover) != 0 && !changed {
		pic, err := newPicture(p.Cover)
		if err != nil {
			return err
		}
		pkt, e := flacBlock(6, pic)
		if e != nil {
			return e
		}
		list = append(list, pkt)
	}
	be.PutUint16(list[0][7:], uint16(len(list)-1))
	list[len(list)-1][0] |= 128
	var seq uint32
	buf := make([]byte, maxPage)
	for _, b := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := writePacket(dst, b, &seq, h.serial, buf); err != nil {
			return err
		}
	}
	if seq == h.seq {
		_, e = io.CopyBuffer(struct{ io.Writer }{dst}, cancellable{ctx, src}, buf)
		return e
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, err := getPage(src, buf)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if le.Uint32(page[14:]) != h.serial || le.Uint32(page[18:]) != h.seq {
			return errLayout
		}
		prev := le.Uint32(page[22:])
		clear(page[22:26])
		if oggCRC(page) != prev {
			return errLayout
		}
		le.PutUint32(page[18:], seq)
		seq++
		h.seq++
		le.PutUint32(page[22:], oggCRC(page))
		if _, err = dst.Write(page); err != nil {
			return err
		}
		if page[5]&4 != 0 {
			_, err = io.CopyBuffer(struct{ io.Writer }{dst}, cancellable{ctx, src}, buf)
			return err
		}
	}
}
