package echo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"meikotag/internal/analysis"
	"meikotag/internal/media"
)

type Progress struct {
	Seen, BPM, Loudness, Skipped, Failed, Uncertain, Unmatched int
	LastError                                                  string
}

// AnalysisOptions limits both decoding and writeback to the requested metrics.
type AnalysisOptions struct {
	BPM, Loudness bool
	Workers       int // zero selects the CPU-based default
}

type target struct {
	id, raw        string
	size, modified int64
	seconds        float64
	bpm, loud      bool
}

func (t *target) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&t.id, &t.raw, &t.size, &t.modified, &t.seconds, &t.bpm, &t.loud)
}

type analyzer struct {
	*Catalog
	folders media.RhythmFolders
	query   string
	byID    string
	args    []any
	workers int
	dbFile  os.FileInfo
	measure func(context.Context, string, target) (analysis.Result, error)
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

func newAnalyzer(src Source, scope Scope, opts AnalysisOptions) (*analyzer, error) {
	if !opts.BPM && !opts.Loudness {
		return nil, errors.New("请至少选择一项 ECHO 分析")
	}
	dbFile, err := identity(src.Path)
	if err != nil {
		return nil, err
	}
	// Reject unsupported databases on a read-only connection first.
	probe, err := Open(src)
	if err != nil {
		return nil, err
	}
	probe.Close()
	c, err := openCatalog(src, "mode=rw&_foreign_keys=on&_txlock=immediate&_synchronous=FULL")
	if err != nil {
		return nil, err
	}
	filter, args, err := c.constraint(scope)
	if err != nil {
		c.Close()
		return nil, err
	}
	if !c.columns["cue_file"] || !c.columns["cue_start"] || !c.columns["cue_end"] ||
		opts.BPM && !c.columns["bpm"] ||
		opts.Loudness && (!c.tables["local_track_loudness"] || !c.tables["local_track_loudness_cache"] || !c.columns["tagged_integrated_lufs"]) {
		c.Close()
		return nil, errors.New("此曲库缺少所选分析需要的字段或表，请先在 Steam 更新 ECHO 并打开曲库")
	}
	// Use the same projection for enumeration, the transaction's conflict
	// check and readback. Disabled metrics stay false even when missing.
	bpm, loud := "0", "0"
	if opts.BPM {
		bpm = "coalesce(t.bpm,0)<=0"
	}
	if opts.Loudness {
		loud = "t.tagged_integrated_lufs IS NULL AND NOT EXISTS(SELECT 1 FROM local_track_loudness l WHERE l.track_id=t.id)"
	}
	remote, _, hidden := c.statusColumns()
	eligible := "NOT (" + hidden + ") AND t.cue_file IS NULL AND t.cue_start IS NULL AND t.cue_end IS NULL AND NOT (" + remote + ")"
	q := "SELECT t.id,t.path,coalesce(t.file_size,0),coalesce(t.modified_ms,0),coalesce(t.duration,0)," + bpm + "," + loud + " FROM tracks t WHERE (" + filter + ") AND " + eligible
	// Page reads and worker lookups append different parameters concurrently.
	return &analyzer{
		Catalog: c, dbFile: dbFile, workers: opts.WorkerCount(),
		query: q, byID: q + " AND t.id=?", args: slices.Clip(args),
	}, nil
}

// Analyze is the only write-enabled entry. A nil selection uses the picker
// scope, otherwise every ID and raw path must match the chosen database.
func Analyze(ctx context.Context, src Source, scope Scope, opts AnalysisOptions, selection iter.Seq2[Ref, error], notify func(Progress)) (Progress, error) {
	var p Progress
	a, err := newAnalyzer(src, scope, opts)
	if err != nil {
		return p, err
	}
	defer a.Close()
	decoder, err := analysis.Decoder()
	if err != nil {
		return p, err
	}
	a.measure = newTrackDecoder(decoder, a.workers).measure
	return a.run(ctx, selection, notify)
}

func (a *analyzer) targets(ctx context.Context, selection iter.Seq2[Ref, error], visit func(target) error) error {
	if selection == nil {
		return a.pages(ctx, visit)
	}
	for ref, err := range selection {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var t target // An empty ID counts as unmatched, never a decoder job.
		if ref.Source == a.Path && ref.ID != "" {
			t, err = a.lookup(ctx, a.db, ref.ID)
			if errors.Is(err, sql.ErrNoRows) || err == nil && t.raw != ref.RawPath {
				t = target{}
			} else if err != nil {
				return err
			}
		}
		if err = visit(t); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (a *analyzer) lookup(ctx context.Context, db queryer, id string) (target, error) {
	var t target
	err := t.scan(db.QueryRowContext(ctx, a.byID, append(a.args, id)...))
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
	r, err := a.measure(ctx, path, t)
	if err != nil {
		return skip(err)
	}
	if ctx.Err() != nil {
		return skip(ctx.Err())
	}
	if r.BPM == 0 && r.Loudness == nil {
		return false, false, true, nil
	}
	// Build the cache in parallel before queuing for the single writer.
	var histogram string
	if t.loud && r.Loudness != nil {
		histogram, err = encodeHistogram(r.Loudness)
		if err != nil {
			return skip(err)
		}
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return skip(err)
	}
	defer tx.Rollback()
	// Another track may have held the connection while we waited to write.
	current, err := os.Stat(a.Path)
	if err != nil || !os.SameFile(a.dbFile, current) {
		return skip(errors.New("ECHO 曲库已替换"))
	}
	// A migration during decoding may introduce new pending-write tables.
	var valid bool
	if err = tx.QueryRowContext(ctx, "SELECT application_id=? AND schema_version=? FROM pragma_application_id,pragma_schema_version", applicationID, a.schema).Scan(&valid); err != nil {
		return skip(err)
	}
	if !valid {
		return skip(errors.New("ECHO 曲库标识或结构已变化，请重新打开曲库"))
	}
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
	err = saveMeasurement(ctx, tx, t.id, fi, r, histogram, bpm, loud)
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
