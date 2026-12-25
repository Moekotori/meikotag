// Package library indexes searchable summaries. Explicit local edits are
// journaled separately. Readers use separate connections from the WAL writer.
package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/text/unicode/norm"
	"meikotag/internal/echo"
	"meikotag/internal/media"
)

type Store struct {
	archiveLock  string
	edits        map[int64]int64 // editor's observed draft versions, guarded by write
	selectionMu  sync.RWMutex
	selection    map[int64]echo.Ref
	rhythmMu     sync.Mutex
	legacyRhythm bool
	db           *sql.DB
	write        sync.Mutex
	fts          bool
}
type Query struct {
	Text, Filter, Sort string
	Desc               bool
	RevealRhythm       int64
}
type Counts struct{ All, Missing, Lyrics, Cover, Lost int }
type Results struct {
	IDs          Order
	Counts       Counts
	HasSnapshots bool
	HiddenDrafts map[int64]bool
}

const schema = `
CREATE TABLE IF NOT EXISTS tracks(
 id INTEGER PRIMARY KEY,
 path TEXT NOT NULL UNIQUE COLLATE NOCASE,
 size INTEGER NOT NULL, modified INTEGER NOT NULL,
 title TEXT NOT NULL, artist TEXT NOT NULL, album TEXT NOT NULL,
 format TEXT NOT NULL, ms INTEGER NOT NULL,
 lyrics INTEGER NOT NULL, cover INTEGER NOT NULL,
 rate INTEGER DEFAULT 0, bits INTEGER DEFAULT 0, kbps INTEGER DEFAULT 0,
 echo_title TEXT NOT NULL DEFAULT '',file_key BLOB,
 missing INTEGER GENERATED ALWAYS AS (title='' OR artist='' OR album='') VIRTUAL);
CREATE INDEX IF NOT EXISTS by_artist ON tracks(artist COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS by_album ON tracks(album COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS by_format ON tracks(format);
CREATE INDEX IF NOT EXISTS need_lyrics ON tracks(id) WHERE lyrics=0;
CREATE INDEX IF NOT EXISTS need_tags ON tracks(id) WHERE missing=1;
CREATE INDEX IF NOT EXISTS need_cover ON tracks(id) WHERE cover=0;
CREATE INDEX IF NOT EXISTS pending_file_check ON tracks(id) WHERE modified<0;
CREATE TABLE IF NOT EXISTS totals(single INTEGER PRIMARY KEY, n INTEGER, tags INTEGER, lyrics INTEGER, cover INTEGER);
INSERT OR IGNORE INTO totals VALUES(1,0,0,0,0);
CREATE TRIGGER IF NOT EXISTS totals_i AFTER INSERT ON tracks BEGIN
 UPDATE totals SET n=n+1,tags=tags+new.missing,lyrics=lyrics+1-new.lyrics,cover=cover+1-new.cover WHERE single=1;
END;
CREATE TRIGGER IF NOT EXISTS totals_d AFTER DELETE ON tracks BEGIN
 UPDATE totals SET n=n-1,tags=tags-old.missing,lyrics=lyrics-1+old.lyrics,cover=cover-1+old.cover WHERE single=1;
END;
CREATE TRIGGER IF NOT EXISTS totals_u AFTER UPDATE ON tracks BEGIN
 UPDATE totals SET tags=tags+new.missing-old.missing,lyrics=lyrics+old.lyrics-new.lyrics,cover=cover+old.cover-new.cover WHERE single=1;
END;
CREATE TABLE IF NOT EXISTS unavailable(track_id INTEGER PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS history(path TEXT PRIMARY KEY, backup TEXT, before_size INTEGER, before_mod INTEGER, after_size INTEGER, after_mod INTEGER);
CREATE TABLE IF NOT EXISTS history_versions(path TEXT PRIMARY KEY REFERENCES history(path) ON DELETE CASCADE,old TEXT NOT NULL, new TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS prefs(k TEXT PRIMARY KEY, v TEXT);
CREATE TABLE IF NOT EXISTS local_prints(
 track_id INTEGER PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
 path TEXT NOT NULL, file_key BLOB, size INTEGER NOT NULL, modified INTEGER NOT NULL,
 version INTEGER NOT NULL, words BLOB NOT NULL CHECK(length(words) BETWEEN 144 AND 4096));
CREATE TABLE IF NOT EXISTS echo_links(track_id INTEGER NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
 source TEXT NOT NULL,echo_id TEXT NOT NULL,raw_path TEXT NOT NULL,batch TEXT NOT NULL,PRIMARY KEY(track_id,source)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS echo_batch ON echo_links(batch,track_id);
`
const createFTS = `CREATE VIRTUAL TABLE IF NOT EXISTS names USING fts5(words,content='',contentless_delete=1,tokenize='unicode61 remove_diacritics 2')`

