package media

// ADTS frames are independently sized. A large leading ID3 picture must
// not count toward the playing time or the audio bitrate. A folder probe
// samples a bounded prefix; opening a normal song counts every frame.
func (l *layout) adts(start int64) error {
	r := l.r
	end := r.Size
	if end-start < 7 {
		return errLayout
	}
	if end-start > 128 {
		if v, e := readAt(l.src, end-128, 3); e == nil && string(v) == "TAG" {
			end -= 128
		}
	}
	if end-start > 32 {
		if v, e := readAt(l.src, end-32, 32); e == nil && string(v[:8]) == "APETAGEX" {
			if n := int64(le.Uint32(v[12:16])); n >= 32 && n < end-start {
				end -= n
				if le.Uint32(v[20:24])&0x80000000 != 0 && end-start > 32 {
					end -= 32
				}
			}
		}
	}
	limit := int64(128 << 10)
	if l.full {
		limit = 64 << 20
	}
	// The splice plan needs the ID3 boundary and first valid header.
	// Read() on the verified output still checks and times the full song.
	if l.artOnly || l.preparing {
		limit = 1
	}
	w := window{f: l.src}
	if limit > 1 && end-start > 8192 {
		buf := bufPool.Get().(*[]byte)
		defer bufPool.Put(buf)
		w.b = (*buf)[:0:min(int64(cap(*buf)), limit)]
	}
	var h [7]byte
	rates := [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
	pos := start
	var samples int64
	for pos < end && pos-start < limit && samples < 1<<30 {
		if end-pos < 7 {
			return errLayout
		}
		if _, err := w.ReadAt(h[:], pos); err != nil {
			return err
		}
		if h[0] != 255 || h[1]&0xf6 != 0xf0 {
			// Stop at trailing padding only after finding valid frames.
			if samples > 0 && h == [7]byte{} {
				end = pos
				break
			}
			return errLayout
		}
		index := h[2] >> 2 & 15
		if int(index) >= len(rates) {
			return errLayout
		}
		channels := int(h[2]&1)<<2 | int(h[3]>>6)
		if channels == 7 {
			channels = 8
		}
		header := int64(7)
		if h[1]&1 == 0 {
			header = 9
		}
		size := int64(h[3]&3)<<11 | int64(h[4])<<3 | int64(h[5]>>5)
		if size <= header || size > end-pos {
			return errLayout
		}
		if samples == 0 {
			r.Codec, r.Rate, r.Channels = "AAC", rates[index], channels
		} else if r.Rate != rates[index] || r.Channels != channels {
			return errLayout
		}
		samples += int64(1+(h[6]&3)) * 1024
		pos += size
	}
	if samples == 0 {
		return errLayout
	}
	length := float64(samples) * 1000 / float64(r.Rate)
	r.Kbps = int(float64(pos-start)*8/length + .5)
	r.Millis = int64(length*(float64(end-start)/float64(pos-start)) + .5)
	return nil
}
