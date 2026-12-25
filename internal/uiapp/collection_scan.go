package uiapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const (
	healthMode    = "曲库体检"
	duplicateMode = "智能查重"
	transferMode  = "音质升级与标签迁移"
)

type collectionOptions struct {
	seed                      int64
	allLibrary                bool
	extract                   func(context.Context, string) ([]uint32, error)
	mode, root, target        string
	selected, deep, byRelease bool
}
type collectionReport struct {
	measured, cached int
	songs            []organize.Song
	targets          int
	findings         []organize.Finding
	groups           []string
	rows             map[string][]int
	skipped          int
	firstError       string
}
type collectionView struct {
	opts         collectionOptions
	report       *collectionReport
	group, focus int
	fields       organize.TransferOptions
}

func within(dir, path string) bool {
	if dir == "" {
		return true
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}
func (a *App) runCollection(v *collectionView) {
	if !a.canWrite() || a.querying.Peek() {
		return
	}
	opt := v.opts
	set := a.currentSet()
	if opt.selected {
		set = a.selectedSet()
	}
	if set.n == 0 {
		a.c.Toast("请先选择歌曲")
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	reader := a.work.fields
	a.organizer.Set(nil)
	a.writing.Set(true)
	a.jobCancel = cancel
	a.status.Set(opt.mode + " · 正在核对文件…")
	go func() {
		defer cancel()
		last := time.Now()
		tick := func(stage string, n int) {
			if time.Since(last) < 175*time.Millisecond {
				return
			}
			last = time.Now()
			msg := fmt.Sprintf("%s · %s %s 首", opt.mode, stage, count(n))
			a.c.Post(func() {
				if ctx.Err() == nil {
					a.status.Set(msg)
				}
			})
		}
		report, err := scanCollection(ctx, a.db, reader, opt, set, tick)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.jobCancel = nil
			a.status.Set("")
			if a.ctx.Err() != nil {
				return
			}
			if err == nil {
				v.report = report
				v.group, v.focus = 0, 0
			}
			a.showCollection(v)
			if err != nil && !errors.Is(err, context.Canceled) {
				a.notice(err)
			}
		})
	}()
}

