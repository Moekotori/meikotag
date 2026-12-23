package media

import (
	"bytes"
	"os"
)

// Legacy portable-player RIFF streams. Keep codec-specific fmt extensions,
// seek tables and packet data untouched. Only the sidecar is editable.
func readPortableRIFF(f *os.File, r *Record, b []byte) error {
	if len(b) < 20 || string(b[:4]) != "RIFF" {
		return errLayout
	}
	end := int64(le.Uint32(b[4:])) + 8
	if end > r.Size || end < 36 {
		return errLayout
	}
	kind := string(b[8:12])
	var rate, ch int
	var codec string
	var samples, size int64
	at := int64(12)
	for i := 0; at < end; i++ {
		if i >= 512 || at+8 > end {
			return errLayout
		}
		h, e := headerAt(f, b, at, 8)
		if e != nil {
			return e
		}
		n := int64(le.Uint32(h[4:]))
		at += 8
		if n > end-at {
			return errLayout
		}
		switch string(h[:4]) {
		case "fmt ":
			if n < 16 || codec != "" {
				return errLayout
			}
			p, e := headerAt(f, b, at, min(160, n))
			if e != nil {
				return e
			}
			if r.Format == "QCP" {
				if kind != "QLCM" || n < 110 || p[0] != 1 {
					return errLayout
				}
				rate, ch, codec = int(le.Uint16(p[106:])), 1, "QCP"
				r.Kbps = int(le.Uint16(p[100:])) / 1000
				r.setDiscTag("ENCODING", fixedField(p[20:100]))
				break
			}
			tag := le.Uint16(p)
			rate, ch = int(le.Uint32(p[4:])), int(le.Uint16(p[2:]))
			r.Kbps = int(le.Uint32(p[8:])) * 8 / 1000
			switch r.Format {
			case "XWMA":
				if kind != "XWMA" || (tag != 0x161 && tag != 0x162) {
					return errLayout
				}
				codec = "xWMA"
			case "XMA", "XMA2":
				if kind != "WAVE" || (tag != 0x166 && tag != 0x165) {
					return errLayout
				}
				if tag == 0x165 {
					if n < 32 {
						return errLayout
					}
					ch, rate = int(p[29]), int(le.Uint32(p[16:]))
					codec = "XMA"
				} else {
					if n < 52 {
						return errLayout
					}
					codec = "XMA2"
					samples = int64(le.Uint32(p[24:]))
				}
			case "AT3", "AT3P", "AT9", "ATRAC", "ATRAC3":
				if kind != "WAVE" {
					return errLayout
				}
				switch {
				case tag == 0x270:
					codec = "ATRAC3"
				case tag == 0xfffe && len(p) >= 40:
					switch string(p[24:40]) {
					case "\xbf\xaa\x23\xe9\x58\xcb\x71\x44\xa1\x19\xff\xfa\x01\xe4\xce\x62":
						codec = "ATRAC3plus"
					case "\x47\xe1\x42\xd2\x36\xba\x8d\x4d\x88\xfc\x61\x65\x4f\x8c\x83\x6c":
						codec = "ATRAC9"
					default:
						return errLayout
					}
				default:
					return errLayout
				}
			default:
				return errLayout
			}
		case "fact":
			if n >= 4 {
				p, e := headerAt(f, b, at, 4)
				if e != nil {
					return e
				}
				samples = int64(le.Uint32(p))
			}
		case "data":
			if size != 0 || n == 0 {
				return errLayout
			}
			size = n
		}
		at += n
		if at < end {
			at += n & 1
		}
	}
	if at != end || size <= 0 || codec == "" {
		return errLayout
	}
	if e := streamInfo(r, codec, rate, ch, samples); e != nil {
		return e
	}
	if samples == 0 && r.Kbps > 0 {
		r.Millis = size * 8 / int64(r.Kbps)
	}
	return nil
}

// Sony OpenMG stores a leading ea3 metadata block followed by a fixed
// EA3 stream header. Only read unprotected streams.
func readOMA(f *os.File, r *Record, b []byte) error {
	var at int64
	if len(b) >= 10 && (string(b[:3]) == "ea3" || string(b[:3]) == "ID3") {
		n := syncSize(b[6:10])
		if n < 0 || n > r.Size-10 {
			return errLayout
		}
		at = 10 + n
		if b[3] == 4 && b[5]&0x10 != 0 {
			at += 10
		}
		if b[5] == 0 && at <= int64(len(b)) && (b[3] == 3 || b[3] == 4) {
			readOMAText(r, b[10:at], b[3])
		}
	}
	if at+96 >= r.Size {
		return errLayout
	}
	p, e := headerAt(f, b, at, 96)
	if e != nil || string(p[:3]) != "EA3" || be.Uint16(p[4:]) != 96 || be.Uint16(p[6:]) != 0xffff && be.Uint16(p[6:]) != 0xff80 {
		return errLayout
	}
	size := r.Size - at - 96
	params := be.Uint32(p[32:]) & 0xffffff
	rate := [...]int{32000, 44100, 48000, 88200, 96000, 0, 0, 0}[params>>13&7]
	ch := 2
	switch p[32] {
	case 0, 1:
		block := int64(params&1023) * 8
		frame, codec := int64(1024), "ATRAC3"
		if p[32] == 1 {
			ch = [...]int{0, 1, 2, 3, 4, 6, 7, 8}[params>>10&7]
			frame, codec = 2048, "ATRAC3plus"
			block += 8
		}
		if block < 16 || size < block {
			return errLayout
		}
		return streamInfo(r, codec, rate, ch, size/block*frame)
	case 4:
		if size < 4 || size%4 != 0 {
			return errLayout
		}
		r.Bits = 16
		return streamInfo(r, "PCM", 44100, 2, size/4)
	case 2, 3, 5, 33, 34:
		if size < 16 {
			return errLayout
		}
		switch p[32] {
		case 2:
			r.Codec = "AAC"
		case 3:
			r.Codec = "MP3"
		case 5:
			r.Codec = "WMA"
		case 33:
			r.Codec = "ATRAC Advanced Lossless +"
		case 34:
			r.Codec = "ATRAC Advanced Lossless"
		}
		return nil
	}
	return errLayout
}

func readOMAText(r *Record, body []byte, version byte) {
	for len(body) >= 10 {
		n := int64(be.Uint32(body[4:]))
		if version == 4 {
			n = syncSize(body[4:8])
		}
		if n <= 0 || n > int64(len(body)-10) {
			return
		}
		name := string(body[:4])
		if key := id3Keys[name]; key != "" && name[0] == 'T' && body[9] == 0 {
			v, _, _ := bytes.Cut([]byte(decodeText(body[10], body[11:10+n])), []byte{0})
			r.setDiscTag(key, string(v))
		}
		body = body[10+n:]
	}
}
