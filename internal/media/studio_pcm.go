package media

import (
	"math"
	"os"
)

// All these containers store unbroken interleaved samples. Probe,
// audition, and encoded-payload comparison use exactly the same layout.
type studioLayout struct {
	start, size int64
	order       byteOrder
	codec       uint16
	unsigned    bool
	frames      int64 // optional declared sample frames, checked against size
}

const unsignedPCM = 0x1001

type studioReader func(*Record, []byte) (studioLayout, error)

var studioReaders = map[string]studioReader{
	"SOX":   inspectSoX,
	"IRCAM": inspectIRCAM, "SF": inspectIRCAM, "SNDF": inspectIRCAM,
	"AVR": inspectAVR, "PVF": inspectPVF, "SDX": inspectSDX,
	"NIST": inspectSphere, "SPH": inspectSphere, "SPHERE": inspectSphere,
	"RSO": inspectRSO, "WVE": inspectWVE,
}

func StudioPCM(format string) bool { return studioReaders[format] != nil }

func readStudio(_ *os.File, r *Record, b []byte) error {
	_, err := studioAudio(r, b)
	return err
}

func studioAudio(r *Record, b []byte) (studioLayout, error) {
	read := studioReaders[r.Format]
	if read == nil {
		return studioLayout{}, errLayout
	}
	a, e := read(r, b)
	if e != nil {
		return a, e
	}
	if a.size == 0 {
		a.size = r.Size - a.start
	}
	if a.order == nil || a.start < 1 || a.size <= 0 || a.size > r.Size-a.start || r.Rate < 1 || r.Rate > 768000 || r.Channels < 1 || r.Channels > 32 {
		return a, errLayout
	}
	switch a.codec {
	case 1:
		if r.Bits != 8 && r.Bits != 16 && r.Bits != 24 && r.Bits != 32 {
			return a, errLayout
		}
		r.Codec = "PCM"
		if a.unsigned && r.Bits > 8 {
			a.codec = unsignedPCM
			r.Codec = "PCM-U"
		}
	case 3:
		if r.Bits != 32 && r.Bits != 64 {
			return a, errLayout
		}
		r.Codec = "FLOAT"
	case 6, 7:
		if r.Bits != 8 {
			return a, errLayout
		}
		r.Codec = "ALAW"
		if a.codec == 7 {
			r.Codec = "ULAW"
		}
	default:
		return a, errLayout
	}
	align := int64(r.Channels * r.Bits / 8)
	if a.size%align != 0 || a.frames != 0 && a.frames != a.size/align {
		return a, errLayout
	}
	r.Millis = sampleTime(a.size/align, r.Rate)
	r.Kbps = r.Bits * r.Channels * r.Rate / 1000
	return a, nil
}

func sampleTime(samples int64, rate int) int64 {
	if samples < 0 || rate <= 0 || samples > math.MaxInt64/1000 {
		return 0
	}
	return samples * 1000 / int64(rate)
}

func inspectSoX(r *Record, b []byte) (a studioLayout, err error) {
	if len(b) < 32 {
		return a, errLayout
	}
	switch string(b[:4]) {
	case ".SoX":
		a.order = le
	case "XoS.":
		a.order = be
	default:
		return a, errLayout
	}
	o := a.order
	a.start = int64(o.Uint32(b[4:])) + 4
	n := int64(o.Uint32(b[28:]))
	if a.start < 32+n || a.start%8 != 0 || a.start >= r.Size {
		return a, errLayout
	}
	count := o.Uint64(b[8:])
	if count != 0 && count != math.MaxUint64 && count != uint64((r.Size-a.start)/4) {
		return a, errLayout
	}
	r.Rate = int(math.Round(math.Float64frombits(o.Uint64(b[16:]))))
	r.Channels = int(o.Uint32(b[24:]))
	r.Bits, a.codec = 32, 1
	if n > 0 && 32+n <= int64(len(b)) {
		r.setDiscTag("COMMENT", fixedField(b[32:32+n]))
	}
	return a, nil
}

func inspectIRCAM(r *Record, b []byte) (a studioLayout, err error) {
	if len(b) < 1024 {
		return a, errLayout
	}
	switch le.Uint32(b) {
	case 0x64a30200, 0x64a30400, 0x0001a364, 0x0003a364:
		a.order = le
	case 0x64a30100, 0x64a30300, 0x0002a364:
		a.order = be
	default:
		return a, errLayout
	}
	a.start = 1024
	if r.Tags != nil {
		if note, _, ok := ircamNotes(b[16:1024], a.order); ok {
			r.setDiscTag("COMMENT", fixedField(note))
		}
	}
	r.Rate = int(math.Round(float64(math.Float32frombits(a.order.Uint32(b[4:])))))
	r.Channels = int(a.order.Uint32(b[8:]))
	switch t := a.order.Uint32(b[12:]); t {
	case 1, 2, 3, 0x40004:
		r.Bits, a.codec = int(t&255)*8, 1
	case 4, 8:
		r.Bits, a.codec = int(t)*8, 3
	case 0x10001:
		r.Bits, a.codec = 8, 6
	case 0x20001:
		r.Bits, a.codec = 8, 7
	default:
		return a, errLayout
	}
	return a, nil
}
