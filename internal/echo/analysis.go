package echo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"time"

	"meikotag/internal/analysis"
	"meikotag/internal/media"
)

type Progress struct {
	Seen, BPM, Loudness, Skipped, Failed, Uncertain int
	LastError                                       string
}

type target struct {
	id, raw        string
	size, modified int64
	bpm, loud      bool
}

func (t *target) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&t.id, &t.raw, &t.size, &t.modified, &t.bpm, &t.loud)
}

type analyzer struct {
	*Catalog
	folders media.RhythmFolders
	query   string
	args    []any
	dbFile  os.FileInfo
	measure func(context.Context, string, bool, bool) (analysis.Result, error)
}

// On Windows os.Stat may defer the file ID lookup until SameFile is called.
// Capture the identity from a handle before starting a long measurement.
func identity(path string) (os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

func newAnalyzer(src Source, scope Scope) (*analyzer, error) {
	dbFile, err := identity(src.Path)
	if err != nil {
		return nil, err
	}
	c, err := openCatalog(src, "mode=rw&_foreign_keys=on&_txlock=immediate&_synchronous=FULL")
	if err != nil {
		return nil, err
	}
	filter, args, err := c.constraint(scope)
	if err != nil {
		c.Close()
		return nil, err
	}
	fields, eligible := "", ""
	if c.GPUI && c.tables["local_track_loudness"] && c.tables["local_track_loudness_cache"] {
		fields = "t.file_size,t.modified_ms,coalesce(t.bpm,0)<=0,t.tagged_integrated_lufs IS NULL AND NOT EXISTS(SELECT 1 FROM local_track_loudness l WHERE l.track_id=t.id)"
		eligible = "t.cue_hidden=0 AND t.cue_file IS NULL AND t.cue_start IS NULL AND t.cue_end IS NULL AND NOT EXISTS(SELECT 1 FROM remote_tracks r WHERE r.track_id=t.id)"
	} else if !c.GPUI && c.tables["replay_gain_measurements"] {
		fields = `t.size_bytes,t.mtime_ms,coalesce(t.bpm,0)<=0 AND t.beat_offset_ms IS NULL
			AND CASE WHEN json_valid(t.field_sources_json) THEN json_type(t.field_sources_json)='object'
			AND coalesce(json_extract(t.field_sources_json,'$.bpm'),'') NOT IN ('manual','embedded') ELSE 0 END,
			t.replay_gain_integrated_lufs IS NULL AND t.replay_gain_track_gain_db IS NULL
			AND t.replay_gain_track_peak IS NULL AND coalesce(t.replay_gain_source,'')<>'tag'
			AND NOT EXISTS(SELECT 1 FROM replay_gain_measurements l WHERE l.track_id=t.id)`
		eligible = "t.missing=0 AND coalesce(t.analysis_status,'')<>'analyzing' AND coalesce(t.replay_gain_status,'')<>'analyzing'"
	} else {
		c.Close()
		return nil, errors.New("此 ECHO 曲库缺少分析表，请先用新版 ECHO 打开曲库")
	}
	q := "SELECT t.id,t.path," + fields + " FROM tracks t WHERE (" + filter + ") AND t.library_hidden=0 AND " + eligible
	return &analyzer{Catalog: c, query: q, args: args, dbFile: dbFile}, nil
}

// Analyze is the only write-enabled entry. A nil selection uses the picker
// scope, otherwise every ID and raw path must match the chosen database.
func Analyze(ctx context.Context, src Source, scope Scope, selection iter.Seq2[Ref, error], notify func(Progress)) (Progress, error) {
	var p Progress
	decoder, err := analysis.Decoder()
	if err != nil {
		return p, err
	}
	a, err := newAnalyzer(src, scope)
	if err != nil {
		return p, err
	}
	defer a.Close()
	a.measure = func(ctx context.Context, path string, bpm, loud bool) (analysis.Result, error) {
		return analysis.Measure(ctx, decoder, path, bpm, loud)
	}
	var last time.Time
	visit := func(t target) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if notify != nil && time.Since(last) > 180*time.Millisecond {
			notify(p)
			last = time.Now()
		}
		bpm, loud, uncertain, e := a.one(ctx, t)
		if ctx.Err() != nil && !bpm && !loud {
			return ctx.Err()
		}
		p.Seen++
		if e != nil {
			p.Failed++
			p.LastError = filepath.Base(t.raw) + " · " + e.Error()
		} else {
			if bpm {
				p.BPM++
			}
			if loud {
				p.Loudness++
			}
			if uncertain {
				p.Uncertain++
			}
			if !bpm && !loud && !uncertain {
				p.Skipped++
			}
		}
		return nil
	}
	if selection != nil {
		for ref, e := range selection {
			if e != nil {
				return p, e
			}
			if ctx.Err() != nil {
				return p, ctx.Err()
			}
			if ref.Source != src.Path || ref.ID == "" {
				p.Seen++
				p.Skipped++
				continue
			}
			t, e := a.lookup(ctx, a.db, ref.ID)
			if errors.Is(e, sql.ErrNoRows) || e == nil && t.raw != ref.RawPath {
				p.Seen++
				p.Skipped++
				continue
			}
			if e != nil {
				return p, e
			}
			if e = visit(t); e != nil {
				return p, e
			}
		}
	} else {
		err = a.pages(ctx, visit)
	}
	return p, err
}

