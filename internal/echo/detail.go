package echo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

type Detail struct {
	Ref                 Ref
	Name                string
	Tags                media.Tags
	Lyrics              media.Tags
	Document            string
	Liked               bool
	Playlists, Personal []string
	Watch               bool
	Game, CoverPath     string
	Warning             string
	Loudness            string
}

func (c *Catalog) Details(ctx context.Context, ref Ref) (Detail, error) {
	d := Detail{Ref: ref, Name: c.Name, Tags: media.Tags{}, Lyrics: media.Tags{}}
	if err := c.Check(ctx, ref); err != nil {
		d.Warning = err.Error()
	}
	if c.GPUI && c.tables["local_track_loudness"] && c.columns["tagged_integrated_lufs"] {
		var value float64
		if c.db.QueryRowContext(ctx, "SELECT coalesce(l.integrated_lufs,t.tagged_integrated_lufs) FROM tracks t LEFT JOIN local_track_loudness l ON l.track_id=t.id WHERE t.id=? AND t.path=?", ref.ID, ref.RawPath).Scan(&value) == nil {
			d.Loudness = fmt.Sprintf("%.1f LUFS", value)
		}
	} else if !c.GPUI && c.tables["replay_gain_measurements"] {
		var value float64
		if c.db.QueryRowContext(ctx, "SELECT coalesce(l.integrated_lufs,t.replay_gain_integrated_lufs) FROM tracks t LEFT JOIN replay_gain_measurements l ON l.track_id=t.id AND l.version=3 WHERE t.id=? AND t.path=?", ref.ID, ref.RawPath).Scan(&value) == nil {
			d.Loudness = fmt.Sprintf("%.1f LUFS", value)
		}
	}
	var columns, keys []string
	for _, m := range [][2]string{{"title", "TITLE"}, {"artist", "ARTIST"}, {"album", "ALBUM"}, {"album_artist", "ALBUMARTIST"}, {"genre", "GENRE"}, {"composer", "COMPOSER"}, {"conductor", "CONDUCTOR"}, {"year", "DATE"}, {"track_no", "TRACKNUMBER"}, {"disc_no", "DISCNUMBER"}, {"bpm", "BPM"}, {"scan_game", "game"}, {"scan_game_cover", "art"}, {"artist_credits", "artists"}, {"album_artist_credits", "albumArtists"}, {"disc_total", "DISCTOTAL"}, {"performer", "PERFORMER"}} {
		if c.columns[m[0]] {
			columns = append(columns, "coalesce(CAST("+m[0]+" AS TEXT),'')")
			keys = append(keys, m[1])
		}
	}
	values := make([]string, len(keys))
	args := make([]any, len(keys))
	for i := range args {
		args[i] = &values[i]
	}
	if e := c.db.QueryRowContext(ctx, "SELECT "+strings.Join(columns, ",")+" FROM tracks WHERE id=? AND path=?", ref.ID, ref.RawPath).Scan(args...); e != nil {
		return d, e
	}
	for i, k := range keys {
		v := values[i]
		if v == "" {
			continue
		}
		switch k {
		case "game":
			d.Game = v
			continue
		case "art":
			d.CoverPath = Canonical(v)
			continue
		case "artists", "albumArtists":
			key := "ARTIST"
			if k == "albumArtists" {
				key = "ALBUMARTIST"
			}
			parseCredits(d.Tags, key, v)
			continue
		}
		if (k == "DATE" || k == "TRACKNUMBER" || k == "DISCNUMBER" || k == "BPM" || k == "DISCTOTAL") && (v == "0" || v == "0.0") {
			continue
		}
		if k == "BPM" {
			if n, e := strconv.ParseFloat(v, 64); e == nil {
				v = strconv.FormatFloat(n, 'f', -1, 64)
			}
		}
		d.Tags[k] = []string{v}
	}
	names := func(q string) []string {
		rows, e := c.db.QueryContext(ctx, q, ref.ID)
		if e != nil {
			return nil
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil {
				out = append(out, v)
			}
		}
		return out
	}
	if c.GPUI {
		if c.tables["local_track_release_tags"] {
			var release, group, compilation string
			if err := c.db.QueryRowContext(ctx, `SELECT coalesce(release_id,''),coalesce(release_group_id,''),coalesce(CAST(compilation AS TEXT),'') FROM local_track_release_tags WHERE track_id=?`, ref.ID).Scan(&release, &group, &compilation); err == nil {
				if release != "" {
					d.Tags["MUSICBRAINZ_ALBUMID"] = []string{release}
				}
				if group != "" {
					d.Tags["MUSICBRAINZ_RELEASEGROUPID"] = []string{group}
				}
				if compilation == "0" || compilation == "1" {
					d.Tags["COMPILATION"] = []string{compilation}
				}
			}
		}
		d.Playlists = names("SELECT DISTINCT p.title FROM playlist_tracks x JOIN playlists p ON p.id=x.playlist_id WHERE x.track_id=? AND p.archived_at IS NULL LIMIT 80")
		d.Personal = names("SELECT p.name FROM local_personal_tag_items x JOIN local_personal_tags p ON p.id=x.tag_id WHERE x.kind='track' AND x.target_id=? LIMIT 80")
		_ = c.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM liked_tracks WHERE track_id=?)", ref.ID).Scan(&d.Liked)
		_ = c.db.QueryRowContext(ctx, `SELECT watch_enabled FROM catalog_folders
			WHERE substr(replace(?1,'\','/'),1,length(rtrim(path,'/\'))+1)
				= (replace(rtrim(path,'/\'),'\','/') || '/') COLLATE NOCASE
			ORDER BY length(path) DESC LIMIT 1`, ref.RawPath).Scan(&d.Watch)
		var lines, text, override string
		var offset int64
		if c.tables["original_imported_lyrics"] {
			err := c.db.QueryRowContext(ctx, `SELECT coalesce(lines_json,''),coalesce(plain_lyrics,''),coalesce(offset_ms,0),coalesce(override_json,'') FROM original_imported_lyrics WHERE track_id=?`, ref.ID).Scan(&lines, &text, &offset, &override)
			if err != nil {
				_ = c.db.QueryRowContext(ctx, "SELECT coalesce(lines_json,''),coalesce(plain_lyrics,'') FROM original_imported_lyrics WHERE track_id=?", ref.ID).Scan(&lines, &text)
			}
		}
		local, delay, ok := overrideFor(c.Path, ref.RawPath)
		if ok {
			override = local
		}
		if override != "" {
			lines = overrideLines([]byte(override))
			offset = 0
			text = ""
		}
		d.loadLines(lines, offset+delay)
		if len(d.Lyrics) == 0 && text != "" {
			if v, e := lyrics.Shift(text, -offset-delay); e == nil && offset+delay != 0 {
				text = v
			}
			d.Lyrics["LYRICS"] = []string{text}
		}
	} else {
		if c.tables["covers"] && c.columns["cover_id"] {
			var raw string
			if err := c.db.QueryRowContext(ctx, `SELECT coalesce(nullif(c.cover_original,''),nullif(c.original_ref,''),nullif(c.cover_large,''),c.large_path,'') FROM covers c JOIN tracks t ON t.cover_id=c.id WHERE t.id=?`, ref.ID).Scan(&raw); err == nil {
				d.CoverPath = Canonical(raw)
			}
		}
		d.Playlists = names("SELECT DISTINCT p.name FROM playlist_items x JOIN playlists p ON p.id=x.playlist_id WHERE x.media_id=? AND x.media_type='track' LIMIT 80")
		d.Personal = names("SELECT p.name FROM personal_tag_items x JOIN personal_tags p ON p.id=x.tag_id WHERE x.kind='track' AND x.target_id=? LIMIT 80")
		var synced, plain, lines string
		var offset int64
		_ = c.db.QueryRowContext(ctx, "SELECT coalesce(synced_lyrics,''),coalesce(plain_lyrics,''),coalesce(lines_json,''),coalesce(offset_ms,0) FROM lyrics_cache WHERE track_id=? ORDER BY updated_at DESC LIMIT 1", ref.ID).Scan(&synced, &plain, &lines, &offset)
		d.loadLines(lines, offset)
		if synced != "" {
			if v, e := lyrics.Shift(synced, -offset); e == nil && offset != 0 {
				synced = v
			}
			d.Lyrics["LYRICS"] = []string{synced}
		} else if len(d.Lyrics) == 0 && plain != "" {
			d.Lyrics["LYRICS"] = []string{plain}
		}
	}
	if !filepath.IsAbs(d.CoverPath) || strings.ContainsRune(d.CoverPath, 0) {
		d.CoverPath = ""
	}
	return d, nil
}

