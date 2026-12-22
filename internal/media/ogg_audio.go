package media

import (
	"bytes"
	"errors"
	"io"
	"os"
	"sort"
)

// OggAudio reads a single logical stream. Page offsets rather than decoded
// samples are kept for seeking. Positions include an Opus stream's pre-skip.
type OggAudio struct {
	f                      *os.File
	Header                 []byte
	Total                  int64
	serial, seq            uint32
	points                 []oggPoint
	buf                    []byte
	laces, payload, packet []byte
}

type oggPoint struct {
	frame, offset int64
	seq           uint32
}

func IsPacketOgg(f *os.File) bool {
	var b [36]byte
	_, err := f.ReadAt(b[:], 0)
	return err == nil && string(b[:4]) == "OggS" && b[26] == 1 && (string(b[28:36]) == "OpusHead" || string(b[28:33]) == "\x7fFLAC")
}

func OpenOggAudio(f *os.File) (*OggAudio, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	o := &OggAudio{f: f, buf: make([]byte, maxPage)}
	first, err := getPage(f, o.buf)
	if err != nil || first[5] != 2 || first[26] != 1 || le.Uint32(first[18:]) != 0 || !validOggPage(first) {
		return nil, errLayout
	}
	o.Header = bytes.Clone(first[28:])
	o.serial = le.Uint32(first[14:])
	o.seq = 1
	switch {
	case bytes.HasPrefix(o.Header, []byte("OpusHead")):
		o.packet, err = o.readPacket(maxBlock)
		if err != nil || !bytes.HasPrefix(o.packet, []byte("OpusTags")) || len(o.laces) != 0 {
			return nil, errLayout
		}
		o.packet = nil
	case bytes.HasPrefix(o.Header, []byte("\x7fFLAC")):
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		h, e := readHeaders(f)
		if e != nil {
			return nil, e
		}
		o.seq = h.seq
	default:
		return nil, errLayout
	}
	offset, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	// Only read the lacing tables when building the time index. CRC is
	// checked on each whole page just before its packets are consumed.
	var b [27 + 255]byte
	continued, ended := false, false
	for count := 0; offset < fi.Size(); count++ {
		if count >= 1<<20 || ended {
			return nil, errors.New("暂不支持串联或超长 Ogg 流")
		}
		if n, _ := f.ReadAt(b[:], offset); n < 27 || n < 27+int(b[26]) || string(b[:5]) != "OggS\x00" || le.Uint32(b[14:]) != o.serial || le.Uint32(b[18:]) != o.seq || (b[5]&1 != 0) != continued || b[5]&2 != 0 {
			return nil, errLayout
		}
		if !continued {
			o.points = append(o.points, oggPoint{o.Total, offset, o.seq})
		}
		laces := b[27 : 27+int(b[26])]
		if len(laces) == 0 {
			return nil, errLayout
		}
		offset += 27 + int64(len(laces))
		for _, n := range laces {
			offset += int64(n)
		}
		if offset > fi.Size() {
			return nil, errLayout
		}
		granule := int64(le.Uint64(b[6:]))
		if granule != -1 {
			if granule < o.Total || granule > 1<<48 {
				return nil, errLayout
			}
			o.Total = granule
		}
		continued = laces[len(laces)-1] == 255
		ended = b[5]&4 != 0
		o.seq++
	}
	if len(o.points) == 0 || !ended || continued || o.Total <= 0 {
		return nil, errLayout
	}
	if _, err = o.SeekFrame(0); err != nil {
		return nil, err
	}
	return o, nil
}

func validOggPage(p []byte) bool {
	want := le.Uint32(p[22:])
	clear(p[22:26])
	return oggCRC(p) == want
}

func (o *OggAudio) SeekFrame(frame int64) (int64, error) {
	i := sort.Search(len(o.points), func(i int) bool { return o.points[i].frame > frame }) - 1
	if i < 0 || frame > o.Total {
		return 0, io.EOF
	}
	p := o.points[i]
	if _, err := o.f.Seek(p.offset, io.SeekStart); err != nil {
		return 0, err
	}
	o.seq = p.seq
	o.laces, o.payload = nil, nil
	return p.frame, nil
}

func (o *OggAudio) ReadPacket() ([]byte, error) { return o.readPacket(16 << 20) }
func (o *OggAudio) Close() error                { return o.f.Close() }

func (o *OggAudio) readPacket(limit int) ([]byte, error) {
	o.packet = o.packet[:0]
	for {
		if len(o.laces) == 0 {
			p, err := getPage(o.f, o.buf)
			if err != nil {
				return nil, err
			}
			if !validOggPage(p) || p[26] == 0 || le.Uint32(p[14:]) != o.serial || le.Uint32(p[18:]) != o.seq || (p[5]&1 != 0) != (len(o.packet) > 0) {
				return nil, errLayout
			}
			o.seq++
			head := 27 + int(p[26])
			o.laces, o.payload = p[27:head], p[head:]
		}
		n := int(o.laces[0])
		o.laces = o.laces[1:]
		if len(o.packet)+n > limit {
			return nil, errLayout
		}
		o.packet = append(o.packet, o.payload[:n]...)
		o.payload = o.payload[n:]
		if n < 255 {
			return o.packet, nil
		}
	}
}
