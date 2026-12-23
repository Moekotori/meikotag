package media

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

func (l *layout) mp3() error {
	l.kind = "ADTS" // both place ID3 before the first audio byte
	h, e := readAt(l.src, 0, 10)
	if e != nil {
		return e
	}
	if err := checkMPEGHeader(h); err != nil {
		return err
	}
	var tail []byte
	if l.r.Size >= 128 {
		tail, e = readAt(l.src, l.r.Size-128, 128)
		if e != nil {
			return e
		}
	}
	var start int64
	if string(h[:3]) == "ID3" {
		start = syncSize(h[6:]) + 10
		if start < 10 || start > l.r.Size || h[5] != 0 {
			return errLayout
		}
	}
	// A full open already has both tag boundaries. Validate the stream
	// before decoding the tag once, including on the fallback path.
	if l.r.fullRead {
		end := l.r.Size
		if tail != nil && string(tail[:3]) == "TAG" {
			end -= 128
		}
		w := borrowWindow(l.src)
		defer w.release()
		if err := mpegStream(w, l.r, start, end); err != nil {
			return err
		}
	}
	if tail != nil {
		if string(tail[96:104]) == "APETAGEX" {
			return errLayout
		}
		if string(tail[:3]) == "TAG" {
			if l.r.Size < 160 {
				return errLayout
			}
			n := min(l.r.Size-128, int64(227))
			prefix, err := readAt(l.src, l.r.Size-128-n, n)
			if err != nil || n == 227 && string(prefix[:4]) == "TAG+" {
				return errLayout
			}
			before := prefix[len(prefix)-32:]
			if string(before[:8]) == "APETAGEX" || string(before[23:]) == "LYRICS200" || string(before[23:]) == "LYRICSEND" {
				return errLayout
			}
			l.v1 = tail
		}
	}
	if start > 0 {
		if e = l.id3(0, start, 0, start); e != nil {
			return e
		}
		if l.tag.unsafe {
			return errLayout
		}
	}
	if l.v1 != nil {
		if l.idEnd >= l.r.Size-128 {
			return errLayout
		}
		if !l.artOnly && !l.preparing {
			readV1(l.v1, l.r, true)
		}
	}
	return nil
}

var syltLine = regexp.MustCompile(`^\[(\d+):(\d{1,2})[.,:](\d{1,3})\](.*)$`)

func syltPayload(enc byte, desc, v string) ([]byte, error) {
	lang, name, _ := strings.Cut(desc, ":")
	if len(lang) != 3 {
		lang = "und"
	}
	b := append([]byte{enc}, lang...)
	b = append(b, 2, 1)
	b = append(b, encodeText(enc, name, true)...)
	for i, line := range strings.Split(v, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := syltLine.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if m == nil {
			return nil, fmt.Errorf("SYLT 第 %d 行需要 [分:秒.毫秒] 时间戳", i+1)
		}
		min, e := strconv.Atoi(m[1])
		sec, _ := strconv.Atoi(m[2])
		frac, _ := strconv.Atoi((m[3] + "00")[:3])
		if e != nil || min > 71582 || sec > 59 || min*60000+sec*1000+frac > 1<<32-1 {
			return nil, errors.New("SYLT 时间超出范围")
		}
		b = append(b, encodeText(enc, m[4], true)...)
		b = be.AppendUint32(b, uint32(min*60000+sec*1000+frac))
	}
	return b, nil
}
