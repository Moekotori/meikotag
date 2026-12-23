package media

import "os"

// Both formats use big-endian tag lengths. IFF pads chunks to a word,
// while TwinVQ puts a four-byte DATA marker after the unpadded header.
func audioChunks(f *os.File, b []byte, pos, end int64, padded bool, visit func(string, []byte, int64) error) error {
	for count := 0; pos < end; count++ {
		if count >= 256 || end-pos < 8 {
			return errLayout
		}
		h, e := headerAt(f, b, pos, 8)
		if e != nil {
			return e
		}
		n := int64(be.Uint32(h[4:]))
		pos += 8
		if n > end-pos {
			return errLayout
		}
		id := string(h[:4])
		var p []byte
		switch id {
		case "COMM", "CHAN", "VHDR", "NAME", "AUTH", "ALBM", "COMT", "ANNO", "(c) ":
			p, e = headerAt(f, b, pos, min(4096, n))
			if e != nil {
				return e
			}
		}
		if e := visit(id, p, n); e != nil {
			return e
		}
		pos += n
		if padded && pos < end {
			pos += n & 1
		}
	}
	return nil
}

func chunkText(r *Record, id string, p []byte, n int64) {
	if int64(len(p)) != n || n == 0 {
		return
	}
	switch id {
	case "NAME":
		r.setDiscTag("TITLE", fixedField(p))
	case "AUTH":
		r.setDiscTag("ARTIST", fixedField(p))
	case "ALBM":
		r.setDiscTag("ALBUM", fixedField(p))
	case "COMT", "ANNO":
		r.setDiscTag("COMMENT", fixedField(p))
	case "(c) ":
		r.setDiscTag("COPYRIGHT", fixedField(p))
	}
}

func readVoiceIFF(f *os.File, r *Record, b []byte) error {
	if len(b) < 40 || string(b[:4]) != "FORM" || int64(be.Uint32(b[4:]))+8 != r.Size {
		return errLayout
	}
	switch string(b[8:12]) {
	case "8SVX":
		r.Bits = 8
	case "16SV":
		r.Bits = 16
	default:
		return errLayout
	}
	var size int64
	rate, ch, mode := 0, 1, -1
	e := audioChunks(f, b, 12, r.Size, true, func(id string, p []byte, n int64) error {
		switch id {
		case "VHDR":
			if n < 20 || mode >= 0 || p[15] > 2 || r.Bits == 16 && p[15] != 0 {
				return errLayout
			}
			rate, mode = int(be.Uint16(p[12:])), int(p[15])
		case "CHAN":
			if n < 4 {
				return errLayout
			}
			if be.Uint32(p) == 6 {
				ch = 2
			}
		case "BODY":
			if size > 0 || n == 0 {
				return errLayout
			}
			size = n
		default:
			chunkText(r, id, p, n)
		}
		return nil
	})
	if e != nil || mode < 0 || size < int64(ch) || size%int64(ch*r.Bits/8) != 0 {
		return errLayout
	}
	samples := size * 8 / int64(ch*r.Bits)
	if mode > 0 {
		samples = (samples - 2) * 2
	}
	if samples <= 0 {
		return errLayout
	}
	return streamInfo(r, [...]string{"IFF PCM", "8SVX Fibonacci", "8SVX Exponential"}[mode], rate, ch, samples)
}

func readTwinVQ(f *os.File, r *Record, b []byte) error {
	if len(b) < 40 || string(b[:12]) != "TWIN97012000" && string(b[:12]) != "TWIN00052200" {
		return errLayout
	}
	end := int64(be.Uint32(b[12:])) + 16
	if end+4 >= r.Size {
		return errLayout
	}
	marker, e := headerAt(f, b, end, 4)
	if e != nil || string(marker) != "DATA" {
		return errLayout
	}
	var ch, rate int
	e = audioChunks(f, b, 16, end, false, func(id string, p []byte, n int64) error {
		if id != "COMM" {
			chunkText(r, id, p, n)
			return nil
		}
		if ch != 0 || n < 12 || be.Uint32(p) > 1 {
			return errLayout
		}
		ch, r.Kbps = int(be.Uint32(p))+1, int(be.Uint32(p[4:]))
		flag := int(be.Uint32(p[8:]))
		if r.Kbps < 1 || r.Kbps > 1000 || flag < 8 || flag > 44 {
			return errLayout
		}
		rate = flag * 1000
		if flag%11 == 0 && flag != 33 {
			rate = flag * 11025 / 11
		}
		return nil
	})
	if e != nil || ch == 0 {
		return errLayout
	}
	r.Rate, r.Channels, r.Codec = rate, ch, "TwinVQ"
	r.Millis = (r.Size - end - 4) * 8 / int64(r.Kbps)
	return nil
}
