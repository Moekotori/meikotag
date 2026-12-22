// Package echo reads ECHO catalogs without taking over the owner's writer
// connection. The GPUI and Community schemas have independent adapters.
package echo

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	_ "github.com/mattn/go-sqlite3"
	"meikotag/internal/media"
)

type Source struct{ Name, Path string }
type Scope struct{ Kind, Key, Name string }
type Catalog struct {
	Source
	db      *sql.DB
	GPUI    bool
	tables  map[string]bool
	columns map[string]bool
	schema  int
}
type Ref struct{ Source, ID, RawPath string }
type Item struct {
	Ref     Ref
	Summary media.Summary
}
type Stats struct{ Seen, Local, Remote, Cue, Hidden, Game, Unsupported int }

func fileJSON(path string, dst any) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	return e == nil && len(b) <= 65536 && json.Unmarshal(b, dst) == nil
}
func Discover() []Source {
	var result []Source
	found := map[string]bool{}
	add := func(label, path string) {
		if path == "" || !filepath.IsAbs(path) {
			return
		}
		key := strings.ToLower(filepath.Clean(path))
		if found[key] {
			return
		}
		if fi, e := os.Stat(path); e == nil && fi.Mode().IsRegular() {
			result = append(result, Source{label, path})
			found[key] = true
		}
	}
	add("ECHO · 指定曲库", os.Getenv("ECHO_GPUI_DB"))
	if root := os.Getenv("ECHO_GPUI_PROFILE_ROOT"); root != "" {
		add("ECHO · 开发配置", filepath.Join(root, "library.sqlite"))
	}
	local, _ := os.UserCacheDir()
	roaming, _ := os.UserConfigDir()
	if runtime.GOOS == "darwin" {
		local = roaming
	}
	if runtime.GOOS == "linux" {
		local = os.Getenv("XDG_DATA_HOME")
		if local == "" {
			home, _ := os.UserHomeDir()
			local = filepath.Join(home, ".local", "share")
		}
	}
	root := filepath.Join(local, "ECHO GPUI")
	var loc struct {
		Folder string
		Nonce  []byte
	}
	var alt string
	location := filepath.Join(root, "data-folder.json")
	if fileJSON(location, &loc) {
		var receipt struct{ Nonce []byte }
		if len(loc.Nonce) == 0 || len(loc.Nonce) == 16 && fileJSON(filepath.Join(loc.Folder, "migration-origin.json"), &receipt) && string(receipt.Nonce) == string(loc.Nonce) {
			alt = loc.Folder
		}
	} else {
		fileJSON(location, &alt)
	}
	if filepath.IsAbs(alt) {
		root = alt
	}
	var reg struct {
		Active    uint64
		Libraries []struct {
			ID           uint64
			Name, Folder string
		}
	}
	if fileJSON(filepath.Join(root, "library.local-libraries.json"), &reg) {
		for _, lib := range reg.Libraries {
			if !filepath.IsAbs(lib.Folder) {
				continue
			}
			f, e := os.Open(filepath.Join(lib.Folder, "library.profile-id"))
			if e != nil {
				continue
			}
			b, e := io.ReadAll(io.LimitReader(f, 9))
			f.Close()
			if e != nil || len(b) != 8 || binary.LittleEndian.Uint64(b) != lib.ID {
				continue
			}
			label := "ECHO · " + lib.Name
			if lib.ID == reg.Active {
				label += "（当前）"
			}
			add(label, filepath.Join(lib.Folder, "library.sqlite"))
		}
	}
	add("ECHO GPUI", filepath.Join(root, "library.sqlite"))
	for _, label := range []string{"ECHO Community", "ECHO Steam", "echo-steam", "ECHO Direct", "ECHO", "ECHO Microsoft Store Standard"} {
		add(label, filepath.Join(roaming, label, "echo-library.sqlite"))
	}
	return result
}

func Open(src Source) (*Catalog, error) {
	return openCatalog(src, "mode=ro&_query_only=1")
}

