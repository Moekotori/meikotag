package audition

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"

	"github.com/egoist/mygo/audio/aac"
	"github.com/egoist/mygo/audio/flac"
	"github.com/egoist/mygo/audio/mp4"
	"github.com/pion/opus"
	"meikotag/internal/media"
)

type packets interface {
	io.Closer
	ReadPacket() ([]byte, error)
	SeekFrame(int64) (int64, error)
}

type packetDecoder struct {
	source                    packets
	opus                      *opus.Decoder
	codec                     mp4.Codec
	drained                   bool
	rate, channels            int
	gain                      float32
	total, preSkip, pos, skip int64
	buf, pending              []float32
}

func openOgg(f *os.File) (*packetDecoder, error) {
	o, err := media.OpenOggAudio(f)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(o.Header, []byte("OpusHead")) {
		return openOpus(o, o.Header, o.Total)
	}
	// STREAMINFO is enough for the FLAC packet decoder.
	info := bytes.Clone(o.Header[13:])
	info[0] |= 0x80
	c, err := flac.NewCodec(info)
	if err != nil {
		return nil, err
	}
	return &packetDecoder{source: o, codec: c, rate: c.SampleRate(), channels: 2, total: o.Total}, nil
}

func openMatroska(f *os.File) (*packetDecoder, error) {
	src, err := media.OpenMatroskaAudio(f)
	if err != nil {
		return nil, err
	}
	var codec mp4.Codec
	switch src.Codec {
	case "OPUS":
		return openOpus(src, src.Header, src.Total)
	case "FLAC":
		if len(src.Header) < 42 || string(src.Header[:4]) != "fLaC" {
			return nil, errors.New("Matroska 缺少 FLAC 流信息")
		}
		info := bytes.Clone(src.Header[4:42])
		info[0] |= 0x80
		codec, err = flac.NewCodec(info)
	case "AAC":
		codec, err = aac.NewCodec(src.Header)
	default:
		return nil, errors.New("不支持此 Matroska 编码")
	}
	if err != nil {
		return nil, err
	}
	return &packetDecoder{source: src, codec: codec, rate: codec.SampleRate(), channels: 2, total: src.Total}, nil
}

func openOpus(src packets, head []byte, total int64) (*packetDecoder, error) {
	if len(head) < 19 || string(head[:8]) != "OpusHead" || head[8] > 15 || head[18] != 0 || head[9] < 1 || head[9] > 2 {
		return nil, errors.New("Opus 试听支持单声道或立体声标准映射")
	}
	ch := int(head[9])
	skip := int64(binary.LittleEndian.Uint16(head[10:]))
	gainDB := float64(int16(binary.LittleEndian.Uint16(head[16:]))) / 256
	if total <= skip {
		return nil, io.ErrUnexpectedEOF
	}
	c, err := opus.NewDecoderWithOutput(48000, ch)
	if err != nil {
		return nil, err
	}
	return &packetDecoder{source: src, opus: &c, rate: 48000, channels: ch, preSkip: skip, skip: skip, total: total - skip,
		gain: float32(math.Pow(10, gainDB/20)), buf: make([]float32, 5760*ch)}, nil
}

func (d *packetDecoder) Close() error    { return d.source.Close() }
func (d *packetDecoder) Channels() int   { return d.channels }
func (d *packetDecoder) SampleRate() int { return d.rate }
func (d *packetDecoder) Len() int64      { return d.total }

func (d *packetDecoder) SetPosition(frame int64) error {
	if frame < 0 || frame > d.total {
		return io.EOF
	}
	target := frame + d.preSkip
	from := target
	if d.opus != nil {
		// At least 80 ms of Opus history must be decoded before the target.
		from = max(0, target-3840)
		if err := d.opus.Init(d.rate, d.channels); err != nil {
			return err
		}
	} else {
		d.codec.Reset()
		from = max(0, target-int64(d.codec.Preroll()*d.codec.PacketFrames()))
	}
	actual, err := d.source.SeekFrame(from)
	if err != nil {
		return err
	}
	d.skip, d.pos, d.pending = target-actual, frame, nil
	d.drained = false
	return nil
}

func (d *packetDecoder) Read(dst []float32) (int, error) {
	if d.pos == d.total {
		return 0, io.EOF
	}
	ch := d.channels
	done := 0
	for len(dst) >= ch && d.pos < d.total {
		if len(d.pending) == 0 {
			packet, err := d.source.ReadPacket()
			var frames int
			if err == io.EOF {
				dr, ok := d.codec.(interface {
					Drain([]float32) ([]float32, error)
				})
				if d.drained || !ok {
					return done, io.ErrUnexpectedEOF
				}
				d.drained = true
				d.buf, err = dr.Drain(d.buf[:0])
				frames = len(d.buf) / ch
			} else if err != nil {
				return done, err
			} else if len(packet) == 0 {
				return done, io.ErrUnexpectedEOF
			} else if d.opus != nil {
				frames, err = d.opus.DecodeToFloat32(packet, d.buf)
			} else {
				d.buf, err = d.codec.Decode(d.buf[:0], packet)
				frames = len(d.buf) / ch
				if err == nil && frames == 0 && d.codec.Preroll() > 0 {
					continue
				}
			}
			if err != nil {
				return done, err
			}
			if frames <= 0 || frames > len(d.buf)/ch {
				return done, io.ErrNoProgress
			}
			drop := min(d.skip, int64(frames))
			d.skip -= drop
			d.pending = d.buf[int(drop)*ch : frames*ch]
			if d.opus != nil && d.gain != 1 {
				for i, v := range d.pending {
					d.pending[i] = min(1, max(-1, v*d.gain))
				}
			}
		}
		n := int(min(int64(min(len(dst), len(d.pending))/ch), d.total-d.pos))
		samples := n * ch
		copy(dst, d.pending[:samples])
		d.pending = d.pending[samples:]
		dst = dst[samples:]
		done += samples
		d.pos += int64(n)
	}
	return done, nil
}
