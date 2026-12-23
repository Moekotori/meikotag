package media

import (
	"strings"
	"time"
)

func (t *idTag) finishFields(r *Record) {
	r.id3Version = t.version
	r.Tags.unpackNumbers()
	if t.year != "" {
		date := t.year
		if len(date) == 4 && len(t.dayMonth) == 4 {
			text := date + "-" + t.dayMonth[2:] + "-" + t.dayMonth[:2]
			if _, e := time.Parse("2006-01-02", text); e == nil {
				date = text
				if len(t.clock) == 4 {
					text = date + "T" + t.clock[:2] + ":" + t.clock[2:]
					if _, e := time.Parse("2006-01-02T15:04", text); e == nil {
						date = text
					}
				}
			}
		}
		r.Tags.addDistinct("DATE", date)
	}
}

func writeV23Date(s string, enc byte, push func(string, []byte)) bool {
	part, clock, _ := strings.Cut(s, "T")
	if len(s) != 10 && len(s) != 16 {
		return false
	}
	if _, e := time.Parse("2006-01-02", part); e != nil {
		return false
	}
	if clock != "" {
		if _, e := time.Parse("15:04", clock); e != nil {
			return false
		}
	}
	put := func(id, v string) { push(id, append([]byte{enc}, encodeText(enc, v, false)...)) }
	put("TYER", part[:4])
	put("TDAT", part[8:10]+part[5:7])
	if clock != "" {
		put("TIME", clock[:2]+clock[3:])
	}
	return true
}
