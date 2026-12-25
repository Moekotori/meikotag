package echo

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"meikotag/internal/media"
)

// SaveJournal is local to this desktop user and independent of the selected
// MeikoTag index. ECHO reads it without opening or writing MeikoTag's library.
type SaveJournal struct {
	mu   sync.Mutex
	path string
	db   *sql.DB
}

func NewSaveJournal() *SaveJournal {
	path := desktopFile("echo-saves-v1.sqlite")
	if path == "" {
		return nil
	}
	return &SaveJournal{path: path}
}

// Keep the latest notice per path within a bounded window. The generation
// lets an existing ECHO library recover if this journal was recreated.
const saveSchema = `
CREATE TABLE IF NOT EXISTS journal(id INTEGER PRIMARY KEY, generation TEXT NOT NULL);
INSERT OR IGNORE INTO journal VALUES(1,hex(randomblob(16)));
CREATE TABLE IF NOT EXISTS saved(
 revision INTEGER PRIMARY KEY AUTOINCREMENT,
 path TEXT NOT NULL UNIQUE
);
CREATE TRIGGER IF NOT EXISTS trim_saved AFTER INSERT ON saved BEGIN
 DELETE FROM saved WHERE revision<=NEW.revision-32768;
END;
CREATE TABLE IF NOT EXISTS save_facts(
 revision INTEGER PRIMARY KEY, old_size INTEGER, old_ns INTEGER,
 new_size INTEGER, new_ns INTEGER, bpm_changed INTEGER,
 first_size INTEGER, first_ns INTEGER, bpm_touched INTEGER
);
CREATE TRIGGER IF NOT EXISTS trim_facts AFTER INSERT ON save_facts BEGIN
 DELETE FROM save_facts WHERE revision<=NEW.revision-32768;
END;`

func (j *SaveJournal) open() error {
	if err := os.MkdirAll(filepath.Dir(j.path), 0700); err != nil {
		return err
	}
	path := filepath.ToSlash(j.path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite3", u.String()+"?_txlock=immediate&_busy_timeout=500&_journal_mode=WAL&_synchronous=NORMAL&_cache_size=-512")
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(saveSchema); err != nil {
		db.Close()
		return err
	}
	j.db = db
	return nil
}

// Called by the existing save workers only after a successful atomic write.
func (j *SaveJournal) Record(path string, before, after media.Stamp, bpmChanged bool) error {
	if j == nil || !filepath.IsAbs(path) {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.path == "" {
		return nil
	}
	if j.db == nil {
		if err := j.open(); err != nil {
			return err
		}
	}
	// Publish the stamp pair in the same transaction. Retain the start of
	// consecutive tag edits for readers that missed an intermediate save.
	path = filepath.Clean(Canonical(path))
	tx, err := j.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	first := before
	var previous bool
	err = tx.QueryRow(`SELECT first_size,first_ns,bpm_touched FROM saved JOIN save_facts USING(revision)
	 WHERE path=? AND new_size=? AND new_ns=?`, path, before.Size, before.Modified).Scan(&first.Size, &first.Modified, &previous)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	result, err := tx.Exec("INSERT OR REPLACE INTO saved(path) VALUES(?)", path)
	if err != nil {
		return err
	}
	rev, err := result.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO save_facts VALUES(?,?,?,?,?,?,?,?,?)`, rev, before.Size, before.Modified, after.Size, after.Modified, bpmChanged, first.Size, first.Modified, bpmChanged || previous)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (j *SaveJournal) Close() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.db != nil {
		j.db.Close()
		j.db = nil
	}
	j.path = ""
}
