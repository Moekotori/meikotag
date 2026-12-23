package match

import (
	"iter"
	"strings"

	"meikotag/internal/lazyregexp"
)

// Discogs guideline 12. Track positions such as 3.1 / 3.2 or A3a / A3b
// describe parts of one physical track. Only group adjacent, distinct
// subdivisions of the same position. Never merge normal positions or
// cross an index/heading boundary.
var discogsPart = lazyregexp.New(`^((?:[A-Za-z]*[0-9]+-)?[A-Za-z]*[0-9]+)(?:\.[0-9]+|\.?[a-zA-Z])$`)

func partBase(pos string) string {
	if m := discogsPart.FindStringSubmatch(pos); m != nil {
		return m[1]
	}
	return ""
}

type discogsRow struct {
	parent          *discogsTrack
	parts           []discogsTrack
	position        string
	movement, total int
}

func (r discogsRelease) rows() iter.Seq[discogsRow] {
	return func(yield func(discogsRow) bool) {
		emit := func(list []discogsTrack, parent *discogsTrack) bool {
			indexed := parent != nil && parent.Type == "index" && parent.Title != ""
			single := parent != nil && parent.Position != "" && parent.Type == "track"
			if indexed || single {
				for _, p := range list {
					if p.Title == "" || p.Type == "heading" || len(p.Sub) != 0 {
						indexed, single = false, false
						break
					}
					if p.Position != "" {
						single = false
					}
				}
			}
			// A numbered track can list several unnumbered sections.
			if single {
				return yield(discogsRow{parent: parent, parts: list, position: parent.Position})
			}
			for i := 0; i < len(list); {
				v := &list[i]
				if v.Type == "heading" || v.Title == "" || len(v.Sub) != 0 {
					i++
					continue
				}
				pos, end := v.Position, i+1
				base := partBase(pos)
				if base != "" {
					for end < len(list) {
						p := &list[end]
						if p.Type == "heading" || p.Title == "" || len(p.Sub) != 0 || p.Position == list[end-1].Position || partBase(p.Position) != base {
							break
						}
						end++
					}
					if end > i+1 {
						pos = base
					}
				}
				row := discogsRow{parent: parent, parts: list[i:end], position: pos}
				if indexed && end == i+1 {
					row.movement, row.total = i+1, len(list)
				}
				if !yield(row) {
					return false
				}
				i = end
			}
			return true
		}
		start := 0
		for i := range r.Tracklist {
			p := &r.Tracklist[i]
			if len(p.Sub) == 0 {
				continue
			}
			if !emit(r.Tracklist[start:i], nil) {
				return
			}
			if p.Type != "heading" && !emit(p.Sub, p) {
				return
			}
			start = i + 1
		}
		emit(r.Tracklist[start:], nil)
	}
}

func (r discogsRow) titleTime() (string, int64) {
	if len(r.parts) == 1 {
		return r.parts[0].Title, discogsTime(r.parts[0].Duration)
	}
	whole := r.parent != nil && len(r.parts) == len(r.parent.Sub) && r.parent.Title != ""
	if whole {
		if ms := discogsTime(r.parent.Duration); ms > 0 {
			return r.parent.Title, ms
		}
	}
	titles := make([]string, 0, len(r.parts))
	var ms int64
	complete := true
	for _, p := range r.parts {
		n := discogsTime(p.Duration)
		complete = complete && n > 0
		ms += n
		titles = append(titles, p.Title)
	}
	if !complete {
		ms = 0
	}
	if whole {
		return r.parent.Title, ms
	}
	return strings.Join(titles, " / "), ms
}
