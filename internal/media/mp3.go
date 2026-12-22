package media

import (
	"errors"
	"fmt"
	"os"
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
	if l.r.Size >= 128 {
		tail, e := readAt(l.src, l.r.Size-128, 128)
		if e != nil {
			return e
		}
		if string(tail[:3]) == "TAG" || string(tail[96:104]) == "APETAGEX" {
			return errLayout
		}
	}
	if string(h[:3]) == "ID3" {
		n := syncSize(h[6:]) + 10
		if e = l.id3(0, n, 0, n); e != nil {
			return e
		}
		if l.tag.unsafe {
			return errLayout
		}
	}
	return nil
}
func fullMP3(r *Record) error {
	f, err := os.Open(r.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	r.Tags = make(Tags)
	r.HasCover = false
	r.HasLyrics = false
	l := layout{src: f, r: r, full: true}
	if err = l.mp3(); err != nil {
		return err
	}
	r.nativeMP3 = true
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