func (a *analyzer) lookup(ctx context.Context, db queryer, id string) (target, error) {
	var t target
	err := t.scan(db.QueryRowContext(ctx, a.query+" AND t.id=?", append(a.args, id)...))
	return t, err
}

// Release every read snapshot before starting a decoder or a write.
func (a *analyzer) pages(ctx context.Context, visit func(target) error) error {
	const limit = 128
	var page [limit]target
	after := ""
	for {
		q, args := a.query, a.args
		if after != "" {
			q += " AND t.id>?"
			args = append(args, after)
		}
		rows, err := a.db.QueryContext(ctx, q+" ORDER BY t.id LIMIT 128", args...)
		if err != nil {
			return err
		}
		n := 0
		for rows.Next() {
			if err := page[n].scan(rows); err != nil {
				rows.Close()
				return err
			}
			n++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, item := range page[:n] {
			if err := visit(item); err != nil {
				return err
			}
		}
		if n < limit {
			return nil
		}
		after = page[n-1].id
		if after == "" {
			return errors.New("ECHO 曲目编号无效")
		}
	}
}

func (a *analyzer) one(ctx context.Context, t target) (bool, bool, bool, error) {
	skip := func(err error) (bool, bool, bool, error) { return false, false, false, err }
	path := Canonical(t.raw)
	if !t.bpm && !t.loud || !filepath.IsAbs(path) || !media.Supported(path) || strings.Contains(strings.ToLower(path), "#cuetrack=") || strings.Contains(path, "://") {
		return skip(nil)
	}
	ref := Ref{Source: a.Path, ID: t.id, RawPath: t.raw}
	if err := a.CheckCompletion(ctx, ref); errors.Is(err, media.ErrRhythmGame) {
		return skip(nil)
	} else if err != nil {
		return skip(err)
	}
	if err := a.folders.Check(ctx, filepath.Dir(path)); errors.Is(err, media.ErrRhythmGame) {
		return skip(nil)
	} else if err != nil {
		return skip(err)
	}
	fi, err := identity(path)
	if err != nil {
		return skip(err)
	}
	m := fi.ModTime()
	if !fi.Mode().IsRegular() || fi.Size() != t.size || t.size <= 0 || m.Round(time.Millisecond).UnixMilli() != t.modified {
		return skip(errors.New("文件与 ECHO 索引不一致，请先增量扫描"))
	}
	r, err := a.measure(ctx, path, t.bpm, t.loud)
	if err != nil {
		return skip(err)
	}
	if ctx.Err() != nil {
		return skip(ctx.Err())
	}
	if r.BPM == 0 && r.Loudness == nil {
		return false, false, true, nil
	}
	current, err := os.Stat(a.Path)
	if err != nil || !os.SameFile(a.dbFile, current) {
		return skip(errors.New("ECHO 曲库已替换"))
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return skip(err)
	}
	defer tx.Rollback()
	now, err := a.lookup(ctx, tx, t.id)
	if err != nil || now.raw != t.raw || now.modified != t.modified || now.size != t.size {
		return skip(errors.New("ECHO 曲目已变化，请刷新后重试"))
	}
	if err = a.check(ctx, tx, ref, true); err != nil {
		return skip(err)
	}
	bpm := t.bpm && now.bpm && r.BPM > 0 && r.Confidence >= 0.68
	loud := t.loud && now.loud && r.Loudness != nil
	uncertain := t.bpm && now.bpm && !bpm || t.loud && now.loud && !loud
	if !bpm && !loud {
		return false, false, uncertain, nil
	}
	if a.GPUI {
		err = saveGPUI(ctx, tx, t.id, fi, r, bpm, loud)
	} else {
		err = saveCommunity(ctx, tx, t.id, r, bpm, loud)
	}
	if err != nil {
		return skip(fmt.Errorf("回传失败 · %w", err))
	}
	verified, err := a.lookup(ctx, tx, t.id)
	if err != nil || verified.raw != t.raw || verified.modified != t.modified || verified.size != t.size || bpm && verified.bpm || loud && verified.loud {
		return skip(errors.New("回传校验失败，已撤销该曲的写入"))
	}
	end, err := os.Stat(path)
	if err != nil || !os.SameFile(fi, end) || end.Size() != fi.Size() || !end.ModTime().Equal(m) {
		return skip(media.ErrChanged)
	}
	if ctx.Err() != nil {
		return skip(ctx.Err())
	}
	if err = tx.Commit(); err != nil {
		return skip(err)
	}
	return bpm, loud, uncertain, nil
}
