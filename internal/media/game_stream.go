package media

import (
	"bytes"
	"os"
)

// Durations are derived from sample counts or the encoded frame layout,
// never from the number of speaker channels reported by a renderer.
func streamInfo(r *Record, codec string, rate, channels int, samples int64) error {
	if rate < 1 || rate > 768000 || channels < 1 || channels > 64 || samples < 0 {
		return errLayout
	}
	r.Codec, r.Rate, r.Channels = codec, rate, channels
	r.Millis = sampleTime(samples, rate)
	return nil
}

func readGameStream(_ *os.File, r *Record, b []byte) error {
	switch r.Format {
	case "VAG":
		if len(b) < 48 || string(b[:4]) != "VAGp" {
			return errLayout
		}
		size := int64(be.Uint32(b[12:]))
		ch, at := 1, int64(48)
		if be.Uint32(b[4:]) == 4 {
			ch, at = 2, 128
		}
		if size == 0 || size%16 != 0 || size > r.Size-at {
			return errLayout
		}
		r.setDiscTag("TITLE", fixedField(b[32:48]))
		return streamInfo(r, "PSX ADPCM", int(be.Uint32(b[16:])), ch, size/16*28)
	case "XVAG":
		if len(b) < 64 || string(b[:4]) != "XVAG" || string(b[32:36]) != "fmat" {
			return errLayout
		}
		var order byteOrder = le
		if le.Uint32(b[4:]) > be.Uint32(b[4:]) {
			order = be
		}
		off := int64(order.Uint32(b[4:]))
		if off < 64 || off >= r.Size {
			return errLayout
		}
		return streamInfo(r, "XVAG", int(order.Uint32(b[56:])), int(order.Uint32(b[40:])), int64(order.Uint32(b[48:])))
	case "KVAG":
		if len(b) < 14 || string(b[:4]) != "KVAG" || int64(le.Uint32(b[4:])) != r.Size-14 || r.Size <= 14 || le.Uint16(b[12:]) > 1 {
			return errLayout
		}
		ch := 1 + int(le.Uint16(b[12:]))
		return streamInfo(r, "IMA SSI", int(le.Uint32(b[8:])), ch, (r.Size-14)*2/int64(ch))
	case "APM":
		if len(b) < 100 || le.Uint16(b) != 0x2000 || string(b[20:24]) != "vs12" || string(b[96:100]) != "DATA" || int64(le.Uint32(b[28:])) != r.Size-100 || r.Size <= 100 {
			return errLayout
		}
		ch := int(le.Uint16(b[2:]))
		if ch < 1 || ch > 2 {
			return errLayout
		}
		return streamInfo(r, "IMA APM", int(le.Uint32(b[4:])), ch, (r.Size-100)*2/int64(ch))
	case "ALP", "TUN":
		if len(b) < 16 || string(b[:4]) != "ALP " || string(b[8:14]) != "ADPCM\x00" {
			return errLayout
		}
		header := int(le.Uint32(b[4:]))
		ch, rate := int(b[15]), 22050
		if (header != 8 && header != 12) || len(b) <= header+8 || ch < 1 || ch > 2 {
			return errLayout
		}
		if header == 12 {
			rate = int(le.Uint32(b[16:]))
		}
		return streamInfo(r, "IMA ALP", rate, ch, (r.Size-8-int64(header))*2/int64(ch))
	case "AST":
		if len(b) < 96 || string(b[:4]) != "STRM" || int64(be.Uint32(b[4:])) != r.Size-64 || string(b[64:68]) != "BLCK" {
			return errLayout
		}
		ch := int(be.Uint16(b[12:]))
		block := int64(be.Uint32(b[68:]))
		if ch < 1 || ch > 16 || block == 0 || block*int64(ch) > r.Size-96 || be.Uint16(b[8:]) > 1 {
			return errLayout
		}
		codec := "AFC ADPCM"
		if be.Uint16(b[8:]) == 1 {
			codec = "PCM planar"
			r.Bits = 16
		}
		return streamInfo(r, codec, int(be.Uint32(b[16:])), ch, int64(be.Uint32(b[20:])))
	case "AUD":
		if len(b) < 20 || int64(le.Uint32(b[2:])) != r.Size-12 || b[10] > 3 || (b[11] != 1 && b[11] != 99) || le.Uint32(b[16:]) != 0xdeaf {
			return errLayout
		}
		if n := int64(le.Uint16(b[12:])); n == 0 || n > r.Size-20 {
			return errLayout
		}
		ch := 1 + int(b[10]&1)
		width := 1 + int(b[10]>>1)
		return streamInfo(r, "Westwood AUD", int(le.Uint16(b)), ch, int64(le.Uint32(b[6:]))/int64(ch*width))
	case "MSF":
		if len(b) < 64 || string(b[:3]) != "MSF" || r.Size <= 64 {
			return errLayout
		}
		size := int64(be.Uint32(b[12:]))
		if size == 0 || size != 0xffffffff && size > r.Size-64 || be.Uint32(b[4:]) > 0x20 {
			return errLayout
		}
		return streamInfo(r, "Sony MSF", int(be.Uint32(b[16:])), int(be.Uint32(b[8:])), 0)
	case "RSD":
		if len(b) < 128 || string(b[:3]) != "RSD" || b[3] < '2' || b[3] > '6' || len(bytes.TrimSpace(b[4:8])) == 0 {
			return errLayout
		}
		switch string(b[4:8]) {
		case "PCM ", "PCMB", "VAG ", "XADP", "GADP", "WADP", "RADP", "OOGV", "XMA ", "AT3+", "DSP ", "ADPC":
		default:
			return errLayout
		}
		return streamInfo(r, "RSD "+string(bytes.TrimSpace(b[4:8])), int(le.Uint32(b[16:])), int(le.Uint32(b[8:])), 0)
	}
	return errLayout
}
