package library

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"meikotag/internal/media"
)

// DraftView is an immutable list projection. It never retains lyric text,
// cover bytes or mutable tag slices. Delta is relative to the saved index.
type DraftView struct {
	Track media.Summary
	Delta Counts
	Names bool
	// A draft may fill one field and clear another without changing Delta.Missing.
	titleDelta, artistDelta, albumDelta int8
}

func missing(s media.Summary) bool {
	return s.Title == "" || s.Artist == "" || s.Album == ""
}

func difference(before, after bool) int {
	if before == after {
		return 0
	}
	if after {
		return 1
	}
	return -1
}

func ProjectDraft(t media.Summary, tags media.Tags, lyrics, cover bool) *DraftView {
	v := t
	if _, ok := tags["TITLE"]; ok {
		v.Title = tags.First("TITLE")
	}
	if values, ok := tags["ARTIST"]; ok {
		v.Artist = strings.Join(values, " / ")
	}
	if _, ok := tags["ALBUM"]; ok {
		v.Album = tags.First("ALBUM")
	}
	v.HasLyrics, v.HasCover = lyrics, cover
	return &DraftView{
		Track: v, Names: v.Title != t.Title || v.Artist != t.Artist || v.Album != t.Album,
		Delta:       Counts{Missing: difference(missing(t), missing(v)), Lyrics: difference(!t.HasLyrics, !lyrics), Cover: difference(!t.HasCover, !cover)},
		titleDelta:  int8(difference(t.Title == "", v.Title == "")),
		artistDelta: int8(difference(t.Artist == "", v.Artist == "")),
		albumDelta:  int8(difference(t.Album == "", v.Album == "")),
	}
}

// DraftViews restores only the list projection on the query worker. SQLite
// can read BLOB lengths without copying image contents into the process.
func (s *Store) DraftViews(ctx context.Context, ids []int64) (map[int64]*DraftView, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,t.path,t.size,t.modified,t.title,t.artist,t.album,t.format,t.lyrics,t.cover,t.echo_title,
		d.fields,CASE WHEN d.has_art=0 THEN t.cover ELSE (coalesce(length(d.art),0)>0 OR coalesce(length(g.pictures),0)>2) END
		FROM drafts d JOIN tracks t ON t.id=d.track_id LEFT JOIN draft_galleries g ON d.track_id=g.track_id
		WHERE d.track_id IN (SELECT value FROM json_each(?))`, idList(ids, '[', ']'))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]*DraftView, len(ids))
	for rows.Next() {
		var t media.Summary
		var raw []byte
		var cover bool
		if err := rows.Scan(&t.ID, &t.Path, &t.Size, &t.Modified, &t.Title, &t.Artist, &t.Album, &t.Format, &t.HasLyrics, &t.HasCover, &t.LibraryTitle, &raw, &cover); err != nil {
			return nil, err
		}
		var tags media.Tags
		if err := json.Unmarshal(raw, &tags); err != nil {
			// Keep this row discoverable by its saved fields. ReadDraft
			// still reports the damaged draft when opened or saved.
			out[t.ID] = &DraftView{Track: t}
			continue
		}
		lyrics := t.HasLyrics || tags.HasOriginal()
		if t.HasLyrics && !tags.HasOriginal() {
			for k := range tags {
				if media.IsOriginal(k) {
					// Removing one track can leave another original intact.
					// On a conflict retain the last verified index value.
					if original, e := media.TextFields(t); e == nil {
						for key := range tags {
							delete(original, key)
						}
						lyrics = original.HasOriginal()
					}
					break
				}
			}
		}
		out[t.ID] = ProjectDraft(t, tags, lyrics, cover)
	}
	return out, rows.Err()
}

// DraftText contains only the fields needed by filters and custom sorts.
// A bad draft affects just its own row. Cover and gallery BLOBs stay in SQLite.
type DraftText struct {
	Stamp media.Stamp
	Tags  media.Tags
	Err   error
}

func (s *Store) DraftTexts(ctx context.Context, ids []int64, details bool) (map[int64]DraftText, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > 1024 {
		return nil, fmt.Errorf("一次最多读取 1024 行草稿")
	}
	// Copy expected versions before opening the reader. Never take the
	// writer lock while another operation might be waiting for this cursor.
	s.write.Lock()
	var versions map[int64]int64
	if s.edits != nil {
		versions = make(map[int64]int64, len(ids))
		for _, id := range ids {
			versions[id] = s.edits[id]
		}
	}
	s.write.Unlock()
	rows, err := s.db.QueryContext(ctx, `SELECT track_id,size,modified,coalesce(v.version,1),
	 CASE WHEN ? THEN fields END FROM drafts d LEFT JOIN edit_versions v ON v.id=d.track_id
	 WHERE d.track_id IN (SELECT value FROM json_each(?))`, details, idList(ids, '[', ']'))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]DraftText, len(ids))
	for rows.Next() {
		var id, version int64
		var d DraftText
		var raw []byte
		if err := rows.Scan(&id, &d.Stamp.Size, &d.Stamp.Modified, &version, &raw); err != nil {
			return nil, err
		}
		if versions != nil && versions[id] != version {
			d.Err = ErrEditChanged
		} else if details {
			d.Err = json.Unmarshal(raw, &d.Tags)
			// Match the field cache: lyrics are projected as a presence flag.
			for k := range d.Tags {
				if media.IsLyrics(k) {
					delete(d.Tags, k)
				}
			}
		}
		out[id] = d
	}
	return out, rows.Err()
}
