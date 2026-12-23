package media

import "os"

// CRI ADX ADPCM. Do not treat a key-protected variant as a plain stream.
func readADX(f *os.File, r *Record, b []byte) error {
	if len(b) < 24 || be.Uint16(b) != 0x8000 || b[4] < 2 || b[4] > 4 || b[5] != 18 || b[6] != 4 || b[19] != 0 {
		return errLayout
	}
	start := 4 + int64(be.Uint16(b[2:]))
	r.Channels, r.Rate = int(b[7]), int(be.Uint32(b[8:]))
	samples := int64(be.Uint32(b[12:]))
	if start < 24 || r.Channels < 1 || r.Channels > 32 || r.Rate < 1 || r.Rate > 768000 || samples == 0 || start+(samples+31)/32*int64(18*r.Channels) > r.Size {
		return errLayout
	}
	marker, err := readAt(f, start-6, 6)
	if err != nil || string(marker) != "(c)CRI" {
		return errLayout
	}
	r.Millis = samples * 1000 / int64(r.Rate)
	r.Codec = "ADX"
	return nil
}