func openCatalog(src Source, options string) (*Catalog, error) {
	if !filepath.IsAbs(src.Path) {
		return nil, errors.New("请选择 ECHO 曲库文件")
	}
	path := filepath.ToSlash(src.Path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite3", u.String()+"?"+options+"&_busy_timeout=1800&_cache_size=-2048&_stmt_cache_size=20")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	c := &Catalog{Source: src, db: db, tables: map[string]bool{}, columns: map[string]bool{}}
	fail := func(e error) (*Catalog, error) { db.Close(); return nil, e }
	if err := db.QueryRow("PRAGMA schema_version").Scan(&c.schema); err != nil {
		return fail(err)
	}
	for _, s := range []struct {
		q   string
		set map[string]bool
	}{
		{"SELECT name FROM sqlite_schema WHERE type='table'", c.tables},
		{"SELECT name FROM pragma_table_info('tracks')", c.columns},
	} {
		rows, e := db.Query(s.q)
		if e != nil {
			return fail(e)
		}
		for rows.Next() {
			var name string
			if e = rows.Scan(&name); e != nil {
				rows.Close()
				return fail(e)
			}
			s.set[name] = true
		}
		if e = rows.Err(); e != nil {
			return fail(e)
		}
	}
	for _, k := range []string{"id", "path", "title", "artist", "album", "duration"} {
		if !c.columns[k] {
			return fail(errors.New("此文件不是可识别的 ECHO 曲库"))
		}
	}
	c.GPUI = c.columns["modified_ms"] && c.columns["file_size"]
	if !c.GPUI && (!c.columns["size_bytes"] || !c.columns["mtime_ms"]) {
		return fail(errors.New("曲库版本不受支持"))
	}
	if c.Name == "" {
		c.Name = "ECHO Community"
		if c.GPUI {
			c.Name = "ECHO GPUI"
		}
	}
	return c, nil
}
func (c *Catalog) CurrentSchema(ctx context.Context) bool {
	var schema int
	return c.db.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&schema) == nil && schema == c.schema
}
func (c *Catalog) Close() error { return c.db.Close() }
func (c *Catalog) Scopes(ctx context.Context) ([]Scope, error) {
	out := []Scope{{Kind: "all", Name: "全部本地音乐"}}
	if c.GPUI && c.tables["liked_tracks"] {
		out = append(out, Scope{Kind: "liked", Name: "我喜欢的音乐"})
	}
	read := func(kind, label, query string) error {
		rows, e := c.db.QueryContext(ctx, query)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var key, name string
			if e = rows.Scan(&key, &name); e != nil {
				return e
			}
			out = append(out, Scope{kind, key, label + " · " + name})
		}
		return rows.Err()
	}
	var cmds [][3]string
	if c.GPUI {
		if c.tables["playlists"] && c.tables["playlist_tracks"] {
			cmds = append(cmds, [3]string{"playlist", "歌单", "SELECT id,title FROM playlists WHERE archived_at IS NULL ORDER BY title"})
		}
		if c.tables["catalog_folders"] {
			cmds = append(cmds, [3]string{"folder", "文件夹", "SELECT path,coalesce(nullif(display_name,''),path) FROM catalog_folders ORDER BY path"})
		}
		if c.tables["local_personal_tags"] {
			cmds = append(cmds, [3]string{"personal", "个人标签", "SELECT id,name FROM local_personal_tags ORDER BY name"})
		}
	} else {
		if c.tables["playlists"] && c.tables["playlist_items"] {
			cmds = append(cmds, [3]string{"playlist", "歌单", "SELECT id,name FROM playlists ORDER BY name"})
		}
		if c.tables["folders"] {
			cmds = append(cmds, [3]string{"folder", "文件夹", "SELECT id,coalesce(nullif(name,''),path) FROM folders ORDER BY path"})
		}
		if c.tables["personal_tags"] {
			cmds = append(cmds, [3]string{"personal", "个人标签", "SELECT id,name FROM personal_tags ORDER BY name"})
		}
	}
	for _, cmd := range cmds {
		if e := read(cmd[0], cmd[1], cmd[2]); e != nil {
			return out, e
		}
	}
	return out, nil
}
func Canonical(path string) string {
	if root, ok := strings.CutPrefix(path, `\\?\UNC\`); ok {
		return `\\` + root
	}
	if len(path) >= 7 && strings.HasPrefix(path, `\\?\`) && path[5] == ':' {
		return path[4:]
	}
	return path
}
func (c *Catalog) column(name, alt string) string {
	if c.columns[name] {
		return "coalesce(t." + name + "," + alt + ")"
	}
	return alt
}

// Keep discovery and the last check before writing on the same eligibility rules.
func (c *Catalog) statusColumns() (remote, cue, hidden string) {
	col := c.column
	remote = "0"
	if c.tables["remote_tracks"] {
		remote = "EXISTS(SELECT 1 FROM remote_tracks WHERE track_id=t.id)"
	}
	cue = col("cue_file", "''") + "<>''"
	hidden = "(" + col("missing", "0") + " OR " + col("library_hidden", "0") + " OR " + col("cue_hidden", "0") + ")"
	return
}

func isRemote(path string, remote bool) bool {
	return remote || strings.HasPrefix(path, "echo-remote:") || strings.Contains(path, "://")
}
func isCue(path string, cue bool) bool {
	return cue || strings.Contains(strings.ToLower(path), "#cuetrack=")
}

func (c *Catalog) gameFlag() string {
	if !c.columns["scan_game"] {
		return "0"
	}
	return "trim(coalesce(t.scan_game,''))<>''"
}
func (c *Catalog) constraint(scope Scope) (string, []any, error) {
	var args []any
	constraint := "1"
	switch scope.Kind {
	case "", "all":
	case "liked":
		constraint = "t.id IN (SELECT track_id FROM liked_tracks)"
	case "playlist":
		constraint = "t.id IN (SELECT track_id FROM playlist_tracks WHERE playlist_id=?)"
		if !c.GPUI {
			constraint = "t.id IN (SELECT media_id FROM playlist_items WHERE playlist_id=? AND media_type='track' AND coalesce(unavailable,0)=0)"
		}
		args = append(args, scope.Key)
	case "personal":
		tab := "personal_tag_items"
		if c.GPUI {
			tab = "local_" + tab
		}
		constraint = "t.id IN (SELECT target_id FROM " + tab + " WHERE tag_id=? AND kind='track')"
		args = append(args, scope.Key)
	case "folder":
		if c.GPUI {
			prefix := strings.TrimRight(scope.Key, `/\`) + string(filepath.Separator)
			constraint = "substr(t.path,1,length(?))=? COLLATE NOCASE"
			args = append(args, prefix, prefix)
		} else {
			constraint = "t.folder_id=?"
			args = append(args, scope.Key)
		}
	default:
		return "", nil, errors.New("未知曲库筛选条件")
	}
	return constraint, args, nil
}

func (c *Catalog) query(scope Scope) (string, []any, error) {
	constraint, args, err := c.constraint(scope)
	if err != nil {
		return "", nil, err
	}
	col := c.column
	size, mtime, lyric, cover := "t.size_bytes", "t.mtime_ms", "0", "0"
	if c.GPUI {
		size, mtime = "t.file_size", "t.modified_ms"
		lyric = col("lyrics_state", "0") + ">0"
		if c.tables["original_imported_lyrics"] {
			lyric = "(" + lyric + " OR EXISTS(SELECT 1 FROM original_imported_lyrics WHERE track_id=t.id))"
		}
		if c.tables["local_album_embedded_covers"] {
			cover = "EXISTS(SELECT 1 FROM local_album_embedded_covers WHERE track_id=t.id)"
		}
	} else {
		if c.columns["cover_id"] {
			cover = "coalesce(t.cover_id,'')<>''"
		}
		if c.tables["lyrics_cache"] {
			lyric = "EXISTS(SELECT 1 FROM lyrics_cache WHERE track_id=t.id)"
		}
	}
	remote, cue, hidden := c.statusColumns()
	fields := []string{"CAST(t.id AS TEXT)", "coalesce(t.path,'')", "coalesce(" + size + ",0)", "coalesce(" + mtime + ",0)", col("title", "''"), col("artist", "''"), col("album", "''"), col("duration", "0"), lyric, cover, remote, cue, hidden, col("sample_rate", "0"), col("bit_depth", "0"), col("bitrate", "0")}
	fields = append(fields, c.gameFlag())
	return "SELECT " + strings.Join(fields, ",") + " FROM tracks t WHERE " + constraint + " ORDER BY t.id", args, nil
}

// Stream emits catalog metadata only. A negative modified stamp marks an
// unverified snapshot, so a local rescan never mistakes it for a file probe.
func (c *Catalog) Stream(ctx context.Context, scope Scope, emit func(Item) error) (Stats, error) {
	var stats Stats
	q, args, e := c.query(scope)
	if e != nil {
		return stats, e
	}
	rows, e := c.db.QueryContext(ctx, q, args...)
	if e != nil {
		return stats, e
	}
	defer rows.Close()
	for rows.Next() {
		var item Item
		var seconds float64
		var remote, cue, hidden, game bool
		r := &item.Summary
		if e = rows.Scan(&item.Ref.ID, &item.Ref.RawPath, &r.Size, &r.Modified, &r.Title, &r.Artist, &r.Album, &seconds, &r.HasLyrics, &r.HasCover, &remote, &cue, &hidden, &r.Rate, &r.Bits, &r.Kbps, &game); e != nil {
			return stats, e
		}
		stats.Seen++
		path := item.Ref.RawPath
		switch {
		case isRemote(path, remote):
			stats.Remote++
			continue
		case isCue(path, cue):
			stats.Cue++
			continue
		case hidden:
			stats.Hidden++
			continue
		case game || media.RhythmPath(filepath.Dir(Canonical(path))):
			stats.Game++
			continue
		}
		r.Path = filepath.Clean(Canonical(path))
		if !filepath.IsAbs(r.Path) || !media.Supported(r.Path) || strings.ContainsRune(r.Path, 0) {
			stats.Unsupported++
			continue
		}
		r.Format = strings.ToUpper(strings.TrimPrefix(filepath.Ext(r.Path), "."))
		r.Modified = -max(1, r.Modified)
		if r.Kbps > 10000 {
			r.Kbps = (r.Kbps + 500) / 1000
		}
		r.Millis = int64(seconds*1000 + .5)
		item.Ref.Source = c.Path
		if e = emit(item); e != nil {
			return stats, e
		}
		stats.Local++
	}
	return stats, rows.Err()
}

func (c *Catalog) Check(ctx context.Context, ref Ref) error {
	return c.check(ctx, c.db, ref, false)
}

func (c *Catalog) CheckCompletion(ctx context.Context, ref Ref) error {
	return c.check(ctx, c.db, ref, true)
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (c *Catalog) check(ctx context.Context, db queryer, ref Ref, completion bool) error {
	var path string
	remote, cue, hidden := c.statusColumns()
	var game, online, virtual, unavailable bool
	q := "SELECT t.path," + remote + "," + cue + "," + hidden + "," + c.gameFlag() + " FROM tracks t WHERE t.id=?"
	if err := db.QueryRowContext(ctx, q, ref.ID).Scan(&path, &online, &virtual, &unavailable, &game); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("无法核对 ECHO 曲目状态 · %w", err)
	} else if err != nil || path != ref.RawPath {
		return errors.New("ECHO 曲目已移动或移除，请重新导入")
	}
	switch {
	case isRemote(path, online):
		return errors.New("ECHO 曲目已变为远程来源，已停止写入")
	case isCue(path, virtual):
		return errors.New("ECHO 曲目已变为 CUE 分轨，已停止写入")
	case unavailable:
		return errors.New("ECHO 曲目已隐藏或标记为缺失，请先在 ECHO 恢复并重新导入")
	case completion && game:
		return media.ErrRhythmGame
	}
	check := func(sql string, args ...any) error {
		var found bool
		if e := db.QueryRowContext(ctx, "SELECT EXISTS("+sql+")", args...).Scan(&found); e != nil {
			return fmt.Errorf("无法核对 ECHO 写入队列 · %w", e)
		}
		if found {
			return errors.New("ECHO 有待处理的标签任务，请先在 ECHO 完成或取消该任务")
		}
		return nil
	}
	if c.tables["track_tag_writes"] {
		if e := check("SELECT 1 FROM track_tag_writes WHERE path IN (?,?,?,?)", []byte(path), []byte(Canonical(path)), path, Canonical(path)); e != nil {
			return e
		}
	}
	if c.tables["local_album_merge_tag_writes"] {
		if e := check("SELECT 1 FROM local_album_merge_tag_writes WHERE track_id=?", ref.ID); e != nil {
			return e
		}
	}
	if c.tables["embedded_tag_write_jobs"] {
		if e := check("SELECT 1 FROM embedded_tag_write_jobs WHERE track_id=? OR file_path=?", ref.ID, path); e != nil {
			return e
		}
	}
	return nil
}
