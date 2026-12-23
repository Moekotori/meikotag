package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

const (
	RawDSD       = "DSD RAW"
	SACD         = "SACD ISO"
	sector       = 2048
	masterOffset = 510 * sector
)

func TagPath(path string) string { return path + ".meikotag" }
func MayHaveCompanion(path string) bool {
	ext := extension(path)
	return ext == "dsd" || ext == "dsf" || ext == "iso" || audioTypes[ext] != nil
}

// Only accept an actual SACD master table. A directory full of unrelated
// software or data images should not produce tracks or scan failures.
func pathIsISO(path string) bool { return strings.EqualFold(filepath.Ext(path), ".iso") }
func DiscImage(path string) bool {
	if !pathIsISO(path) {
		return true
	}
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	var magic [8]byte
	_, e = f.ReadAt(magic[:], masterOffset)
	return e == nil && string(magic[:]) == "SACDMTOC"
}

func discString(b []byte, charset byte) string {
	b, _, _ = bytes.Cut(b, []byte{0})
	if len(b) == 0 {
		return ""
	}
	var enc encoding.Encoding
	switch charset & 7 {
	case 2, 7:
		enc = charmap.ISO8859_1
	case 3:
		enc = japanese.ShiftJIS
	case 4:
		enc = korean.EUCKR
	case 5:
		enc = simplifiedchinese.GBK
	case 6:
		enc = traditionalchinese.Big5
	}
	if enc != nil {
		text, err := enc.NewDecoder().Bytes(b)
		if err != nil {
			return ""
		}
		b = text
	}
	if !utf8.Valid(b) || bytes.ContainsRune(b, '\ufffd') {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func (r *Record) setDiscTag(k, v string) {
	if v != "" && r.Tags.First(k) == "" {
		r.Tags[k] = []string{v}
	}
}

// Album and disc text are offsets into each 2048-byte language block.
// Do not scan audio sectors or interpret an image as a single recording.
func (r *Record) readMaster(f *os.File, toc []byte) error {
	if len(toc) < 9*sector || string(toc[:8]) != "SACDMTOC" {
		return errors.New("未找到 SACD 主目录，已忽略普通 ISO")
	}
	r.Format = SACD
	r.Codec = "DSD"
	r.Bits, r.Rate = 1, 2822400
	u16 := binary.BigEndian.Uint16
	for offset, k := range map[int]string{16: "DISCTOTAL", 18: "DISCNUMBER"} {
		if n := int(u16(toc[offset:])); n > 0 {
			r.setDiscTag(k, strconv.Itoa(n))
		}
	}
	r.setDiscTag("CATALOGNUMBER", discString(toc[24:40], 1))
	if year := int(u16(toc[120:])); year >= 1900 && year <= 9999 {
		date := strconv.Itoa(year)
		if month, day := toc[122], toc[123]; month >= 1 && month <= 12 && day >= 1 && day <= 31 {
			date = fmt.Sprintf("%04d-%02d-%02d", year, month, day)
		}
		r.setDiscTag("DATE", date)
	}
	for i := 0; i < 8; i++ {
		block := toc[(i+1)*sector : (i+2)*sector]
		if string(block[:8]) != "SACDText" {
			continue
		}
		text := func(pos int) string {
			p := int(u16(block[pos:]))
			if p < 48 || p >= sector {
				return ""
			}
			return discString(block[p:], toc[138+i*4])
		}
		r.setDiscTag("ALBUM", text(16))
		r.setDiscTag("ALBUMARTIST", text(18))
		r.setDiscTag("TITLE", text(32))
		r.setDiscTag("ARTIST", text(34))
		r.setDiscTag("LABEL", text(36))
		r.setDiscTag("LABEL", text(20))
		r.setDiscTag("COPYRIGHT", text(38))
		r.setDiscTag("COPYRIGHT", text(22))
	}
	r.setDiscTag("ARTIST", r.Tags.First("ALBUMARTIST"))
	for _, p := range []int{64, 68, 72, 76} {
		start := int64(binary.BigEndian.Uint32(toc[p:])) * sector
		if start == 0 || start+sector > r.Size {
			continue
		}
		area, e := readAt(f, start, sector)
		if e != nil || string(area[:8]) != "TWOCHTOC" && string(area[:8]) != "MULCHTOC" {
			continue
		}
		r.Channels = int(area[32])
		if area[69] > 0 {
			r.setDiscTag("TRACKTOTAL", strconv.Itoa(int(area[69])))
		}
		if area[65] < 60 && area[66] < 75 {
			frames := (int64(area[64])*60+int64(area[65]))*75 + int64(area[66])
			r.Millis = frames * 1000 / 75
			// Audio sector numbers are inclusive. Keep the exact 75 Hz
			// timebase for seeking, without touching any audio during scan.
			first, last := int64(be.Uint32(area[72:])), int64(be.Uint32(area[76:]))
			mode := area[21] & 15
			if area[20] == 4 && (mode == 0 || mode == 2 || mode == 3) && frames > 0 && first >= start/sector+int64(u16(area[10:])) && last >= first && last < r.Size/sector && (r.Channels == 2 || r.Channels == 5 || r.Channels == 6) {
				r.Stream.Offset, r.Stream.Size = first*sector, (last-first+1)*sector
				r.Stream.Samples, r.Stream.Block = frames*37632, 1
				if mode == 0 {
					r.Codec = "DST"
				}
			}
		}
		break
	}
	return nil
}

func (r *Record) readDisc(f *os.File, full bool, side string) error {
	var toc []byte
	if r.Format == "ISO" || r.Format == SACD {
		var err error
		toc, err = readAt(f, masterOffset, 9*sector)
		if err != nil {
			return errors.New("SACD 主目录不完整")
		}
		if err = r.readMaster(f, toc); err != nil {
			return err
		}
	} else {
		r.Format = RawDSD
		r.Codec = "DSD"
		r.Bits = 1
	}
	if err := r.bindSidecar(f, full, side, toc, nil); err != nil {
		return err
	}
	if r.Format == RawDSD {
		rate, channels, layout, e := RawSettings(r.Tags)
		if e == nil {
			r.Rate, r.Channels = rate, channels
			r.Stream.Size, r.Stream.Block, r.Stream.LSB = r.Size, 1, layout == "LSB"
			r.Millis = r.Size * 8000 / int64(rate*channels)
		}
	}
	return nil
}

// Keep the original SACD and raw DSD fingerprint layout. New readers can
// reuse their header for the first sample. No audio payload is rewritten.
func (r *Record) bindSidecar(f *os.File, full bool, side string, prefix, head []byte) error {
	if !full && side != "" {
		if _, err := os.Lstat(side); errors.Is(err, os.ErrNotExist) {
			return nil
		}
	}
	h := sha256.New()
	var size [8]byte
	binary.LittleEndian.PutUint64(size[:], uint64(r.Size))
	h.Write(size[:])
	h.Write(prefix)
	n := min(r.Size, int64(8192))
	if len(head) != int(n) {
		head = make([]byte, n)
		if _, err := f.ReadAt(head, 0); err != nil {
			return err
		}
	}
	h.Write(head)
	for _, off := range []int64{(r.Size - n) / 2, r.Size - n} {
		if off != 0 {
			if _, err := f.ReadAt(head, off); err != nil {
				return err
			}
		}
		h.Write(head)
	}
	r.discID = hex.EncodeToString(h.Sum(nil)[:16])
	r.token = ""
	if side != "" {
		return r.readSidecar(side, full)
	}
	return nil
}

func RawSettings(t Tags) (rate, channels int, layout string, err error) {
	rate, _ = strconv.Atoi(t.First("DSD_RATE"))
	channels, _ = strconv.Atoi(t.First("DSD_CHANNELS"))
	layout = t.First("DSD_LAYOUT")
	switch rate {
	case 2822400, 5644800, 11289600, 22579200:
	default:
		err = errors.New("请在文件页选择裸 DSD 采样率")
	}
	if channels != 1 && channels != 2 || layout != "MSB" && layout != "LSB" {
		err = errors.New("请在文件页指定裸 DSD 的声道和位序")
	}
	return
}
