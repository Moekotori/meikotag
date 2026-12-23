package media

import "os"

// Yamaha SMAF stores ADPCM waves in ATR tracks. Score-only ringtones
// need a synthesizer and do not have an audio payload suitable for editing.
func readSMAF(f *os.File, r *Record, b []byte) error {
	return inspectSMAF(f, r, b, nil)
}

// SMAFWave identifies the embedded Awa sample. The score itself can
// contain timing, repetition and other events which are not synthesised.
type SMAFWave struct {
	Offset, Size   int64
	Rate, Channels int
}

func ReadSMAFWave(f *os.File) (SMAFWave, error) {
	info, e := f.Stat()
	if e != nil {
		return SMAFWave{}, e
	}
	head, e := readAt(f, 0, min(8192, info.Size()))
	if e != nil {
		return SMAFWave{}, e
	}
	var r Record
	r.Size = info.Size()
	var w SMAFWave
	e = inspectSMAF(f, &r, head, &w)
	return w, e
}

func inspectSMAF(f *os.File, r *Record, b []byte, w *SMAFWave) error {
	if len(b) < 22 || string(b[:4]) != "MMMD" || int64(be.Uint32(b[4:]))+8 != r.Size || string(b[8:12]) != "CNTI" {
		return errLayout
	}
	if r.Tags != nil {
		meta, _, e := smafMetadata(f, b, r.Size)
		if e == nil {
			for _, v := range meta.entries {
				if k := smafKeys[v.key]; k != "" {
					r.setDiscTag(k, v.value)
				}
			}
		}
	}
	var pos int64 = 8
	for range 128 {
		if pos+8 > r.Size-2 {
			return errLayout
		}
		head, e := headerAt(f, b, pos, 8)
		if e != nil {
			return e
		}
		pos += 8
		size := int64(be.Uint32(head[4:]))
		end := pos + size
		// Some encoders omit the optional final two bytes from the file.
		if end > r.Size {
			return errLayout
		}
		if string(head[:3]) != "ATR" {
			pos = end
			continue
		}
		if size < 15 {
			return errLayout
		}
		p, e := headerAt(f, b, pos, 6)
		if e != nil {
			return e
		}
		mode := p[2]
		if mode&0x70 != 0x10 || mode&15 > 4 {
			return errLayout
		}
		rate := [...]int{4000, 8000, 11025, 22050, 44100}[mode&15]
		ch := 1 + int(mode>>7)
		pos += 6
		for i := 0; pos+8 <= end && i < 256; i++ {
			h, e := headerAt(f, b, pos, 8)
			if e != nil {
				return e
			}
			pos += 8
			n := int64(be.Uint32(h[4:]))
			if pos+n > end {
				return errLayout
			}
			if string(h[:3]) == "Awa" && n > 0 {
				if w != nil {
					*w = SMAFWave{pos, n, rate, ch}
				}
				return streamInfo(r, "Yamaha ADPCM", rate, ch, n*2/int64(ch))
			}
			pos += n
		}
		return errLayout
	}
	return errLayout
}
