package media

import "os"

// SampleLayout describes independently seekable compressed blocks or
// planar 8SVX deltas. The parsers own offsets and bounds, the audition
// package owns predictor state and decoded sample buffers.
type SampleLayout struct {
	Codec                           string
	Offset, Size, Frames, Plane     int64
	Rate, Channels, Block, PerBlock int
	Coefficients                    [][2]int
}

func ReadSampleLayout(f *os.File, format string) (a SampleLayout, err error) {
	fi, e := f.Stat()
	if e != nil {
		return a, e
	}
	r := Record{Summary: Summary{Format: format, Stamp: Stamp{Size: fi.Size()}}, Tags: Tags{}}
	switch format {
	case "CAF":
		info, e := inspectCAF(f, &r)
		if e != nil {
			return a, e
		}
		if info.priming != 0 || r.Codec != "IMA4" || info.packetFrames != 64 || int(info.packetBytes) != 34*r.Channels {
			return a, errPCM
		}
		a.Offset, a.Size, a.Block, a.PerBlock, a.Frames = info.audioStart, info.audioBytes, int(info.packetBytes), 64, info.validFrames
	case "IFF", "8SVX":
		b, e := readAt(f, 0, min(r.Size, 8192))
		if e != nil {
			return a, e
		}
		if e = readVoiceIFF(f, &r, b); e != nil {
			return a, e
		}
		if r.Codec != "8SVX Fibonacci" && r.Codec != "8SVX Exponential" {
			return a, errPCM
		}
		for pos := int64(12); pos+8 <= r.Size; {
			h, e := headerAt(f, b, pos, 8)
			if e != nil {
				return a, e
			}
			n := int64(be.Uint32(h[4:]))
			if string(h[:4]) == "BODY" {
				a.Offset, a.Size, a.Plane = pos+8, n, n/int64(r.Channels)
				a.Frames = (a.Plane - 2) * 2
				break
			}
			pos += 8 + n + (n & 1)
		}
	case "WAV", "BWF", "WAVE", "W64", "RF64", "BW64":
		d := PCMDecoder{f: f}
		l := layout{src: f, r: &r, artOnly: true, pcm: &d}
		if e = l.inspect(); e != nil {
			return a, e
		}
		if len(d.spans) != 1 || l.order != le || d.bits != 4 || d.block < 4 || d.fmtSize < 20 || r.Channels < 1 || r.Channels > 2 {
			return a, errPCM
		}
		b, e := readAt(f, d.fmtAt, min(d.fmtSize, 1046))
		if e != nil {
			return a, e
		}
		a.Offset, a.Size, a.Block, a.PerBlock = d.spans[0].file, d.length, d.block, int(le.Uint16(b[18:]))
		switch le.Uint16(b) {
		case 17:
			if d.block%(r.Channels*4) != 0 || a.PerBlock != 1+(d.block/r.Channels-4)*2 {
				return a, errPCM
			}
		case 2:
			if len(b) < 22 || d.block < 7*r.Channels || a.PerBlock != 2+(d.block-7*r.Channels)*2/r.Channels {
				return a, errPCM
			}
			n := int(le.Uint16(b[20:]))
			if n == 0 || n*4 > len(b)-22 {
				return a, errPCM
			}
			for i := range n {
				p := b[22+4*i:]
				a.Coefficients = append(a.Coefficients, [2]int{int(int16(le.Uint16(p))), int(int16(le.Uint16(p[2:])))})
			}
		default:
			return a, errPCM
		}
		if d.declared != 0xffffffff {
			a.Frames = d.declared
		}
	default:
		return a, errPCM
	}
	a.Rate, a.Channels, a.Codec = r.Rate, r.Channels, r.Codec
	if a.Size <= 0 || a.Offset < 0 || a.Offset > r.Size-a.Size || r.Channels < 1 || r.Channels > 2 {
		return a, errPCM
	}
	if a.PerBlock > 0 {
		if a.Size%int64(a.Block) != 0 {
			return a, errPCM
		}
		total := a.Size / int64(a.Block) * int64(a.PerBlock)
		if a.Frames == 0 {
			a.Frames = total
		}
		if a.Frames > total || total-a.Frames >= int64(a.PerBlock) {
			return a, errPCM
		}
	}
	if a.Frames <= 0 {
		return a, errPCM
	}
	return a, nil
}
