package media

import (
	"errors"
	"os"
)

// 3GPP extensions are also used by phone videos. Follow actual boxes rather
// than searching compressed data for fourccs. Reject fragmented media and
// any ambiguous track layouts before handing the file to the MP4 tag writer.
func checkMobileAudio(r *Record) error {
	f, e := os.Open(r.Path)
	if e != nil {
		return e
	}
	defer f.Close()
	w := borrowWindow(f)
	defer w.release()
	start, end := int64(0), r.Size
	for _, want := range []string{"moov", "trak", "mdia", "hdlr"} {
		var a, b int64
		for count := 0; start < end; count++ {
			if count >= 8192 || end-start < 8 {
				return errLayout
			}
			var h [8]byte
			if _, e = w.ReadAt(h[:], start); e != nil {
				return e
			}
			key := string(h[4:])
			n, header := int64(be.Uint32(h[:])), int64(8)
			switch n {
			case 0:
				n = end - start
			case 1:
				if end-start < 16 {
					return errLayout
				}
				if _, e = w.ReadAt(h[:], start+8); e != nil {
					return e
				}
				n, header = int64(be.Uint64(h[:])), 16
			}
			if n < header || n > end-start || key == "moof" || key == "mvex" {
				return errLayout
			}
			if key == want {
				if b != 0 {
					return errors.New("仅支持单音轨的 3GPP 录音")
				}
				a, b = start+header, start+n
			}
			start += n
		}
		if b == 0 {
			return errLayout
		}
		start, end = a, b
	}
	if end-start < 12 {
		return errLayout
	}
	handler, e := readAt(w, start+8, 4)
	if e != nil || string(handler) != "soun" {
		return errors.New("此 3GPP 文件不是单音轨录音")
	}
	return nil
}