// ECHO stores credits as either plain strings or {name,id} entries. Keep
// separate artists separate, including names which contain a slash.
func parseCredits(tags media.Tags, key, raw string) {
	var credits []json.RawMessage
	if len(raw) > media.MaxText || json.Unmarshal([]byte(raw), &credits) != nil || len(credits) == 0 || len(credits) > 256 {
		return
	}
	var names, ids []string
	for _, v := range credits {
		var entry struct{ Name, ID string }
		if json.Unmarshal(v, &entry.Name) != nil && json.Unmarshal(v, &entry) != nil {
			return
		}
		if strings.TrimSpace(entry.Name) == "" {
			return
		}
		names = append(names, entry.Name)
		if len(entry.ID) == 36 {
			ids = append(ids, entry.ID)
		}
	}
	tags[key] = names
	if len(ids) == len(names) {
		tags["MUSICBRAINZ_"+key+"ID"] = ids
	}
}

func (d *Detail) loadLines(lines string, offset int64) {
	d.Document = lyrics.CacheDocument([]byte(lines), offset)
	tracks, err := lyrics.EchoTracks(d.Document)
	if err == nil {
		d.Lyrics = tracks
	}
	if len(tracks) == 0 {
		d.Document = ""
	}
}
func overrideLines(b []byte) string {
	var payload struct {
		Imported, Network json.RawMessage
		NetworkFrom       struct{ Lines json.RawMessage }
	}
	if err := json.Unmarshal(b, &payload); err == nil {
		for _, r := range []json.RawMessage{payload.Imported, payload.Network, payload.NetworkFrom.Lines} {
			if len(r) > 0 {
				return string(r)
			}
		}
	}
	return ""
}
func overrideFor(db, path string) (string, int64, bool) {
	dir := strings.TrimSuffix(db, filepath.Ext(db)) + ".lyrics-overrides"
	var offset int64
	aliases := []string{path}
	if plain := Canonical(path); plain != path {
		aliases = append(aliases, plain)
	} else if strings.HasPrefix(path, `\\`) {
		aliases = []string{`\\?\UNC\` + path[2:], path}
	} else if len(path) >= 3 && path[1] == ':' {
		aliases = []string{`\\?\` + path, path}
	}
	for _, alias := range aliases {
		id := fmt.Sprintf("%x", sha256.Sum256([]byte("file\x00"+alias)))
		base := filepath.Join(dir, id)
		if f, e := os.Open(base + ".offset"); e == nil {
			raw, _ := io.ReadAll(io.LimitReader(f, 32))
			f.Close()
			if n, e := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 32); e == nil {
				offset = max(-10000, min(10000, n))
			}
		}
		f, e := os.Open(base + ".json")
		if e != nil {
			continue
		}
		b, e := io.ReadAll(io.LimitReader(f, lyrics.MaxBytes+1))
		f.Close()
		if e == nil && len(b) <= lyrics.MaxBytes && json.Valid(b) {
			return string(b), offset, true
		}
	}
	return "", offset, false
}

// ECHO Tag Table v2 uses an escaped full-width semicolon for lists.
var escapeMulti = strings.NewReplacer(`\`, `\\`, "；", `\；`)

func Join(values []string) string {
	vs := make([]string, len(values))
	for i, v := range values {
		vs[i] = escapeMulti.Replace(v)
	}
	return strings.Join(vs, "；")
}
func Split(v string) []string {
	var out []string
	var b strings.Builder
	runes := []rune(v)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\\' && i+1 < len(runes) && (runes[i+1] == '\\' || runes[i+1] == '；') {
			i++
			b.WriteRune(runes[i])
			continue
		}
		if r == '；' {
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
			continue
		}
		b.WriteRune(r)
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}
