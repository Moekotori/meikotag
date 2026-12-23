package media

import (
	"errors"
	"io"
	"math"
	"os"
)

// PCMDecoder streams by absolute byte offset. A seek never has to read the
// samples before it, even in a 64-bit container or a file with several data chunks.
type PCMDecoder struct {
	f                           *os.File
	order                       byteOrder
	codec                       uint16
	rate, channels, bits, block int
	signed8                     bool
	spans                       []pcmSpan
	length, pos                 int64 // logical bytes across all spans
	index                       int
	buf                         []byte
	fmtAt, fmtSize, declared    int64 // extended WAVE format and fact chunk
}

type pcmSpan struct {
	file, start, end int64
	plane            int64 // nonzero distance between channels in a planar block
}

func (d *PCMDecoder) add(file, n int64) {
	d.spans = append(d.spans, pcmSpan{file: file, start: d.length, end: d.length + n})
	d.length += n
}

var errPCM = errors.New("暂不支持此音频编码或声道布局的试听")

// OpenPCM takes ownership of f on success only. WAVE_FORMAT_EXTENSIBLE's
// valid bits are for display; sample storage uses the container's bit width.
func OpenPCM(f *os.File) (*PCMDecoder, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	d := &PCMDecoder{f: f}
	r := Record{Summary: Summary{Path: f.Name(), Format: fileFormat(f.Name()), Stamp: Stamp{Size: fi.Size()}}, Tags: Tags{}}
	if ExtraPCM(r.Format) {
		if e := d.extraLayout(&r); e != nil {
			return nil, e
		}
		d.bits, d.block = r.Bits, r.Bits*r.Channels/8
	} else if StudioPCM(r.Format) {
		head, e := readAt(f, 0, min(r.Size, 8192))
		if e != nil {
			return nil, e
		}
		info, e := studioAudio(&r, head)
		if e != nil {
			return nil, e
		}
		d.add(info.start, info.size)
		d.codec, d.order, d.signed8, d.bits, d.block = info.codec, info.order, !info.unsigned, r.Bits, r.Bits*r.Channels/8
	} else if r.Format == "AU" || r.Format == "SND" {
		head, e := readAt(f, 0, 24)
		if e != nil {
			return nil, e
		}
		a, e := inspectAU(&r, head)
		if e != nil {
			return nil, e
		}
		d.add(a.start, a.size)
		d.codec, d.order, d.signed8, d.bits, d.block = a.codec, be, true, r.Bits, r.Bits*r.Channels/8
	} else if r.Format == "CAF" {
		info, e := inspectCAF(f, &r)
		if e != nil {
			return nil, e
		}
		d.add(info.audioStart, info.audioBytes)
		d.bits = r.Bits
		d.order = be
		d.signed8 = true
		switch r.Codec {
		case "LPCM":
			if info.flags & ^uint32(3) != 0 {
				return nil, errPCM
			}
			d.codec = 1
			if info.flags&1 != 0 {
				d.codec = 3
			}
			if info.flags&2 != 0 {
				d.order = le
			}
		case "ALAW":
			d.codec, d.bits = 6, 8
		case "ULAW":
			d.codec, d.bits = 7, 8
		default:
			return nil, errPCM
		}
		if info.packetFrames == 0 || info.packetBytes%info.packetFrames != 0 {
			return nil, errPCM
		}
		d.block = int(info.packetBytes / info.packetFrames)
	} else {
		l := layout{src: f, r: &r, artOnly: true, pcm: d}
		if err := l.inspect(); err != nil {
			return nil, err
		}
		d.order = l.order
	}
	d.channels, d.rate = r.Channels, r.Rate
	if d.rate < 1 || d.rate > 768000 || d.channels < 1 || d.channels > 32 || d.length == 0 || d.bits%8 != 0 || d.block <= 0 || d.block != d.channels*(d.bits/8) {
		return nil, errPCM
	}
	switch d.codec {
	case 1, unsignedPCM:
		if d.bits > 32 {
			return nil, errPCM
		}
	case 3:
		if d.bits != 32 && d.bits != 64 {
			return nil, errPCM
		}
	case 6, 7:
		if d.bits != 8 {
			return nil, errPCM
		}
	default:
		return nil, errPCM
	}
	for _, s := range d.spans {
		if s.end%int64(d.block) != 0 {
			return nil, errPCM
		}
	}
	return d, nil
}

