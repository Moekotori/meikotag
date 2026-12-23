package media

import (
	"bytes"
	"hash/crc32"
	"os"
	"strconv"
	"strings"
)

const dreamcast = "DSF (Dreamcast)"

// Separate .dsf from native DSD by magic, and the other PSF variants by
// version. Libraries are deliberately absent: they are not standalone music.
var psfVersions = map[string]byte{
	"PSF": 1, "MINIPSF": 1, "PSF1": 1, "MINIPSF1": 1,
	"PSF2": 2, "MINIPSF2": 2, "SSF": 0x11, "MINISSF": 0x11,
	dreamcast: 0x12, "MINIDSF": 0x12, "USF": 0x21, "MINIUSF": 0x21,
	"GSF": 0x22, "MINIGSF": 0x22, "SNSF": 0x23, "MINISNSF": 0x23,
	"2SF": 0x24, "MINI2SF": 0x24, "NCSF": 0x25, "MININCSF": 0x25,
	"QSF": 0x41, "MINIQSF": 0x41,
}

// SoundProgram prevents the player from passing PSF files and embedded
// library paths to an external decoder.
func (r *Record) SoundProgram() bool { return psfVersions[r.Format] != 0 }

func readPSF(f *os.File, r *Record, b []byte) error {
	if len(b) < 16 || string(b[:3]) != "PSF" || b[3] == 0 || b[3] != psfVersions[r.Format] {
		return errLayout
	}
	offset := 16 + int64(le.Uint32(b[4:]))
	n := int64(le.Uint32(b[8:]))
	end := offset + n
	if end > r.Size {
		return errLayout
	}
	// Check the program CRC when it fits in the probe. Never unpack the
	// executable, open a referenced library or read an unbounded tail.
	if end <= int64(len(b)) && crc32.ChecksumIEEE(b[offset:end]) != le.Uint32(b[12:]) {
		return errLayout
	}
	r.Codec = strings.TrimPrefix(r.Format, "MINI")
	if end == r.Size {
		if end == 16 {
			return errLayout
		}
		return nil
	}
	if r.Size-end > 256<<10 {
		return errLayout
	}
	tags, e := headerAt(f, b, end, r.Size-end)
	if e != nil || !bytes.HasPrefix(tags, []byte("[TAG]")) {
		return errLayout
	}
	var length, fade int64
	library := false
	for line := range bytes.SplitSeq(bytes.TrimRight(tags[5:], "\x00"), []byte{'\n'}) {
		name, raw, ok := bytes.Cut(line, []byte{'='})
		if !ok || len(name) > 32 || len(raw) > 65536 || bytes.IndexByte(raw, 0) >= 0 {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(string(name)))
		switch key {
		case "_LIB":
			library = len(bytes.TrimSpace(raw)) > 0
			continue
		case "LENGTH":
			length = gameTime(string(bytes.TrimSpace(raw)))
			continue
		case "FADE":
			fade = gameTime(string(bytes.TrimSpace(raw)))
			continue
		case "GAME":
			key = "ALBUM"
		case "YEAR":
			key = "DATE"
		case "PSFBY", "USFBY", "GSFBY":
			key = "ENCODEDBY"
		case "TITLE", "ARTIST", "ALBUM", "COMPOSER", "COPYRIGHT", "GENRE", "COMMENT", "TRACKNUMBER":
		default:
			continue
		}
		r.setDiscTag(key, fixedField(raw))
	}
	if end == 16 && !library {
		return errLayout
	}
	if length > 0 {
		r.Millis = length + fade
	}
	return nil
}

// A length is seconds, m:ss or h:mm:ss with optional fractional seconds.
func gameTime(v string) int64 {
	whole, frac, has := strings.Cut(strings.Replace(v, ",", ".", 1), ".")
	var seconds int64
	parts := 0
	for field := range strings.SplitSeq(whole, ":") {
		num, e := strconv.ParseUint(field, 10, 32)
		if e != nil || parts >= 3 || parts > 0 && num >= 60 {
			return 0
		}
		seconds = seconds*60 + int64(num)
		parts++
	}
	if !has {
		return seconds * 1000
	}
	if len(frac) == 0 || len(frac) > 9 {
		return 0
	}
	if _, e := strconv.ParseUint(frac, 10, 32); e != nil {
		return 0
	}
	ms, _ := strconv.ParseInt((frac + "000")[:3], 10, 32)
	return seconds*1000 + ms
}
