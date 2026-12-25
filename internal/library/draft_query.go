package library

import (
	"context"
	"database/sql"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"meikotag/internal/media"
)

// Use the same visibility snapshot as the sidebar totals, including
// drafts the editor has not yet flushed to the journal.
func hiddenDrafts(ctx context.Context, tx *sql.Tx, reveal int64, ids []int64) (map[int64]bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT track_id FROM rhythm_hidden WHERE track_id<>? AND track_id IN "+draftIDSet(ids), reveal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hidden map[int64]bool
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if hidden == nil {
			hidden = make(map[int64]bool)
		}
		hidden[id] = true
	}
	return hidden, rows.Err()
}

// Overlay only the IDs whose membership might change. Keep saved rows on
// the existing FTS / partial indexes and never write drafts to those indexes.
type draftMembership struct {
	add, remove []int64
}

func (m *draftMembership) put(id int64, included bool) {
	if included {
		m.add = append(m.add, id)
	} else {
		m.remove = append(m.remove, id)
	}
}

func (m draftMembership) changed() bool { return len(m.add)+len(m.remove) != 0 }

func draftIDSet(ids []int64) string {
	if len(ids) <= 1024 {
		return idSet(ids)
	}
	// Built exclusively from integer IDs. Keep the argument layout of
	// paged reads unchanged even for a large table import.
	return "(SELECT value FROM json_each('" + idList(ids, '[', ']') + "'))"
}

func (m draftMembership) apply(base string) string {
	if len(m.remove) != 0 {
		base = "(" + base + " AND id NOT IN " + draftIDSet(m.remove) + ")"
	}
	if len(m.add) != 0 {
		base = "(" + base + " OR id IN " + draftIDSet(m.add) + ")"
	}
	return base
}

// A draft uses the same token boundaries and filename fallback as document.
// unicode61 removes diacritics from Latin letters, not from kana or Hangul.
func foldDraft(text string) string {
	for _, r := range text {
		if r > 127 && unicode.Is(unicode.Latin, r) {
			return strings.Map(func(c rune) rune {
				if c > 127 && unicode.Is(unicode.Latin, c) {
					for _, base := range norm.NFD.String(string(c)) {
						return base
					}
				}
				return c
			}, text)
		}
	}
	return text
}

type draftSearch struct{ words, plain []string }

func (s draftSearch) matches(t media.Summary) bool {
	if len(s.words) > 0 {
		text := " " + foldDraft(document(t)) + " "
		for _, word := range s.words {
			if !strings.Contains(text, word) {
				return false
			}
		}
	}
	if len(s.plain) > 0 {
		title := t.Title
		if title == "" {
			title = t.LibraryTitle
		}
		text := strings.ToLower(strings.Join([]string{title, t.Artist, t.Album, t.Path}, " "))
		for _, part := range s.plain {
			if !strings.Contains(text, part) {
				return false
			}
		}
	}
	return true
}

func (s *Store) draftMatches(ctx context.Context, q Query, views []*DraftView) (filter, search draftMembership, err error) {
	if len(views) == 0 {
		return
	}
	var test draftSearch
	for _, v := range strings.Fields(q.Text) {
		if w := terms(v); s.fts && w != "" {
			test.words = append(test.words, " "+foldDraft(w)+" ")
		} else {
			test.plain = append(test.plain, strings.ToLower(v))
		}
	}
	for _, v := range views {
		if err = ctx.Err(); err != nil {
			return
		}
		var delta int
		switch q.Filter {
		case "tags":
			delta = v.Delta.Missing
		case "cover":
			delta = v.Delta.Cover
		case "hasCover":
			delta = -v.Delta.Cover
		case "lyrics":
			delta = v.Delta.Lyrics
		case "hasLyrics":
			delta = -v.Delta.Lyrics
		case "missingTitle":
			delta = int(v.titleDelta)
		case "missingArtist":
			delta = int(v.artistDelta)
		case "missingAlbum":
			delta = int(v.albumDelta)
		}
		if delta != 0 {
			filter.put(v.Track.ID, delta > 0)
		}
		if v.Names && len(test.words)+len(test.plain) != 0 {
			search.put(v.Track.ID, test.matches(v.Track))
		}
	}
	return
}