// Check an existing database in read-only mode before selecting WAL. In
// particular, -library must never initialise tables in an ECHO database.
func verifyStore(path string) error {
	db, err := sql.Open("sqlite3", path+"?mode=ro&_query_only=1&_busy_timeout=1000")
	if err != nil {
		return err
	}
	defer db.Close()
	var id int
	if err = db.QueryRow("PRAGMA application_id").Scan(&id); err != nil {
		return err
	}
	if id == 0x4d544147 {
		return nil
	}
	var n, known int
	if err = db.QueryRow("SELECT count(*),coalesce(sum(name IN ('tracks','history','prefs','totals','echo_links')),0) FROM sqlite_master WHERE type='table'").Scan(&n, &known); err != nil {
		return err
	}
	if id == 0 && (n == 0 || known == 5) {
		return nil
	}
	return errors.New("请选择 MeikoTag 的索引。连接 ECHO 请使用窗口中的“从 ECHO 曲库导入”")
}
func buildSearch(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(createFTS); err != nil {
		return err
	}
	insert, err := tx.Prepare("INSERT INTO names(rowid,words) VALUES(?,?)")
	if err != nil {
		return err
	}
	defer insert.Close()
	rows, err := tx.Query("SELECT id,path,title,artist,album,format,echo_title FROM tracks")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var t media.Summary
		if err = rows.Scan(&t.ID, &t.Path, &t.Title, &t.Artist, &t.Album, &t.Format, &t.LibraryTitle); err != nil {
			return err
		}
		if _, err = insert.Exec(t.ID, document(t)); err != nil {
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return tx.Commit()
}
func Open(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return nil, err
	}
	fi, statErr := os.Stat(abs)
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	archiveLock := abs + ".archive.lock"
	abs = filepath.ToSlash(abs)
	if runtime.GOOS == "windows" && !strings.HasPrefix(abs, "/") {
		abs = "/" + abs
	}
	u := url.URL{Scheme: "file", Path: abs}
	if fi != nil && fi.Size() > 0 {
		if err = verifyStore(u.String()); err != nil {
			return nil, err
		}
	}
	// Reuse the small, fixed set of selection, page and statistics queries.
	// With foreign keys enabled the driver only caches read statements.
	db, err := sql.Open("sqlite3", u.String()+"?_busy_timeout=5000&_journal_mode=WAL&_synchronous=NORMAL&_cache_size=-8192&_foreign_keys=on&_stmt_cache_size=12")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(3)
	store := &Store{db: db, archiveLock: archiveLock}
	fail := func(e error) (*Store, error) { db.Close(); return nil, e }
	if _, err = db.Exec("BEGIN;" + indexSchema() + rhythmSchema + reportSchema + queueSchema + draftSchema + editVersionSchema + repairSchema + archiveSchema + "PRAGMA application_id=0x4d544147;COMMIT;"); err != nil {
		return fail(err)
	}
	store.legacyRhythm = store.Preference("rhythmVisibility") != "1"
	var haveFTS, n int
	if err = db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('tracks') WHERE name='rate'").Scan(&n); err != nil {
		return fail(err)
	}
	if n == 0 {
		if _, err = db.Exec("BEGIN;ALTER TABLE tracks ADD COLUMN rate INTEGER DEFAULT 0;ALTER TABLE tracks ADD COLUMN bits INTEGER DEFAULT 0;ALTER TABLE tracks ADD COLUMN kbps INTEGER DEFAULT 0;COMMIT;"); err != nil {
			return fail(err)
		}
	}
	if err = db.QueryRow("SELECT count(*) FROM pragma_table_info('tracks') WHERE name='echo_title'").Scan(&n); err != nil {
		return fail(err)
	}
	if n == 0 {
		if _, err = db.Exec("BEGIN; ALTER TABLE tracks ADD COLUMN echo_title TEXT NOT NULL DEFAULT ''; UPDATE tracks SET echo_title=title WHERE modified<0; DROP INDEX IF EXISTS by_title; COMMIT;"); err != nil {
			return fail(err)
		}
	}
	if _, err = db.Exec("CREATE INDEX IF NOT EXISTS by_display_title ON tracks(" + titleOrder + ")"); err != nil {
		return fail(err)
	}
	if err = db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('tracks') WHERE name='file_key'").Scan(&n); err != nil {
		return fail(err)
	}
	if n == 0 {
		if _, err = db.Exec("ALTER TABLE tracks ADD COLUMN file_key BLOB"); err != nil {
			return fail(err)
		}
	}
	if _, err = db.Exec("CREATE INDEX IF NOT EXISTS track_file_key ON tracks(file_key) WHERE file_key IS NOT NULL"); err != nil {
		return fail(err)
	}
	if runtime.GOOS != "windows" && fi != nil && fi.Size() > 0 {
		if err = migratePathIndex(db, u.String()); err != nil {
			return fail(err)
		}
	}
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='names'").Scan(&n); err != nil {
		return fail(err)
	}
	if err = db.QueryRow("SELECT sqlite_compileoption_used('ENABLE_FTS5')").Scan(&haveFTS); err != nil {
		return fail(err)
	}
	if haveFTS == 1 {
		if n == 0 {
			if err = buildSearch(db); err != nil {
				return fail(err)
			}
		}
		store.fts = true
	} else {
		if n != 0 {
			return fail(errors.New("当前构建缺少 SQLite FTS5，请启用 sqlite_fts5 重新构建"))
		}
	}
	return store, nil
}
func (s *Store) Close() error { return s.db.Close() }
func (s *Store) FTS() bool    { return s.fts }
func (s *Store) Preference(key string) string {
	var v string
	_ = s.db.QueryRow("SELECT v FROM prefs WHERE k=?", key).Scan(&v)
	return v
}
func (s *Store) SetPreference(key, value string) error {
	return s.SetPreferences(map[string]string{key: value})
}

