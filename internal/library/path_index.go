package library

import (
	"database/sql"
	"errors"
	"os"
	"runtime"
	"strings"
)

const foldedPath = "path TEXT NOT NULL UNIQUE COLLATE NOCASE"
const exactPath = "path TEXT NOT NULL UNIQUE COLLATE BINARY"

func indexSchema() string {
	if runtime.GOOS == "windows" {
		return schema
	}
	return strings.Replace(schema, foldedPath, exactPath, 1)
}

func occupiedPathSQL() string {
	const query = "SELECT EXISTS(SELECT 1 FROM tracks WHERE path=?) OR EXISTS(SELECT 1 FROM history WHERE path=?"
	if runtime.GOOS == "windows" {
		return query + " COLLATE NOCASE)"
	}
	return query + ")"
}

// A UNIQUE column's collation cannot be changed by adding another index.
// Use a private connection so the replacement cannot cascade into drafts,
// history or work items. Verify all references before the atomic commit.
func migratePathIndex(db *sql.DB, uri string) error {
	const check = `SELECT EXISTS(SELECT 1 FROM pragma_index_list('tracks') AS i,
        pragma_index_xinfo(i.name) AS x WHERE i.origin='u' AND x.name='path' AND x.coll='NOCASE')`
	var needed bool
	if err := db.QueryRow(check).Scan(&needed); err != nil || !needed {
		return err
	}
	private, err := sql.Open("sqlite3", uri+"?mode=rw&_foreign_keys=off&_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		return err
	}
	defer private.Close()
	tx, err := private.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = tx.QueryRow(check).Scan(&needed); err != nil || !needed {
		return err
	}
	// Accept only the known columns. Never execute SQL read from a user-supplied library.
	const fields = "id,path,size,modified,title,artist,album,format,ms,lyrics,cover,rate,bits,kbps,echo_title,file_key"
	var columns int
	if err = tx.QueryRow("SELECT count(*) FROM pragma_table_xinfo('tracks')").Scan(&columns); err != nil {
		return err
	}
	if columns != strings.Count(fields, ",")+2 {
		return errors.New("无法安全升级曲库路径索引，请保留原库并使用新索引")
	}
	create, _, _ := strings.Cut(indexSchema(), ";")
	create = strings.Replace(create, "IF NOT EXISTS tracks(", "tracks_exact(", 1)
	// Recreate the indexes and totals triggers only after copying existing IDs.
	if _, err = tx.Exec(create + "; INSERT INTO tracks_exact (" + fields + ") SELECT " + fields + " FROM tracks; DROP TABLE tracks; ALTER TABLE tracks_exact RENAME TO tracks;" + indexSchema() +
		"CREATE INDEX by_display_title ON tracks(" + titleOrder + "); CREATE INDEX track_file_key ON tracks(file_key) WHERE file_key IS NOT NULL;"); err != nil {
		return err
	}
	var broken bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&broken); err != nil {
		return err
	}
	if broken {
		return errors.New("曲库关联核对失败，已撤回路径索引升级")
	}
	return tx.Commit()
}

// LIKE ignores ASCII case even on SQLite BINARY columns. On Unix the
// half-open interval from 'dir/' to 'dir0' matches only descendants and
// uses the existing unique path index. Windows retains its NOCASE index.
func descendantPaths(dir string) (string, []any) {
	base := strings.TrimRight(dir, string(os.PathSeparator))
	if runtime.GOOS != "windows" {
		return "(path>=? AND path<?)", []any{base + "/", base + "0"}
	}
	prefix := base + string(os.PathSeparator)
	pattern := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(prefix) + "%"
	return "path LIKE ? ESCAPE '!'", []any{pattern}
}
