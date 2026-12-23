package organize

import (
	"errors"
	"meikotag/internal/lazyregexp"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"strings"
)

type SplitOptions struct {
	Credit, Version, Disc, Keep bool
	CreditField, VersionField   string
}

var guestSuffix = lazyregexp.New(`(?i)^(.+?)(?:\s*[（(\[]|\s+)(?:feat(?:uring)?|ft)\.?\s+([^()（）\[\]]+?)[）)\]]?$`)
var discSuffix = lazyregexp.New(`(?i)^(.+?)(?:\s*[-–—（(\[【._]+\s*|\s+)(?:cd|disc|disk|碟)\s*[-#.:：]?\s*0*([1-9][0-9]{0,2})\s*[）)\]】]?\s*$`)

func (o SplitOptions) Check() error {
	if !o.Credit && !o.Version && !o.Disc {
		return errors.New("请至少选择一种拆分操作")
	}
	seen := map[string]bool{"ARTIST": true, "TITLE": true, "ALBUM": true, "DISCNUMBER": true}
	for _, x := range []struct {
		enabled bool
		field   string
	}{{o.Credit, o.CreditField}, {o.Version, o.VersionField}} {
		if !x.enabled {
			continue
		}
		if err := validField(x.field, false); err != nil {
			return err
		}
		if seen[x.field] {
			return errors.New("目标列不能与原列或其他目标重复")
		}
		seen[x.field] = true
	}
	return nil
}

func (o SplitOptions) Propose(t media.Tags) (media.Patch, string, error) {
	p := media.Patch{Tags: media.Tags{}}
	var skipped []string
	move := func(from, to, base, value string) {
		base, value = strings.TrimSpace(base), strings.TrimSpace(value)
		if base == "" || value == "" || len(t[from]) != 1 {
			return
		}
		if len(t[to]) > 0 || len(p.Tags[to]) > 0 {
			skipped = append(skipped, to)
			return
		}
		p.Tags[to] = []string{value}
		if !o.Keep {
			p.Tags[from] = []string{base}
		}
	}
	title := t.First("TITLE")
	if o.Version {
		if base := match.VersionBase(title); base != title {
			part := strings.Trim(title[len(base):], " _.–—-()（）【】[]")
			move("TITLE", o.VersionField, base, part)
			if o.Keep || len(p.Tags["TITLE"]) > 0 {
				title = base
			}
		}
	}
	if o.Credit {
		if m := guestSuffix.FindStringSubmatch(t.First("ARTIST")); m != nil {
			move("ARTIST", o.CreditField, m[1], m[2])
		} else if m := guestSuffix.FindStringSubmatch(title); m != nil {
			move("TITLE", o.CreditField, m[1], m[2])
		}
	}
	if o.Disc {
		if m := discSuffix.FindStringSubmatch(strings.TrimSpace(t.First("ALBUM"))); m != nil {
			move("ALBUM", "DISCNUMBER", m[1], m[2])
		}
	}
	note := ""
	if len(skipped) > 0 {
		note = "已保留已有字段 " + strings.Join(skipped, "、")
	}
	if p.Empty() && note == "" {
		note = "未发现可拆分的后缀"
	}
	return p, note, p.Validate()
}
