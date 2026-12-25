package media

import (
	"errors"
	"maps"
	"slices"
	"strings"
)

func vorbisComments(format string) bool {
	switch format {
	case "FLAC", "OGA", "OGG", "OPUS", "VORBIS", "SPX", "SPEEX":
		return true
	}
	return false
}

var commentAliases = [...]struct{ alias, name string }{
	{"TOTALTRACKS", "TRACKTOTAL"}, {"TOTALDISCS", "DISCTOTAL"}, {"ALBUM ARTIST", "ALBUMARTIST"},
}

func commentName(k string) string {
	if k == "ALBUM ARTIST" {
		return "ALBUMARTIST"
	}
	return totalName(k)
}

// Parse only a final explicit role. A person without one stays in PERFORMER.
func contributor(v string) (string, string) {
	if strings.HasSuffix(v, ")") {
		if i := strings.LastIndex(v, " ("); i > 0 {
			role := strings.TrimSpace(v[i+2 : len(v)-1])
			if role != "" && !strings.ContainsAny(role, "()\t\r\n=\x00") && len(role) < 230 {
				return "PERFORMER:" + strings.ToUpper(role), v[:i]
			}
		}
	}
	return "PERFORMER", v
}

func (t Tags) unpackPerformers() {
	vs := t["PERFORMER"]
	for i, v := range vs {
		if k, _ := contributor(v); k != "PERFORMER" {
			plain := slices.Clone(vs[:i])
			for _, entry := range vs[i:] {
				name, val := contributor(entry)
				if name == "PERFORMER" {
					plain = append(plain, val)
				} else {
					t.addDistinct(name, val)
				}
			}
			if len(plain) == 0 {
				delete(t, "PERFORMER")
			} else {
				t["PERFORMER"] = plain
			}
			break
		}
	}
}

func (t Tags) unpackComments() {
	for _, pair := range commentAliases {
		if vs, ok := t[pair.alias]; ok {
			for _, s := range vs {
				t.addDistinct(pair.name, s)
			}
			delete(t, pair.alias)
		}
	}
	t.unpackNumbers()
	t.unpackPerformers()
}

func isPerformer(k string) bool { return k == "PERFORMER" || strings.HasPrefix(k, "PERFORMER:") }

// Rewrite the complete *physical* entry only when one of its logical
// values was touched. Other edits preserve legacy spelling and inline totals.
func commentPerformerEdits(old, changes Tags, raw []string) (Tags, error) {
	for k := range changes {
		if isPerformer(k) {
			return commentEdits(old, changes, false, raw)
		}
	}
	return changes, nil
}

func commentEdits(old, changes Tags, generic bool, raw []string) (Tags, error) {
	var out Tags
	mutable := func() Tags {
		if out == nil {
			out = maps.Clone(changes)
		}
		return out
	}
	for _, f := range numberFields {
		_, num := changes[f.n]
		_, total := changes[f.total]
		if !num && !total {
			continue
		}
		for _, key := range []string{f.n, f.total} {
			if _, changed := changes[key]; !changed && len(old[key]) > 0 {
				if len(old[key]) > 1 {
					return nil, errors.New("原有编号或总数存在冲突，请先选择保留值")
				}
				mutable()[key] = old[key]
			}
		}
	}
	if generic {
		for _, pair := range commentAliases {
			if _, ok := changes[pair.name]; ok {
				mutable()[pair.alias] = nil
			}
		}
	}
	for k := range changes {
		if !isPerformer(k) {
			continue
		}
		var list []string
		pending := Tags{}
		for name, values := range changes {
			if isPerformer(name) {
				pending[name] = values
				if name != "PERFORMER" {
					mutable()[name] = nil
				}
			}
		}
		// Old PERFORMER:ROLE keys remain untouched unless explicitly
		// edited. For raw "(Role)" entries keep the other names, order
		// and casing; emit each edited role once in its original slot.
		for _, v := range raw {
			name, person := contributor(v)
			if _, edited := changes[name]; !edited {
				list = append(list, v)
				continue
			}
			for _, next := range pending[name] {
				list = append(list, next+v[len(person):])
			}
			delete(pending, name)
		}
		for _, name := range slices.Sorted(maps.Keys(pending)) {
			suffix := ""
			if name != "PERFORMER" {
				suffix = " (" + strings.ToLower(strings.TrimPrefix(name, "PERFORMER:")) + ")"
			}
			for _, v := range pending[name] {
				list = append(list, v+suffix)
			}
		}
		// A record constructed by an adapter may only carry the logical
		// PERFORMER names. Preserve those when a new instrument is added.
		if _, edited := changes["PERFORMER"]; !edited && len(raw) == 0 {
			list = append(slices.Clone(old["PERFORMER"]), list...)
		}
		mutable()["PERFORMER"] = list
		break
	}
	if out == nil {
		return changes, nil
	}
	return out, nil
}