// SetPreferences saves a complete change in one atomic SQLite statement.
// It leaves other preferences (including the last ECHO import) untouched.
func (s *Store) SetPreferences(settings map[string]string) error {
	if len(settings) == 0 {
		return nil
	}
	args := make([]any, 0, 2*len(settings))
	for k, v := range settings {
		args = append(args, k, v)
	}
	sqlText := "INSERT OR REPLACE INTO prefs(k,v) VALUES (?,?)" + strings.Repeat(",(?,?)", len(settings)-1)
	s.write.Lock()
	defer s.write.Unlock()
	_, e := s.db.Exec(sqlText, args...)
	return e
}

// A position per Unicode letter allows substring phrases of any length,
// including a single Han character. The separator cannot join two fields.
func appendTerms(b *strings.Builder, text string) {
	start := b.Len()
	for _, r := range norm.NFKC.String(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if b.Len() != start {
				b.WriteByte(' ')
			}
			b.WriteRune(unicode.ToLower(r))
		}
	}
}
func terms(text string) string {
	var b strings.Builder
	appendTerms(&b, text)
	return b.String()
}
func document(t media.Summary) string {
	file := strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path))
	title := t.DisplayTitle()
	const sep = " xfieldx "
	var b strings.Builder
	// One normalized document per track. Cap the initial reservation for
	// unusually long or punctuation-only fields.
	size := len(title) + len(t.Artist) + len(t.Album) + len(t.Format)
	if file != title {
		size += len(file)
	}
	b.Grow(min(size*2+4*len(sep), 4096))
	appendTerms(&b, title)
	for _, field := range [...]string{t.Artist, t.Album, t.Format} {
		b.WriteString(sep)
		appendTerms(&b, field)
	}
	if file != title {
		b.WriteString(sep)
		appendTerms(&b, file)
	}
	return b.String()
}

const titleOrder = `coalesce(nullif(title,''),echo_title) COLLATE NOCASE`
const cols = `id,path,size,modified,title,artist,album,format,ms,lyrics,cover,rate,bits,kbps,echo_title`
const put = `INSERT INTO tracks(path,size,modified,title,artist,album,format,ms,lyrics,cover,rate,bits,kbps,echo_title,file_key)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(path) DO UPDATE SET size=excluded.size,modified=excluded.modified,
 title=excluded.title,artist=excluded.artist,album=excluded.album,format=excluded.format,
 ms=excluded.ms,lyrics=excluded.lyrics,cover=excluded.cover,rate=excluded.rate,bits=excluded.bits,kbps=excluded.kbps,file_key=excluded.file_key`

func (s *Store) Put(tracks []media.Summary) error { return s.put(tracks, nil, nil, "") }

