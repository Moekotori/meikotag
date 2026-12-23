package media

// ExtraPCM reports candidates. OpenPCM confirms the codec variant from
// the same open handle used for seeking and playback.
func ExtraPCM(format string) bool {
	switch format {
	case "VOC", "IFF", "8SVX", "16SV", "OMA", "OMG", "AA3", "MSF", "RSD", "AST", "FSB", "BWAV":
		return true
	}
	return false
}

func (d *PCMDecoder) extraLayout(r *Record) error {
	b, e := readAt(d.f, 0, min(r.Size, 8192))
	if e != nil {
		return e
	}
	d.order, d.codec = le, 1
	if r.Format == "VOC" {
		return inspectVOC(d.f, r, b, d)
	}
	reader := extraFormats[r.Format]
	if reader == nil {
		return errPCM
	}
	if e = reader(d.f, r, b); e != nil {
		return e
	}
	switch r.Format {
	case "OMA", "OMG", "AA3":
		if r.Codec != "PCM" {
			return errPCM
		}
		start := int64(96)
		if string(b[:3]) != "EA3" {
			start += 10 + syncSize(b[6:])
			if b[3] == 4 && b[5]&16 != 0 {
				start += 10
			}
		}
		d.order = be
		d.add(start, r.Size-start)
	case "MSF":
		mode := be.Uint32(b[4:])
		if mode > 1 {
			return errPCM
		}
		if mode == 0 {
			d.order = be
		}
		n := int64(be.Uint32(b[12:]))
		if n == 0xffffffff {
			n = r.Size - 64
		}
		r.Bits = 16
		d.add(64, n)
	case "RSD":
		switch string(b[4:8]) {
		case "PCM ":
		case "PCMB":
			d.order = be
		default:
			return errPCM
		}
		start := int64(0x800)
		switch b[3] {
		case '2', '3':
			start = int64(le.Uint32(b[24:]))
		case '4':
			if len(b) > 131 && string(b[128:132]) != "----" {
				start = 128
			}
		default:
			return errPCM
		}
		if start < 28 || start >= r.Size {
			return errPCM
		}
		r.Bits = 16
		d.add(start, r.Size-start)
	case "AST":
		if r.Codec != "PCM planar" || be.Uint16(b[10:]) != 16 {
			return errPCM
		}
		d.order = be
		left := int64(be.Uint32(b[20:])) * 2
		for at := int64(64); at < r.Size; {
			if len(d.spans) >= 65536 || left <= 0 {
				return errPCM
			}
			h, e := headerAt(d.f, b, at, 32)
			if e != nil || string(h[:4]) != "BLCK" {
				return errPCM
			}
			plane := int64(be.Uint32(h[4:]))
			if plane <= 0 || plane%2 != 0 || plane*int64(r.Channels) > r.Size-at-32 {
				return errPCM
			}
			d.add(at+32, min(left, plane)*int64(r.Channels))
			d.spans[len(d.spans)-1].plane = plane
			left -= min(left, plane)
			at += 32 + plane*int64(r.Channels)
		}
		if left != 0 {
			return errPCM
		}
	case "8SVX", "16SV", "IFF":
		if r.Codec != "IFF PCM" {
			return errPCM
		}
		d.order, d.signed8 = be, true
		for at := int64(12); at < r.Size; {
			h, e := headerAt(d.f, b, at, 8)
			if e != nil {
				return e
			}
			n := int64(be.Uint32(h[4:]))
			if string(h[:4]) == "BODY" {
				d.add(at+8, n)
				d.spans[0].plane = n / int64(r.Channels)
				return nil
			}
			at += 8 + n + (n & 1)
		}
		return errPCM
	case "FSB":
		return d.fsbPCM(r, b)
	case "BWAV":
		return d.bwavPCM(r, b)
	default:
		return errPCM
	}
	return nil
}

func (d *PCMDecoder) fsbPCM(r *Record, b []byte) error {
	if r.Codec != "FSB5" || r.Tags.First("TRACKTOTAL") != "1" || r.Channels < 1 {
		return errPCM
	}
	base := 64 - int64(le.Uint32(b[4:]))*4
	if base+8 > int64(len(b)) {
		return errPCM
	}
	mode := le.Uint64(b[base:])
	start := base + int64(le.Uint32(b[12:])) + int64(le.Uint32(b[16:])) + int64(mode>>7&0x7ffffff)*32
	switch le.Uint32(b[24:]) {
	case 1:
		r.Bits = 8
	case 2:
		r.Bits = 16
	case 5:
		r.Bits, d.codec = 32, 3
	default:
		return errPCM
	}
	if le.Uint32(b[4:]) == 1 && le.Uint32(b[32:])&1 != 0 {
		d.order = be
	}
	n := int64(mode>>34) * int64(r.Channels*r.Bits/8)
	if n <= 0 || n > r.Size-start {
		return errPCM
	}
	d.add(start, n)
	return nil
}

func (d *PCMDecoder) bwavPCM(r *Record, b []byte) error {
	if r.Channels < 1 || r.Channels > 32 || len(b) < 16+76*r.Channels {
		return errPCM
	}
	start := int64(le.Uint32(b[68:]))
	count := int64(le.Uint32(b[28:]))
	stride := count * 2
	if r.Channels > 1 {
		stride = int64(le.Uint32(b[144:])) - start
	}
	if stride < count*2 {
		return errPCM
	}
	for c := range r.Channels {
		h := b[16+c*76:]
		at := int64(le.Uint32(h[52:]))
		if le.Uint16(h) != 0 || int(le.Uint32(h[4:])) != r.Rate || int64(le.Uint32(h[12:])) != count || at != start+int64(c)*stride || count*2 > r.Size-at {
			return errPCM
		}
	}
	r.Bits = 16
	d.add(start, count*2*int64(r.Channels))
	d.spans[0].plane = stride
	return nil
}
