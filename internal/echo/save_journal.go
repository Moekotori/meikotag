package echo

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// SaveJournal is local to this Windows user and independent of the selected
// MeikoTag index. ECHO reads it without opening or writing MeikoTag's library.
type SaveJournal struct {
	mu   sync.Mutex
	path string
	db   *sql.DB
}

func NewSaveJournal() *SaveJournal {
	root := os.Getenv("LOCALAPPDATA")
	if runtime.GOOS != "windows" || !filepath.IsAbs(root) {
		return nil
	}
	return &SaveJournal{path: filepath.Join(root, "MeikoTag", "echo-saves-v1.sqlite")}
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
	db, err := sql.Open("sqlite3", u.String()+"?_busy_timeout=500&_journal_mode=WAL&_synchronous=NORMAL&_cache_size=-512")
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
func (j *SaveJournal) Record(path string) error {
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
	_, err := j.db.Exec("INSERT OR REPLACE INTO saved(path) VALUES(?)", filepath.Clean(Canonical(path)))
	return err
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