func scanCollection(ctx context.Context, db *library.Store, reader *library.FieldReader, opt collectionOptions, set trackSet, tick func(string, int)) (*collectionReport, error) {
	r := &collectionReport{rows: map[string][]int{}}
	if opt.mode == localPrintMode && opt.allLibrary {
		res, err := db.Query(ctx, library.Query{Filter: "all"})
		if err != nil {
			return nil, err
		}
		set = trackSet{res.IDs.Len(), res.IDs.Range(0, res.IDs.Len())}
	}
	h := organize.Health{ByRelease: opt.byRelease}
	if opt.mode == healthMode && opt.deep {
		h.CompareCovers = coverComparator(ctx, r)
	}
	var hashes []media.ContentID
	var buf []byte
	if opt.mode == duplicateMode && opt.deep {
		buf = make([]byte, 256<<10)
	}
	budget := previewLimit
	var folders media.RhythmFolders
	skip := func(path string, err error) {
		r.skipped++
		if r.firstError == "" {
			r.firstError = path + " · " + err.Error()
		}
	}
	add := func(t media.Summary, donor bool) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !donor && (!within(opt.target, t.Path) || opt.mode == transferMode && within(opt.root, t.Path)) {
			return nil
		}
		if !donor {
			if err := folders.Check(ctx, filepath.Dir(t.Path)); err != nil {
				skip(t.Path, err)
				return nil
			}
		}
		var rec media.Record
		var err error
		if donor {
			rec.Summary, rec.Tags, err = media.InspectFields(t.Path)
		} else if opt.mode == healthMode && (opt.deep || t.Format == "MP3" && t.Rate == 0) || t.Modified < 0 {
			rec, err = media.Read(t.Path)
			if err == nil && t.Modified >= 0 && rec.Stamp != t.Stamp {
				err = media.ErrChanged
			}
			rec.ID = t.ID
		} else {
			rec.Summary, rec.Tags, err = reader.Checked(ctx, t)
		}
		if err != nil {
			if opt.mode != healthMode || errors.Is(err, media.ErrChanged) {
				skip(t.Path, err)
				return ctx.Err()
			}
			rec = media.Record{Summary: t}
		}
		if rec.ExternalTags() {
			skip(t.Path, errors.New("独立标签或整碟镜像"))
			return nil
		}
		// Bound both retained text and the per-song index/report overhead.
		budget -= 1500 + len(t.Path) + len(rec.FileKey) + 4*(len(rec.Title)+len(rec.Artist)+len(rec.Album)) + len(rec.LibraryTitle)
		for _, k := range []string{"ISRC", "MUSICBRAINZ_ALBUMID", "MUSICBRAINZ_TRACKID", "MUSICBRAINZ_RELEASEGROUPID", "MUSICBRAINZ_RELEASETRACKID", "DISCOGS_RELEASE_ID", "ALBUMARTIST", "DATE"} {
			for _, s := range rec.Tags[k] {
				budget -= 4*len(s) + 16
			}
		}
		if budget < 0 {
			return errors.New("本次分析超过内存预算，请按目录或选区分批检查")
		}
		if opt.mode == healthMode {
			if err != nil {
				h.Unreadable(len(r.songs), err)
			} else {
				h.Check(len(r.songs), rec, opt.deep)
			}
			r.songs = append(r.songs, organize.Song{Summary: rec.Summary})
		} else {
			if buf != nil {
				d, e := media.CompareContent(ctx, rec.Summary, buf)
				if e != nil {
					skip(t.Path, e)
					return ctx.Err()
				}
				hashes = append(hashes, d)
			}
			r.songs = append(r.songs, organize.Identify(rec.Summary, rec.Tags))
		}
		return nil
	}
	if opt.mode == transferMode && opt.root == "" {
		return nil, errors.New("请选择存放旧音乐的来源目录")
	}
	seen := 0
	readPage := func(ids []int64) error {
		page, err := db.Page(ctx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			seen++
			tick("已检查", seen)
			t, ok := page[id]
			if !ok {
				skip(fmt.Sprint(id), media.ErrChanged)
				continue
			}
			if err := add(t, false); err != nil {
				return err
			}
		}
		return ctx.Err()
	}
	batch := make([]int64, 0, 128)
	if opt.mode == localPrintMode && opt.seed > 0 {
		batch = append(batch, opt.seed)
	}
	for id := range set.ids {
		if opt.mode == localPrintMode && id == opt.seed {
			continue
		}
		batch = append(batch, id)
		if len(batch) == cap(batch) {
			if err := readPage(batch); err != nil {
				return nil, err
			}
			batch = batch[:0]
		}
	}
	if len(batch) > 0 {
		if err := readPage(batch); err != nil {
			return nil, err
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	r.targets = len(r.songs)
	if r.targets == 0 {
		return nil, fmt.Errorf("当前范围没有可检查的目标文件。%s", first(r.firstError, "请确认新文件已加入曲库，且不在旧目录内。"))
	}
	var err error
	switch opt.mode {
	case healthMode:
		r.findings, err = h.Results(ctx)
	case localPrintMode:
		err = r.comparePrints(ctx, db, opt, budget, tick, skip)
	case duplicateMode:
		r.findings, err = organize.Duplicates(ctx, r.songs, hashes)
	case transferMode:
		err = library.WalkCollection(ctx, opt.root, func(path string, e error) error {
			if e != nil {
				skip(path, e)
				return nil
			}
			tick("已读取旧文件", len(r.songs)-r.targets)
			return add(media.Summary{Path: path}, true)
		})
		if err == nil && r.targets == len(r.songs) {
			return nil, fmt.Errorf("旧目录中没有可读取的歌曲。%s", r.firstError)
		}
		if err == nil {
			r.findings, err = organize.Transfers(ctx, r.songs, r.targets)
		}
	}
	if err != nil {
		return nil, err
	}
	for i, item := range r.findings {
		if _, ok := r.rows[item.Kind]; !ok {
			r.groups = append(r.groups, item.Kind)
		}
		r.rows[item.Kind] = append(r.rows[item.Kind], i)
	}
	// Keep high-confidence groups in a stable position across directory orders.
	if opt.mode != healthMode {
		order := []string{organize.Reliable, organize.FileCopies, organize.AudioCopies, organize.LikelyCopies, organize.Verify, organize.Releases, organize.Editions, organize.Unpaired}
		slices.SortFunc(r.groups, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
	}
	return r, ctx.Err()
}
