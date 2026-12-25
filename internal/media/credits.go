package media

import "strings"

// CreditWarning is advisory. Credited names, legal names and aliases can
// intentionally differ. Never infer a new identity or discard a user's IDs.
func (t Tags) CreditWarning() string {
	for _, k := range []string{"ARTIST", "ALBUMARTIST"} {
		names, ids := t[k+"S"], t["MUSICBRAINZ_"+k+"ID"]
		if len(names) == 0 {
			continue
		}
		label := "艺人"
		if k == "ALBUMARTIST" {
			label = "专辑艺人"
		}
		if len(ids) > 0 && len(ids) != len(names) {
			return label + "姓名与 ID 数量不一致，请核对顺序"
		}
		rest := strings.ToLower(strings.Join(t[k], " "))
		for _, name := range names {
			_, after, found := strings.Cut(rest, strings.ToLower(strings.TrimSpace(name)))
			if !found {
				return label + "显示署名与独立姓名或顺序不同，可保留别名"
			}
			rest = after
		}
	}
	return ""
}

func (t Tags) CreditChange(changes Tags) string {
	for _, key := range []string{"ARTIST", "ALBUMARTIST"} {
		_, a := changes[key]
		_, b := changes[key+"S"]
		_, c := changes["MUSICBRAINZ_"+key+"ID"]
		if !a && !b && !c {
			continue
		}
		next := Tags{}
		for _, k := range []string{key, key + "S", "MUSICBRAINZ_" + key + "ID"} {
			if v, ok := changes[k]; ok {
				next[k] = v
			} else {
				next[k] = t[k]
			}
		}
		if warning := next.CreditWarning(); warning != "" {
			return warning
		}
		if (a || b) && !c && len(next["MUSICBRAINZ_"+key+"ID"]) != 0 {
			return "署名已修改，原有艺人 ID 未变，请核对身份与顺序"
		}
	}
	return ""
}
