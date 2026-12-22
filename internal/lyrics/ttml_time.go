package lyrics

import (
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
)

type ttmlClock struct{ fps, ticks, sub float64 }

func defaultTTMLClock() ttmlClock { return ttmlClock{30, 1, 1} }
func (t *ttmlClock) configure(root xml.StartElement) {
	if f := number(xmlValue(root, "frameRate")); f > 0 {
		t.fps = float64(f)
		if v := strings.Fields(xmlValue(root, "frameRateMultiplier")); len(v) == 2 && number(v[0]) > 0 && number(v[1]) > 0 {
			t.fps *= float64(number(v[0])) / float64(number(v[1]))
		}
		if sub := number(xmlValue(root, "subFrameRate")); sub > 0 {
			t.sub = float64(sub)
		}
		t.ticks = t.fps * t.sub
	}
	if v := number(xmlValue(root, "tickRate")); v > 0 {
		t.ticks = float64(v)
	}
}
func (t ttmlClock) parse(s string) int64 {
	s = strings.TrimSpace(s)
	if strings.Count(s, ":") == 3 {
		k := strings.LastIndexByte(s, ':')
		base := parseClock(s[:k])
		frame, sub, _ := strings.Cut(s[k+1:], ".")
		n, err := strconv.ParseUint(frame, 10, 32)
		if err != nil || base < 0 || float64(n) >= math.Ceil(t.fps) {
			return -1
		}
		var fraction float64
		if sub != "" {
			part, e := strconv.ParseUint(sub, 10, 32)
			if e != nil || float64(part) >= t.sub {
				return -1
			}
			fraction = float64(part) / t.sub
		}
		return base + int64(math.Round((float64(n)+fraction)*1000/t.fps))
	}
	unit := float64(0)
	switch {
	case strings.HasSuffix(s, "ms"):
		unit = 1
		s = strings.TrimSuffix(s, "ms")
	case strings.HasSuffix(s, "h"):
		unit = 3600000
		s = strings.TrimSuffix(s, "h")
	case strings.HasSuffix(s, "m"):
		unit = 60000
		s = strings.TrimSuffix(s, "m")
	case strings.HasSuffix(s, "f"):
		unit = 1000 / t.fps
		s = strings.TrimSuffix(s, "f")
	case strings.HasSuffix(s, "t"):
		unit = 1000 / t.ticks
		s = strings.TrimSuffix(s, "t")
	default:
		return parseClock(s)
	}
	v, e := strconv.ParseFloat(s, 64)
	if e != nil || !(v >= 0 && v*unit < 6e9) {
		return -1
	}
	return int64(math.Round(v * unit))
}

func shiftTTML(text string, delta int64) (string, error) {
	d := lyricXML(text)
	var b strings.Builder
	from := 0
	times := defaultTTMLClock()
	valid, changed := true, false
	for {
		pos := int(d.InputOffset())
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return text, err
		}
		el, ok := token.(xml.StartElement)
		if !ok || int(d.InputOffset()) <= pos {
			continue
		}
		if el.Name.Local == "tt" {
			times.configure(el)
		}
		if xmlValue(el, "begin", "end") == "" {
			continue
		}
		b.WriteString(text[from:pos])
		from = int(d.InputOffset())
		b.WriteString(ttmlTime.ReplaceAllStringFunc(text[pos:from], func(attr string) string {
			match := ttmlTime.FindStringSubmatchIndex(attr)
			ms := times.parse(attr[match[2]:match[3]])
			if ms < 0 {
				valid = false
				return attr
			}
			changed = true
			return attr[:match[2]] + SubtitleTime(ms+delta, true) + attr[match[3]:]
		}))
	}
	if !valid || !changed {
		return text, errors.New("时间格式不支持整体偏移，已保留原文")
	}
	b.WriteString(text[from:])
	return b.String(), nil
}
