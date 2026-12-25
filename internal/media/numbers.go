package media

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// The UI and all projections expose independent number and total fields.
// Only the serializer joins them. Unknown and contradictory values are kept
// visible until the user resolves them.
func totalName(k string) string {
	switch k {
	case "TOTALTRACKS":
		return "TRACKTOTAL"
	case "TOTALDISCS":
		return "DISCTOTAL"
	}
	return k
}

func (t Tags) addDistinct(k, v string) {
	if v != "" && !slices.Contains(t[k], v) {
		t[k] = append(t[k], v)
	}
}

func (t Tags) ConflictingValue(k string) bool {
	switch k {
	case "RATING", "ACOUSTID_ID", "ORIGINALDATE", "RELEASESTATUS", "TRACKTOTAL", "DISCTOTAL", "TRACKNUMBER", "DISCNUMBER", "COMPILATION", "RELEASECOUNTRY", "DISCOGS_RELEASE_ID", "MOVEMENT", "MOVEMENTNUMBER", "MOVEMENTTOTAL", "SHOWMOVEMENT":
		return len(t[k]) > 1
	}
	return t.ConflictingID(k)
}

// ConflictingMetadata covers fields with one logical value, including
// cases where aliases from different tagging applications disagree.
func (t Tags) ConflictingMetadata() bool {
	return t.ConflictingValue("RATING") || t.ConflictingValue("ACOUSTID_ID") || t.ConflictingValue("ORIGINALDATE") || t.ConflictingValue("RELEASESTATUS") || t.HasIDConflict() || t.ConflictingValue("TRACKNUMBER") || t.ConflictingValue("TRACKTOTAL") ||
		t.ConflictingValue("DISCNUMBER") || t.ConflictingValue("DISCTOTAL") ||
		t.ConflictingValue("COMPILATION") || t.ConflictingValue("RELEASECOUNTRY") ||
		t.ConflictingValue("MOVEMENT") || t.ConflictingValue("MOVEMENTNUMBER") || t.ConflictingValue("MOVEMENTTOTAL") || t.ConflictingValue("SHOWMOVEMENT")
}

var numberFields = [...]struct{ n, total string }{{"TRACKNUMBER", "TRACKTOTAL"}, {"DISCNUMBER", "DISCTOTAL"}, {"MOVEMENTNUMBER", "MOVEMENTTOTAL"}}

func splitOrdinal(s string) (string, string, bool) {
	n, d, ok := strings.Cut(s, "/")
	if !ok || len(n) > 9 || len(d) > 9 {
		return "", "", false
	}
	if _, e := strconv.ParseUint(n, 10, 32); e != nil {
		return "", "", false
	}
	if _, e := strconv.ParseUint(d, 10, 32); e != nil {
		return "", "", false
	}
	return n, d, true
}

func (t Tags) unpackNumbers() {
	for _, f := range numberFields {
		if len(t[f.n]) != 1 {
			continue
		}
		if n, total, ok := splitOrdinal(t.First(f.n)); ok {
			t[f.n] = []string{n}
			t.addDistinct(f.total, total)
		}
	}
}

// Copy only the small edit map, never the record, for legacy "3/12" input.
func normalizeNumberEdits(p Patch) (Patch, error) {
	for _, f := range numberFields {
		if n, total, ok := splitOrdinal(p.Tags.First(f.n)); ok {
			if v, set := p.Tags[f.total]; set && (len(v) != 1 || v[0] != total) || len(p.Tags[f.n]) != 1 {
				return p, errors.New("编号与总数冲突，请核对音轨号、碟号和乐章号")
			}
			p.Tags = maps.Clone(p.Tags)
			p.Tags[f.n] = []string{n}
			p.Tags[f.total] = []string{total}
		}
	}
	return p, nil
}

// MP4 trkn/disk are numeric pairs. Validate the exact range the current
// TagLib backend reads back as positive integers and verify canonical values.
// Do not strip padding from text-based ID3 fields or unrelated edits.
func normalizeMP4Numbers(old Tags, p Patch) (Patch, error) {
	copied := false
	for _, f := range numberFields {
		n, nSet := p.Tags[f.n]
		_, tSet := p.Tags[f.total]
		if !nSet && !tSet {
			continue
		}
		if !nSet {
			n = old[f.n]
		}
		if len(n) == 0 && f.n != "MOVEMENTNUMBER" {
			continue // isolated disc/track total remains a text field
		}
		for _, k := range []string{f.n, f.total} {
			values, edited := p.Tags[k]
			if !edited {
				if f.n == "MOVEMENTNUMBER" {
					continue
				}
				values = old[k]
			}
			if len(values) == 0 {
				continue
			}
			v, err := strconv.ParseUint(values[0], 10, 15)
			if err != nil || len(values) != 1 || k == f.total && v == 0 {
				return p, errors.New("MP4 编号和总数需为单个不超过 32767 的整数，总数至少为 1")
			}
			if canonical := strconv.FormatUint(v, 10); canonical != values[0] {
				if !copied {
					p.Tags = maps.Clone(p.Tags)
					copied = true
				}
				p.Tags[k] = []string{canonical}
			}
		}
	}
	return p, nil
}

// MP4 removes obsolete freeform totals by key. Native ID3 uses nil values
// to drop the previous TXXX frame while rebuilding TRCK, TPOS or MVIN.
func packedNumbers(old, changes Tags, mp4 bool) (Tags, error) {
	copied := false
	for _, f := range numberFields {
		if mp4 && f.n == "MOVEMENTNUMBER" {
			continue
		} // separate ©mvi and ©mvc atoms
		n, nSet := changes[f.n]
		total, tSet := changes[f.total]
		if !nSet && !tSet {
			continue
		}
		if !nSet {
			n = old[f.n]
		}
		if !tSet {
			total = old[f.total]
		}
		if len(n) > 1 || len(total) > 1 {
			return nil, errors.New("编号或总数存在多个值，请先在扩展页选择保留值")
		}
		if len(n) == 0 || len(total) == 0 {
			if !nSet || !tSet {
				// Removing either part must not delete the untouched half.
				if !copied {
					changes = maps.Clone(changes)
					copied = true
				}
				changes[f.n], changes[f.total] = n, total
			}
			continue
		}
		joined := n[0] + "/" + total[0]
		if _, _, ok := splitOrdinal(joined); !ok {
			return nil, errors.New("音轨号、碟号、乐章号和总数应为数字")
		}
		if !copied {
			changes = maps.Clone(changes)
			copied = true
		}
		changes[f.n], changes[f.total] = []string{joined}, nil
	}
	return changes, nil
}