// UpdateProbe refreshes one selected ECHO snapshot or externally modified
// file without recreating a row that was just removed or saved elsewhere.
func (s *Store) UpdateProbe(ctx context.Context, old, t media.Summary) error {
	s.write.Lock()
	defer s.write.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE tracks SET size=?,modified=?,title=?,artist=?,album=?,format=?,ms=?,lyrics=?,cover=?,rate=?,bits=?,kbps=?,file_key=?
	 WHERE id=? AND path=? AND size=? AND modified=?`, t.Size, t.Modified, t.Title, t.Artist, t.Album, t.Format, t.Millis, t.HasLyrics, t.HasCover, t.Rate, t.Bits, t.Kbps, fileKeyArg(t.FileKey), old.ID, old.Path, old.Size, old.Modified)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return media.ErrChanged
	}
	if s.fts && (t.Title != old.Title || t.Artist != old.Artist || t.Album != old.Album || t.Format != old.Format) {
		t.LibraryTitle = old.LibraryTitle
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO names(rowid,words) VALUES(?,?)", old.ID, document(t)); err != nil {
			return err
		}
	}
	t.ID = old.ID
	if err = recordCompanion(tx, t); err != nil {
		return err
	}
	return tx.Commit()
}
func recordCompanion(tx *sql.Tx, t media.Summary) error {
	if t.CompanionKey != "" {
		_, err := tx.Exec("INSERT OR REPLACE INTO track_companions VALUES(?,?)", t.ID, t.CompanionKey)
		return err
	}
	if media.MayHaveCompanion(t.Path) {
		_, err := tx.Exec("DELETE FROM track_companions WHERE track_id=?", t.ID)
		return err
	}
	return nil
}

type indexSave struct {
	media.Receipt
	edit    int64
	ticket  []byte
	partial *WorkItem
}

func (s *Store) RecordSave(t media.Summary, receipt media.Receipt) error {
	return s.put([]media.Summary{t}, &indexSave{Receipt: receipt}, nil, "")
}
func (s *Store) put(tracks []media.Summary, receipt *indexSave, refs []echo.Ref, batch string, completed ...Completion) error {
	return s.putTracks(tracks, receipt, refs, batch, false, completed...)
}

func (s *Store) putTracks(tracks []media.Summary, receipt *indexSave, refs []echo.Ref, batch string, hide bool, completed ...Completion) error {
	if len(tracks) == 0 {
		return nil
	}
	s.write.Lock()
	defer s.write.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := put
	var link, existing *sql.Stmt
	if refs != nil {
		q += `,echo_title=excluded.echo_title WHERE tracks.modified<0 AND (tracks.modified,tracks.size,tracks.echo_title,tracks.title,tracks.artist,tracks.album,tracks.ms,tracks.lyrics,tracks.cover,tracks.rate,tracks.bits,tracks.kbps,tracks.format)
            IS NOT (excluded.modified,excluded.size,excluded.echo_title,excluded.title,excluded.artist,excluded.album,excluded.ms,excluded.lyrics,excluded.cover,excluded.rate,excluded.bits,excluded.kbps,excluded.format)`
		link, err = tx.Prepare("INSERT OR REPLACE INTO echo_links(track_id,source,echo_id,raw_path,batch) VALUES(?,?,?,?,?)")
		if err != nil {
			return err
		}
		defer link.Close()
		existing, err = tx.Prepare("SELECT id,echo_title FROM tracks WHERE path=?")
		if err != nil {
			return err
		}
		defer existing.Close()
	}
	stmt, e := tx.Prepare(q + " RETURNING id,echo_title")
	if e != nil {
		return e
	}
	defer stmt.Close()
	var ix *sql.Stmt
	if s.fts {
		ix, err = tx.Prepare("INSERT OR REPLACE INTO names(rowid,words) VALUES(?,?)")
		if err != nil {
			return err
		}
		defer ix.Close()
	}
	for i := range tracks {
		t := &tracks[i]
		err = stmt.QueryRow(t.Path, t.Size, t.Modified, t.Title, t.Artist, t.Album, t.Format, t.Millis, t.HasLyrics, t.HasCover, t.Rate, t.Bits, t.Kbps, t.LibraryTitle, fileKeyArg(t.FileKey)).Scan(&t.ID, &t.LibraryTitle)
		changed := err == nil
		indexed := t
		if refs != nil && errors.Is(err, sql.ErrNoRows) {
			var previous string
			err = existing.QueryRow(t.Path).Scan(&t.ID, &previous)
			// An already verified local record always wins over the snapshot.
			// A later ECHO import may still give an untagged file its name.
			if err == nil && t.LibraryTitle != previous {
				var local media.Summary
				local, err = scanRow(tx.QueryRow("UPDATE tracks SET echo_title=? WHERE id=? RETURNING "+cols, t.LibraryTitle, t.ID))
				indexed, changed = &local, local.Title == ""
			}
		}
		if err != nil {
			return err
		}
		if changed && refs == nil {
			if err = recordCompanion(tx, *t); err != nil {
				return err
			}
		}
		if refs != nil {
			r := refs[i]
			if _, err = link.Exec(t.ID, r.Source, r.ID, r.RawPath, batch); err != nil {
				return err
			}
		}
		if ix != nil && changed {
			if _, err = ix.Exec(t.ID, document(*indexed)); err != nil {
				return err
			}
		}
		if hide {
			if _, err = tx.Exec("INSERT OR IGNORE INTO rhythm_hidden VALUES(?)", t.ID); err != nil {
				return err
			}
		}
	}
	if receipt != nil {
		if receipt.ticket != nil {
			if err = finishRepair(tx, tracks[0].ID, receipt.ticket); err != nil {
				return err
			}
		} else if _, err = tx.Exec("DELETE FROM index_repairs WHERE track_id=?", tracks[0].ID); err != nil {
			return err
		}
		if receipt.edit != 0 {
			// A newer draft may have been committed after the final file guard.
			if _, err = tx.Exec("DELETE FROM drafts WHERE track_id=? AND coalesce((SELECT version FROM edit_versions WHERE id=track_id),1)=?", tracks[0].ID, receipt.edit); err != nil {
				return err
			}
		}
		if receipt.partial != nil {
			if err = advancePartial(tx, *receipt.partial, tracks[0]); err != nil {
				return err
			}
		}
		if receipt.Backup == "" {
			_, err = tx.Exec("DELETE FROM history WHERE path=?", tracks[0].Path)
		} else {
			_, err = tx.Exec("INSERT OR REPLACE INTO history VALUES(?,?,?,?,?,?)", receipt.Path, receipt.Backup, receipt.Before.Size, receipt.Before.Modified, receipt.After.Size, receipt.After.Modified)
			if err == nil {
				_, err = tx.Exec("INSERT OR REPLACE INTO history_versions VALUES(?,?,?)", receipt.Path, receipt.BeforeRevision, receipt.AfterRevision)
			}
		}
		if err != nil {
			return err
		}
	}
	for _, c := range completed {
		if err := recordCompletion(tx, tracks[0], c); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil && receipt != nil && receipt.edit != 0 && s.edits[tracks[0].ID] == receipt.edit {
		delete(s.edits, tracks[0].ID)
	}
	return err
}
func (s *Store) Receipt(path string) (out media.Receipt, ok bool) {
	out, err := s.readReceipt(context.Background(), path)
	return out, err == nil
}
func (s *Store) readReceipt(ctx context.Context, path string) (out media.Receipt, err error) {
	out.Path = path
	err = s.db.QueryRowContext(ctx, "SELECT backup,before_size,before_mod,after_size,after_mod,coalesce(v.old,''),coalesce(v.new,'') FROM history h LEFT JOIN history_versions v ON v.path=h.path WHERE h.path=?", path).Scan(&out.Backup, &out.Before.Size, &out.Before.Modified, &out.After.Size, &out.After.Modified, &out.BeforeRevision, &out.AfterRevision)
	return out, err
}
func (s *Store) Remove(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	return s.RemoveSet(ctx, slices.Values(ids))
}
func (s *Store) RemoveSet(ctx context.Context, ids iter.Seq[int64]) error {
	s.write.Lock()
	defer s.write.Unlock()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var unbind []int64
	for chunk := range blocks(ids, 512) {
		// Removing an index row would cascade into the shared draft table.
		// A draft created in another window must survive this operation.
		if err := s.checkEdits(tx, chunk); err != nil {
			return err
		}
		s.selectionMu.RLock()
		if len(s.selection) != 0 || len(s.edits) != 0 {
			for _, id := range chunk {
				if _, ok := s.selection[id]; ok || s.edits[id] != 0 {
					unbind = append(unbind, id)
				}
			}
		}
		s.selectionMu.RUnlock()
		if e = ctx.Err(); e != nil {
			return e
		}
		clause := idSet(chunk)
		if s.fts {
			if _, e = tx.Exec("DELETE FROM names WHERE rowid IN " + clause); e != nil {
				return e
			}
		}
		if _, e = tx.Exec("DELETE FROM tracks WHERE id IN " + clause); e != nil {
			return e
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(unbind) > 0 {
		s.selectionMu.Lock()
		for _, id := range unbind {
			delete(s.selection, id)
			delete(s.edits, id)
		}
		s.selectionMu.Unlock()
	}
	return nil
}

func (s *Store) Statistics(ctx context.Context) (c Counts, snapshots bool, err error) {
	if err = s.PrepareIndex(ctx, nil); err != nil {
		return
	}
	var hidden bool
	err = s.db.QueryRowContext(ctx, statsQuery, 0).Scan(&c.All, &c.Missing, &c.Lyrics, &c.Cover, &c.Lost, &snapshots, &hidden)
	return
}
func (s *Store) Query(ctx context.Context, q Query) (Results, error) {
	return s.QueryWithDrafts(ctx, q, nil)
}

// QueryWithDrafts uses a snapshot of the editor's unsaved IDs for the
// "dirty" filter. Restrict the SQL query before sorting and paging.
func (s *Store) QueryWithDrafts(ctx context.Context, q Query, drafts []int64, views ...*DraftView) (out Results, err error) {
	if err = s.PrepareIndex(ctx, nil); err != nil {
		return out, err
	}
	filterEdits, textEdits, err := s.draftMatches(ctx, q, views)
	if err != nil {
		return out, err
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	c := &out.Counts
	var hidden bool
	if e = tx.QueryRowContext(ctx, statsQuery, q.RevealRhythm).Scan(&c.All, &c.Missing, &c.Lyrics, &c.Cover, &c.Lost, &out.HasSnapshots, &hidden); e != nil {
		return out, e
	}
	if hidden && len(drafts) != 0 {
		out.HiddenDrafts, err = hiddenDrafts(ctx, tx, q.RevealRhythm, drafts)
		if err != nil {
			return out, err
		}
	}
	if c.All == 0 {
		return out, nil
	}
	capacity := c.All
	clauses := []string{}
	search := strings.Fields(q.Text)
	sort := map[string]string{"title": titleOrder, "artist": "artist COLLATE NOCASE", "album": "album COLLATE NOCASE", "format": "format", "duration": "ms"}[q.Sort]
	if sort == "" {
		sort = "id"
	}
	echoRows := "SELECT DISTINCT track_id FROM echo_links WHERE batch=(SELECT v FROM prefs WHERE k='echoBatch')"
	if hidden {
		echoRows += " AND track_id NOT IN (" + hiddenIDs(q.RevealRhythm) + ")"
	}
	echoOrder := q.Filter == "echo" && len(search) == 0 && sort == "id"
	var args []any
	// A single missing field is a subset of need_tags. Its exact size
	// isn't maintained, even when every track is missing some tag.
	partialTags := false
	switch q.Filter {
	case "dirty":
		capacity = min(len(drafts), c.All)
		if len(drafts) <= 1024 {
			clauses = append(clauses, "id IN "+idSet(drafts))
		} else {
			// Avoid generating a SQL expression for every track in a big batch.
			clauses = append(clauses, "id IN (SELECT value FROM json_each(?))")
			args = append(args, idList(drafts, '[', ']'))
		}
	case "echo":
		// The (batch,track_id) index is already in display order. A fresh
		// import normally occupies a single uninterrupted range.
		if len(search) == 0 {
			var lo, hi int64
			if err = tx.QueryRowContext(ctx, "SELECT count(*),coalesce(min(track_id),0),coalesce(max(track_id),0) FROM ("+echoRows+")").Scan(&capacity, &lo, &hi); err != nil {
				return out, err
			}
			if echoOrder && hi-lo+1 == int64(capacity) {
				out.IDs = IDRange(lo, capacity, q.Desc)
				return out, nil
			}
			if echoOrder && fitsMembership(lo, hi, capacity) {
				out.IDs, err = readMembership(ctx, tx, echoRows+" AND ", "track_id", lo, hi, capacity, q.Desc)
				return out, err
			}
		}
		clauses = append(clauses, "id IN (SELECT track_id FROM echo_links WHERE batch=(SELECT v FROM prefs WHERE k='echoBatch'))")
	case "lost":
		capacity = c.Lost
		clauses = append(clauses, "id IN (SELECT track_id FROM unavailable)")
	case "lyrics":
		capacity = c.Lyrics
		clauses = append(clauses, "lyrics=0")
	case "hasLyrics":
		capacity = c.All - c.Lyrics
		clauses = append(clauses, "lyrics=1")
	case "tags":
		capacity = c.Missing
		clauses = append(clauses, "missing=1")
	case "missingTitle", "missingArtist", "missingAlbum":
		partialTags = true
		capacity = c.Missing
		column := map[string]string{"missingTitle": "title", "missingArtist": "artist", "missingAlbum": "album"}[q.Filter]
		clauses = append(clauses, "missing=1 AND "+column+"=''")
	case "cover":
		capacity = c.Cover
		clauses = append(clauses, "cover=0")
	case "hasCover":
		capacity = c.All - c.Cover
		clauses = append(clauses, "cover=1")
	}
	if filterEdits.changed() {
		// Saved counts are no longer an exact bound (including zero).
		// Use the sparse match reader instead of assuming dense membership.
		capacity = c.All
		clauses[0] = filterEdits.apply(clauses[0])
	}
	if capacity == 0 {
		return out, nil
	}
	if capacity == c.All && q.Filter != "echo" && q.Filter != "dirty" && !partialTags && !filterEdits.changed() {
		clauses = nil
	}
	if hidden {
		clauses = append(clauses, "id NOT IN ("+hiddenIDs(q.RevealRhythm)+")")
	}
	from := "tracks"
	if len(search) > 0 {
		base := len(clauses)
		var words []string
		for _, v := range search {
			if w := terms(v); s.fts && w != "" {
				words = append(words, `"`+w+`"`)
			} else {
				clauses = append(clauses, `instr(lower(coalesce(nullif(title,''),echo_title)||' '||artist||' '||album||' '||path),lower(?))>0`)
				args = append(args, v)
			}
		}
		if len(words) > 0 {
			if len(clauses) == 0 && sort == "id" {
				from = "names"
				sort = "rowid"
			} else {
				from = "names JOIN tracks ON tracks.id=names.rowid"
			}
			clauses = append(clauses, "names MATCH ?")
			args = append(args, strings.Join(words, " AND "))
		}
		if textEdits.changed() {
			// Keep MATCH inside its own query. FTS5 cannot evaluate it
			// under an OR, and the outer filters must cover both branches.
			col := "id"
			if from == "names" {
				col, sort = "rowid", "id"
			}
			hits := "id IN (SELECT " + col + " FROM " + from + " WHERE " + strings.Join(clauses[base:], " AND ") + ")"
			clauses = append(clauses[:base], textEdits.apply(hits))
			from = "tracks"
		}
	}
	var first, last int64
	natural := sort == "id" || sort == "rowid"
	sparse := len(search) > 0 || partialTags || filterEdits.changed()
	canPage := !sparse && natural && q.Filter != "echo" && q.Filter != "dirty"
	canPromote := sparse && natural && capacity >= membershipMin
	if canPromote || canPage && (len(clauses) == 0 || capacity >= membershipMin) {
		if err = tx.QueryRowContext(ctx, "SELECT (SELECT min(id) FROM tracks),(SELECT max(id) FROM tracks)").Scan(&first, &last); err != nil {
			return out, err
		}
		if canPage && len(clauses) == 0 && last-first+1 == int64(c.All) {
			out.IDs = IDRange(first, c.All, q.Desc)
			return out, nil
		}
		if canPromote && fitsMembership(first, last, capacity) {
			col := "id"
			if from != "tracks" {
				// Give FTS5 its own rowid bound even when filtering on tracks.
				col = "names.rowid"
			}
			source := from + " WHERE " + strings.Join(clauses, " AND ")
			out.IDs, err = readMatches(ctx, tx, source, col, args, first, last, q.Desc)
			return out, err
		}
		if canPage && fitsMembership(first, last, capacity) {
			query := "SELECT id FROM tracks WHERE "
			if len(clauses) > 0 {
				query += strings.Join(clauses, " AND ") + " AND "
			}
			out.IDs, err = readMembership(ctx, tx, query, "id", first, last, capacity, q.Desc)
			return out, err
		}
	}
	col := "id"
	if from == "names" {
		col = "rowid"
	}
	sqlText := "SELECT " + col + " FROM " + from
	if len(clauses) > 0 {
		sqlText += " WHERE " + strings.Join(clauses, " AND ")
	}
	sqlText += " ORDER BY " + sort
	if echoOrder {
		sqlText = echoRows + " ORDER BY track_id"
	}
	if q.Desc {
		sqlText += " DESC"
	}
	// Only pack a non-pageable sort when the entire result is bounded.
	// A large arbitrary order streams through one cursor, without OFFSET.
	if !natural && capacity >= 256 && capacity <= maxPackedIDs && !sparse {
		// ORDER BY ms has no index. A LIMIT forces SQLite to maintain a
		// top-N tree even when every row is requested. Check the table
		// bound in this snapshot and let SQLite use its full sorter.
		if sort == "ms" && c.All <= maxPackedIDs && !hidden {
			var actual int
			if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM tracks").Scan(&actual); err != nil {
				return out, err
			}
			if actual != c.All {
				return out, fmt.Errorf("曲库索引与统计不一致")
			}
		} else {
			sqlText += " LIMIT " + strconv.Itoa(maxPackedIDs+1)
		}
		out.IDs, err = readSorted(ctx, tx, sqlText, args, capacity)
		return out, err
	}
	rows, e := tx.QueryContext(ctx, sqlText, args...)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	if sparse {
		capacity = min(64, capacity)
	}
	out.IDs.compact = make([]uint32, 0, capacity)
	out.IDs.byID, out.IDs.desc = natural, q.Desc
	var id int64
	for rows.Next() {
		if e = rows.Scan(&id); e != nil {
			return out, e
		}
		out.IDs.add(id)
	}
	return out, rows.Err()
}
func idSet(ids []int64) string {
	return idList(ids, '(', ')')
}
func idList(ids []int64, begin, end byte) string {
	b := make([]byte, 1, len(ids)*9+2)
	b[0] = begin
	for i, id := range ids {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendInt(b, id, 10)
	}
	return string(append(b, end))
}
func summaryFields(t *media.Summary) []any {
	return []any{&t.ID, &t.Path, &t.Size, &t.Modified, &t.Title, &t.Artist, &t.Album, &t.Format, &t.Millis, &t.HasLyrics, &t.HasCover, &t.Rate, &t.Bits, &t.Kbps, &t.LibraryTitle}
}
func scanRow(row interface{ Scan(...any) error }) (t media.Summary, err error) {
	err = row.Scan(summaryFields(&t)...)
	return
}
func (s *Store) Track(id int64) (t media.Summary, err error) {
	const q = "SELECT " + cols + ",coalesce(file_key,''),coalesce(k.identity,'') FROM tracks LEFT JOIN track_companions k ON k.track_id=tracks.id WHERE id=?"
	err = s.db.QueryRow(q, id).Scan(append(summaryFields(&t), &t.FileKey, &t.CompanionKey)...)
	return
}
func (s *Store) Page(ctx context.Context, ids []int64) (map[int64]media.Summary, error) {
	return s.summaryPage(ctx, ids, nil)
}

// DisplayPage checks the existing title index only for rows on a list
// page. Batch, analysis and export readers do not need these paths.
func (s *Store) DisplayPage(ctx context.Context, ids []int64) (map[int64]media.Summary, map[int64]string, error) {
	peers := make(map[int64]string)
	data, err := s.summaryPage(ctx, ids, peers)
	return data, peers, err
}

func (s *Store) summaryPage(ctx context.Context, ids []int64, peers map[int64]string) (map[int64]media.Summary, error) {
	if len(ids) > 1024 {
		return nil, fmt.Errorf("一次最多读取 1024 行")
	}
	result := make(map[int64]media.Summary, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	columns := cols
	if peers != nil {
		columns += `,CASE WHEN title='' AND echo_title='' THEN '' ELSE coalesce((
		 SELECT d.path FROM tracks AS d INDEXED BY by_display_title
		 WHERE coalesce(nullif(d.title,''),d.echo_title) COLLATE NOCASE=coalesce(nullif(tracks.title,''),tracks.echo_title)
		 AND d.id<>tracks.id AND d.id NOT IN rhythm_hidden LIMIT 1),'') END,
		 coalesce((SELECT identity FROM track_companions WHERE track_id=tracks.id),'')`
	}
	rows, e := s.pageRows(ctx, columns, ids)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var r media.Summary
	fields := summaryFields(&r)
	var peer string
	if peers != nil {
		fields = append(fields, &peer, &r.CompanionKey)
	}
	for rows.Next() {
		if e := rows.Scan(fields...); e != nil {
			return nil, e
		}
		result[r.ID] = r
		if peer != "" {
			peers[r.ID] = peer
		}
	}
	return result, rows.Err()
}