func (d *PCMDecoder) SampleRate() int { return d.rate }
func (d *PCMDecoder) Channels() int   { return d.channels }
func (d *PCMDecoder) Len() int64      { return d.length / int64(d.block) }
func (d *PCMDecoder) Close() error    { return d.f.Close() }
func (d *PCMDecoder) SetPosition(frame int64) error {
	if frame < 0 || frame > d.Len() {
		return io.EOF
	}
	d.pos = frame * int64(d.block)
	d.index = 0
	for d.index < len(d.spans) && d.spans[d.index].end <= d.pos {
		d.index++
	}
	return nil
}

func (d *PCMDecoder) Read(dst []float32) (int, error) {
	if d.pos >= d.length {
		return 0, io.EOF
	}
	done := 0
	for len(dst) >= d.channels && d.index < len(d.spans) {
		s := d.spans[d.index]
		n := int(min(int64(len(dst)/d.channels)*int64(d.block), s.end-d.pos))
		if cap(d.buf) < n {
			d.buf = make([]byte, n)
		}
		data := d.buf[:n]
		count := n / d.block * d.channels
		width := d.bits / 8
		if s.plane != 0 {
			size := n / d.channels
			for ch := range d.channels {
				at := s.file + int64(ch)*s.plane + (d.pos-s.start)/int64(d.channels)
				if _, e := d.f.ReadAt(data[:size], at); e != nil {
					return done, e
				}
				for i := range count / d.channels {
					dst[i*d.channels+ch] = d.sample(data[i*width:])
				}
			}
		} else {
			if _, e := d.f.ReadAt(data, s.file+(d.pos-s.start)); e != nil {
				return done, e
			}
			for i := range count {
				dst[i] = d.sample(data[i*width:])
			}
		}
		done += count
		dst = dst[count:]
		d.pos += int64(n)
		if d.pos == s.end {
			d.index++
		}
	}
	return done, nil
}

func (d *PCMDecoder) sample(b []byte) float32 {
	switch d.codec {
	case unsignedPCM:
		switch d.bits {
		case 16:
			return (float32(d.order.Uint16(b)) - 32768) / 32768
		case 24:
			lo, hi := b[0], b[2]
			if d.order == be {
				lo, hi = hi, lo
			}
			return float32(int(lo)|int(b[1])<<8|int(hi)<<16)/(1<<23) - 1
		case 64:
			return float32(d.order.Uint64(b))/(1<<63) - 1
		default:
			return float32(d.order.Uint32(b))/(1<<31) - 1
		}
	case 3:
		var v float64
		if d.bits == 32 {
			v = float64(math.Float32frombits(d.order.Uint32(b)))
		} else {
			v = math.Float64frombits(d.order.Uint64(b))
		}
		if math.IsNaN(v) {
			return 0
		}
		return float32(min(1, max(-1, v)))
	case 6, 7:
		return g711(b[0], d.codec == 6)
	}
	switch d.bits {
	case 8:
		if d.signed8 {
			return float32(int8(b[0])) / 128
		}
		return (float32(b[0]) - 128) / 128
	case 16:
		return float32(int16(d.order.Uint16(b))) / 32768
	case 24:
		lo, mid, hi := b[0], b[1], b[2]
		if d.order == be {
			hi, lo = lo, hi
		}
		return float32(int32(int8(hi))<<16|int32(mid)<<8|int32(lo)) / (1 << 23)
	case 64:
		return float32(int64(d.order.Uint64(b))) / (1 << 63)
	default:
		return float32(int32(d.order.Uint32(b))) / (1 << 31)
	}
}

func g711(b byte, alaw bool) float32 {
	var v int
	if alaw {
		b ^= 0x55
		exp := int(b >> 4 & 7)
		v = int(b&15)*16 + 8
		if exp > 0 {
			v = (v + 256) << (exp - 1)
		}
		if b&128 == 0 {
			v = -v
		}
	} else {
		b = ^b
		v = ((int(b&15)*8 + 132) << (b >> 4 & 7)) - 132
		if b&128 != 0 {
			v = -v
		}
	}
	return float32(v) / 32768
}
