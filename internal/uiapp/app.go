package uiapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/artwork"
	"meikotag/internal/echo"
	"meikotag/internal/library"
	"meikotag/internal/lyrics"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

type draft struct {
	view                   *library.DraftView
	filled                 string
	onDisk                 bool
	stamp                  media.Stamp
	revision               string
	patch                  media.Patch
	hasLyrics, lyricsKnown bool
}
type editor struct {
	lyricsOnly bool
	external   organize.Artwork
	record     media.Record
	patch      media.Patch
	cover      *ui.Signal[*ui.Bitmap]
	version    *ui.Signal[int]
	fields     *ui.Signal[int]
	sidecars   *ui.Signal[[]string]
	sidecarCtx context.Context
	receipt    media.Receipt
	stale      bool
	lyricKey   *ui.Signal[string]
	echo       []echo.Detail
}

func (e *editor) values(k string) []string {
	if v, ok := e.patch.Tags[k]; ok {
		return v
	}
	return e.record.Tags[k]
}
func (e *editor) allTags() media.Tags {
	t := e.record.Tags.Copy()
	for k, v := range e.patch.Tags {
		if len(v) > 0 {
			t[k] = v
		} else {
			delete(t, k)
		}
	}
	return t
}
func (e *editor) art() []byte {
	if e.patch.ChangeCover {
		return e.patch.Cover
	}
	return e.record.Cover
}
func (e *editor) hasLyrics() bool {
	for k, v := range e.patch.Tags {
		if media.IsOriginal(k) && len(v) != 0 {
			return true
		}
	}
	for k := range e.record.Tags {
		if media.IsOriginal(k) && len(e.values(k)) != 0 {
			return true
		}
	}
	return false
}
func (e *editor) track() media.Record {
	r := e.record
	r.Tags = e.allTags()
	r.Title = r.Tags.First("TITLE")
	r.Artist = strings.Join(r.Tags["ARTIST"], " / ")
	r.Album = r.Tags.First("ALBUM")
	r.Cover = e.art()
	r.HasCover = len(e.art()) > 0 || !e.patch.ChangeCover && e.record.HasCover
	r.HasLyrics = r.Tags.HasOriginal()
	return r
}

type question struct {
	title, detail, confirm string
	run                    func()
}
type App struct {
	choices         toolChoices
	mode            *ui.Signal[int]
	hideTips        *ui.Signal[bool]
	practice        *ui.Signal[bool]
	prefPending     func()
	prefSaved       map[string]string // prefLock protects the last successful snapshot
	updates         *updatePanel
	hideEcho        *ui.Signal[bool]
	work            *tagWorkbench
	journal         *draftJournal
	recovering      *workbenchCopy
	recoveryReady   *ui.Signal[bool]
	resumeCount     int
	initErr         error
	draftSeq        uint64
	qq, amll, smart *ui.Signal[bool]
	cell            *ui.Signal[cellTarget]
	submitCell      func(then func())
	plan            *ui.Signal[*reviewPlan]
	organizer       *ui.Signal[*organizer]
	past, future    []draftStep
	db              *library.Store
	ctx             context.Context
	close           context.CancelFunc
	win             *mygo.Window
	c               *ui.Context
	args            []string
	completion      *echoCompletion
	echoSaves       *echoReceipts
	online          onlineClient
	player          *playback
	thumbs          *artCache
	prefSeq         atomic.Uint64
	prefLock        sync.Mutex
	prefWrites      sync.WaitGroup
	reduceMotion    *ui.Signal[bool]
	loadSlots       chan struct{}

	ids                                                  *ui.Signal[library.Order]
	counts                                               *ui.Signal[library.Counts]
	diskCounts, draftDelta                               library.Counts
	draftIDs                                             []int64
	hiddenDrafts                                         map[int64]bool
	refreshOnLeave                                       int64
	snapshots                                            *ui.Signal[bool]
	filter, search, sort, tab                            *ui.Signal[string]
	desc, scanning, loading, dragging, writing, querying *ui.Signal[bool]
	active                                               *ui.Signal[int64]
	current                                              *ui.Signal[*editor]
	failure, status                                      *ui.Signal[string]
	list                                                 *ui.ListElement[int64, int64]
	searchField                                          *ui.TextInputElement
	focusResults                                         bool
	queryCancel, scanCancel, loadCancel                  context.CancelFunc
	querySeq, loadSeq                                    int
	revealTarget                                         int64
	reviewSeq                                            uint64
	rhythmID                                             int64
	opening                                              *media.Record
	pages                                                map[int64]*page
	epoch                                                *ui.Signal[int]
	dirty                                                *ui.Set[int64]
	checked                                              *selection
	drafts                                               map[int64]draft
	selectAll                                            *ui.Signal[bool]
	multi                                                *ui.Signal[bool]
	echoStart                                            echo.Source
	echoSelection                                        []int64
	selectedAnchor                                       int
	backup, auto, emptyOnly, pinyin                      *ui.Signal[bool]
	threshold, parallel                                  *ui.Signal[int]
	appearance                                           *appearance
	page                                                 *ui.Signal[appPage]
	help, quit                                           *ui.Signal[bool]
	prompt                                               *ui.Signal[*question]
	popMatch                                             *ui.Signal[*matchPanel]
	batch                                                *ui.Signal[*batchPanel]
	tableReview                                          *ui.Signal[*library.TablePreview]
	report                                               *ui.Signal[*jobReport]
	jobCancel                                            context.CancelFunc
	allowClose                                           bool
	openEcho                                             *ui.Signal[bool]
	timeEdit, conflict                                   *ui.Signal[*editor]
	compareAfterLoad                                     int64
	studio                                               *ui.Signal[*lyricDesk]
	lastEcho                                             *ui.Signal[bool]
}

func New(db *library.Store, args []string) *App {
	ctx, cancel := context.WithCancel(context.Background())
	b := ui.NewSignal[bool]
	str := ui.NewSignal[string]
	threshold, _ := strconv.Atoi(db.Preference("threshold"))
	threshold = match.Threshold(threshold)
	parallel, _ := strconv.Atoi(db.Preference("parallel"))
	if parallel < 1 || parallel > maxParallel {
		parallel = defaultParallel
	}
	a := &App{parallel: ui.NewSignal(parallel), db: db, ctx: ctx, close: cancel, args: args, online: match.NewClient(), openEcho: b(false), lastEcho: b(db.Preference("echoBatch") != ""),
		page:      ui.NewSignal(workspacePage),
		practice:  b(false),
		studio:    ui.NewSignal[*lyricDesk](nil),
		loadSlots: make(chan struct{}, 3), multi: b(false), selectedAnchor: -1, timeEdit: ui.NewSignal[*editor](nil), conflict: ui.NewSignal[*editor](nil),
		ids: ui.NewSignalFunc(library.Order{}, nil), counts: ui.NewSignal(library.Counts{}), active: ui.NewSignal(int64(0)), snapshots: b(false),
		filter: str("all"), search: str(""), sort: str(""), tab: str("tags"), desc: b(false),
		status: str(""), failure: str(""), current: ui.NewSignal[*editor](nil), scanning: b(false), loading: b(true), dragging: b(false), writing: b(false), querying: b(false),
		pages: make(map[int64]*page), epoch: ui.NewSignal(0), checked: newSelection(), dirty: ui.NewSet[int64](), drafts: map[int64]draft{}, selectAll: b(false),
		appearance: newAppearance(db.Preference), backup: b(db.Preference("backup") != "false"), auto: b(db.Preference("auto") == "true"), emptyOnly: b(db.Preference("emptyOnly") != "false"),
		pinyin:       b(db.Preference("preferPinyin") == "true"),
		reduceMotion: b(db.Preference("reduceMotion") == "true"),
		threshold:    ui.NewSignal(threshold), help: b(false), quit: b(false), prompt: ui.NewSignal[*question](nil),
		tableReview: ui.NewSignal[*library.TablePreview](nil), popMatch: ui.NewSignal[*matchPanel](nil), batch: ui.NewSignal[*batchPanel](nil), report: ui.NewSignal[*jobReport](nil),
	}
	a.journal = &draftJournal{store: db}
	sheet, remaining, initialErr := db.RecoveryHint()
	a.recoveryReady = b(sheet)
	a.resumeCount = remaining
	ids, err := db.DraftIDs()
	a.initErr = errors.Join(initialErr, err)
	for _, id := range ids {
		a.drafts[id] = draft{onDisk: true}
	}
	if len(ids) > 0 {
		a.dirty.Replace(ids...)
	}
	a.work = newWorkbench(db.Preference(viewSettingsKey))
	a.updates = newUpdatePanel(db.Preference)
	a.hideEcho = b(db.Preference("hideEcho") == "true")
	a.restoreChoices()
	a.plan = ui.NewSignal[*reviewPlan](nil)
	a.organizer = ui.NewSignal[*organizer](nil)
	a.cell = ui.NewSignal(cellTarget{})
	a.qq = b(db.Preference("qq") == "true")
	a.amll = b(db.Preference("amll") == "true")
	a.smart = b(db.Preference("smart") == "true")
	return a
}
func (a *App) Attach(w *mygo.Window) {
	a.win = w
	w.OnReadyToShow(func() {
		a.c.Post(func() {
			a.c.After(3*time.Second, func() {
				if a.ctx.Err() == nil && a.updates.auto.Peek() && !a.updates.checked {
					a.checkUpdate(true)
				}
			})
		})
	})
	if a.pinyin.Peek() {
		// TSF needs the window's text services to be initialized. Apply the
		// preference once, so manual switches during editing always win.
		w.OnReadyToShow(func() {
			a.c.Post(func() {
				if !preferPinyin() {
					a.c.Toast("微软拼音不可用，已沿用系统输入法")
				}
			})
		})
	}
	w.OnClose(func(e *mygo.CloseEvent) {
		if a.updates.phase.Peek() == installing {
			e.PreventDefault()
			if a.updates.background {
				// Wait for cleanup or an in-progress swap before resuming the
				// normal close path, including unsaved draft confirmation.
				a.updates.closeAfter = true
				a.updates.cancel()
				return
			}
			a.c.Toast("正在安装更新，请稍候或在「关于」中取消")
			return
		}
		if a.allowClose {
			return
		}
		if a.writing.Peek() {
			e.PreventDefault()
			if a.c != nil {
				a.c.Toast("正在写入，请在当前文件处理完成后退出")
			}
			return
		}
		desk := a.studio.Peek()
		if len(a.drafts) > 0 || desk != nil && desk.changed() {
			e.PreventDefault()
			w.Update(func() { a.quit.Set(true) })
		}
	})
	w.OnClosed(a.shutdown)
}
func (a *App) shutdown() {
	if a.journal != nil {
		a.journal.flush()
	}
	if a.prefPending != nil {
		a.savePrefs()
	}
	a.close()
	if a.player != nil {
		a.player.close()
	}
	a.prefWrites.Wait()
}
func (a *App) notice(e error) {
	if e != nil && !errors.Is(e, context.Canceled) {
		a.c.AddToast(ui.Toast{Title: e.Error(), Type: "error"})
	}
}
func (a *App) ask(title, detail, confirm string, fn func()) {
	a.prompt.Set(&question{title, detail, confirm, fn})
}

func (a *App) connect() {
	a.c = ui.Current()
	a.watchChoices()
	a.syncMotion()
	a.applyTheme()
	a.appearance.wall.surface = ui.NewMemo(a.wallSurface)
	a.restoreWallpaper()
	a.player = newPlayback(a)
	a.thumbs = newArtCache(a)
	ui.Watch(a.active.Get, func(id, previous int64) {
		if previous != 0 && previous == a.refreshOnLeave && id != previous && !a.querying.Peek() {
			a.refresh(0, false)
		}
		if a.rhythmID != 0 && previous == a.rhythmID && id != previous {
			a.rhythmID = 0
			a.clearChecks()
			a.refresh(0, false)
		}
		a.load(id)
	})
	ui.Watch(func() *editor {
		if tab := a.tab.Get(); tab == "lyrics" || tab == "preview" || a.studio.Get() != nil {
			return a.current.Get()
		}
		return nil
	}, func(e, _ *editor) { a.findSidecars(e) })
	ui.Watch(func() library.Query {
		return library.Query{Text: a.search.Get(), Filter: a.filter.Get(), Sort: a.sort.Get(), Desc: a.desc.Get()}
	}, func(q, previous library.Query) {
		// An explicit audio file will refresh and reveal its own row when
		// indexed. Don't decode an unrelated first track while it opens.
		if previous == (library.Query{}) && (a.completion != nil || len(a.args) == 1 && media.Supported(a.args[0])) {
			return
		}
		a.focusResults = false
		if q.Filter != previous.Filter || q.Text != previous.Text {
			a.clearChecks()
		} else {
			a.selectedAnchor = -1
		}
		delay := time.Duration(0)
		if q.Text != "" && q.Text != previous.Text {
			delay = 145 * time.Millisecond
		}
		a.refresh(delay, true)
	})
	ui.OnCleanup(a.shutdown)
	a.journal.notify = func(e error) {
		if a.ctx.Err() == nil {
			a.c.Post(func() { a.notice(e) })
		}
	}
	if a.initErr != nil {
		a.notice(a.initErr)
	}
	if a.recoveryReady.Peek() {
		a.c.Post(func() { a.c.ToastAction("有未完成的歌词编辑", "恢复工作台", a.restoreWorkbench) })
	}
	if n := len(a.drafts); n > 0 {
		a.c.Post(func() {
			a.c.ToastAction("已恢复 "+count(n)+" 首草稿", "查看", func() { a.search.Set(""); a.filter.Set("dirty") })
		})
	}
	if n := a.resumeCount; n > 0 {
		a.c.Post(func() {
			if a.ctx.Err() == nil && !a.writing.Peek() {
				a.c.ToastAction(fmt.Sprintf("上次还有 %s 首未处理", count(n)), "查看任务", a.reopenReport)
			}
		})
	}
	if a.completion != nil {
		a.c.Post(a.openEchoSelection)
	} else if len(a.args) != 0 {
		a.c.Post(func() { a.importSources(a.args, true) })
	}
}

func (a *App) refresh(delay time.Duration, reset bool) {
	a.refreshTo(delay, reset, a.revealTarget)
}
func (a *App) refreshTo(delay time.Duration, reset bool, target int64) {
	a.refreshAndOpen(delay, reset, target, nil)
}
func (a *App) refreshAndOpen(delay time.Duration, reset bool, target int64, record *media.Record) {
	if a.queryCancel != nil {
		a.queryCancel()
	}
	a.querySeq++
	seq := a.querySeq
	selected := a.active.Peek()
	ctx, cancel := context.WithCancel(a.ctx)
	a.queryCancel = cancel
	q := library.Query{Text: a.search.Peek(), Filter: a.filter.Peek(), Sort: a.sort.Peek(), Desc: a.desc.Peek()}
	a.refreshOnLeave = 0
	q.RevealRhythm = a.rhythmID
	scope := a.work.scope.Peek()
	if scope != nil && target != 0 && scope.ids.Index(target) < 0 {
		a.work.scope.Set(nil)
		a.work.selectScope = nil
		a.clearChecks()
		scope = nil
	}
	var sortedSource fieldSource
	if strings.HasPrefix(q.Sort, "field/") {
		sortedSource = a.fieldSource()
	}
	if a.draftIDs == nil && len(a.drafts) != 0 {
		a.draftIDs = a.dirty.PeekKeys()
	}
	dirty := a.draftIDs
	views, restore := a.listDrafts(q)
	a.querying.Set(true)
	go func() {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		var recovered map[int64]*library.DraftView
		var err error
		if len(restore) > 0 {
			recovered, err = a.db.DraftViews(ctx, restore)
			for _, view := range recovered {
				views = append(views, view)
			}
		}
		var result library.Results
		if err == nil {
			result, err = a.db.QueryWithDrafts(ctx, q, dirty, views...)
		}
		if err == nil && scope != nil {
			result.IDs, err = result.IDs.Restrict(ctx, scope.ids)
		}
		if err == nil && sortedSource.db != nil {
			result.IDs, err = sortedSource.orderByField(ctx, result.IDs, strings.TrimPrefix(q.Sort, "field/"), q.Desc)
		}
		if ctx.Err() != nil {
			return
		}
		row, selectedRow := -1, -1
		if target != 0 {
			row = result.IDs.Index(target)
		}
		if row < 0 && selected != 0 {
			selectedRow = result.IDs.Index(selected)
		}
		// Preload the page we will reveal. A file drop or a sort can
		// land far from the beginning of the result.
		start := 0
		if row >= 0 {
			start = row / pageSize * pageSize
		} else if reset && selectedRow >= 0 {
			start = selectedRow / pageSize * pageSize
		}
		var initialPage map[int64]media.Summary
		var peers map[int64]string
		if result.IDs.Len() > 0 && err == nil && ctx.Err() == nil {
			initialPage, peers, err = a.db.DisplayPage(ctx, result.IDs.Copy(start, min(start+pageSize, result.IDs.Len())))
		}
		if ctx.Err() != nil {
			return
		}
		a.c.Post(func() {
			if seq != a.querySeq {
				return
			}
			a.loading.Set(false)
			a.querying.Set(false)
			a.revealTarget = 0
			if err != nil {
				a.notice(err)
				return
			}
			old := a.active.Peek()
			for _, p := range a.pages {
				p.release()
			}
			a.pages = make(map[int64]*page)
			if len(initialPage) > 0 {
				a.pages[result.IDs.At(start)] = &page{data: ui.NewSignalFunc(initialPage, nil), peers: peers, last: time.Now()}
			}
			if result.IDs.Len() != a.ids.Peek().Len() {
				// Do not expand "select all" to newly scanned tracks, or
				// retain selections which have left a filtered result.
				if a.selectAll.Peek() || result.IDs.Len() < a.ids.Peek().Len() {
					a.clearChecks()
				}
				a.selectedAnchor = -1
			}
			a.ids.Set(result.IDs)
			a.prepareEchoCompletion(scope, result.IDs)
			if scope != nil && a.work.selectScope == scope {
				a.work.selectScope = nil
				a.clearChecks()
				a.multi.Set(true)
				a.selectAll.Set(result.IDs.Len() > 0)
			}
			a.epoch.Update(inc)
			a.snapshots.Set(result.HasSnapshots)
			a.setHiddenDrafts(result.HiddenDrafts)
			for id, view := range recovered {
				if d := a.drafts[id]; d.onDisk && d.view == nil {
					d.view, d.hasLyrics, d.lyricsKnown = view, view.Track.HasLyrics, true
					a.replaceDraft(id, d)
				}
			}
			a.setCounts(result.Counts)
			if row >= 0 {
				a.opening = record
				if old == target {
					a.load(target)
				} else {
					a.active.Set(target)
				}
				// The virtual list needs to see the new ID slice before scrolling.
				a.c.Post(func() {
					if seq == a.querySeq && a.active.Peek() == target && a.list != nil && a.list.Valid() {
						a.list.ScrollTo(row, s.Center)
					}
				})
				return
			}
			if old != selected {
				selectedRow = result.IDs.Index(old)
			}
			if result.IDs.Len() == 0 {
				a.active.Set(0)
			} else if old == 0 || selectedRow < 0 {
				a.active.Set(result.IDs.At(0))
			}
			if reset || a.focusResults {
				a.c.Post(func() {
					if seq != a.querySeq {
						return
					}
					if a.focusResults && a.searchField != nil && a.searchField.Valid() && ui.Untrack(a.searchField.Focused) {
						a.openResults()
					} else if reset {
						a.showTrack(a.active.Peek(), false)
					}
					a.focusResults = false
				})
			}
		})
	}()
}

var largeArtwork = make(chan struct{}, 1)

func decode(data []byte, size int) *ui.Bitmap {
	return decodeFor(context.Background(), data, size)
}
func decodeFor(ctx context.Context, data []byte, size int) *ui.Bitmap {
	if len(data) == 0 || ctx.Err() != nil {
		return nil
	}
	kind, cfg, e := media.CoverInfo(data)
	if e != nil {
		return nil
	}
	// Some decoders allocate a full RGBA image before shrinking it.
	if cfg.Width*cfg.Height > 4_000_000 {
		select {
		case largeArtwork <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
		defer func() { <-largeArtwork }()
		if ctx.Err() != nil {
			return nil
		}
	}
	if kind == "image/jpeg" && max(cfg.Width, cfg.Height) >= size*2 {
		if img := artwork.JPEG(data, cfg.Width, cfg.Height, size); img != nil {
			return ui.NewBitmap(img)
		}
	}
	if max(cfg.Width, cfg.Height) > size && (kind == "image/webp" || kind == "image/gif") {
		if img := artwork.Thumbnail(data, size); img != nil {
			return ui.NewBitmap(img)
		}
		return nil
	}
	b, _ := ui.DecodeBitmapScaled(data, size)
	return b
}
func (a *App) load(id int64) {
	if a.cell.Peek().id != id {
		a.cell.Set(cellTarget{})
	}
	opened := a.opening
	a.opening = nil
	a.thumbs.cancelActive()
	if a.loadCancel != nil {
		a.loadCancel()
	}
	resume := a.player.auditionID == id && id != 0
	a.player.reset()
	if resume {
		a.player.auditionID = id
	}
	complete := a.completion != nil && a.completion.single == id && id != 0
	if a.completion != nil && a.completion.single != 0 {
		a.completion = nil
	}
	a.loadSeq++
	seq := a.loadSeq
	// Retain list labels but release large recovered text and cover buffers
	// as soon as their editor goes away. Re-open from the durable journal.
	if previous := a.current.Peek(); previous != nil {
		key := previous.record.ID
		if old := a.drafts[key]; old.onDisk {
			small := media.Tags{}
			for _, k := range []string{"TITLE", "ARTIST", "ALBUM"} {
				if v, ok := old.patch.Tags[k]; ok {
					small[k] = v
				}
			}
			old.patch = media.Patch{Tags: small}
			a.drafts[key] = old
		}
	}
	a.current.Set(nil)
	a.failure.Set("")
	if id == 0 {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.loadCancel = cancel
	d, edited := a.drafts[id]
	withEcho := !a.hideEcho.Peek()
	go func() {
		select {
		case <-ctx.Done():
			return
		case a.loadSlots <- struct{}{}:
		}
		defer func() { <-a.loadSlots }()
		if ctx.Err() != nil {
			return
		}
		t, err := a.db.Track(id)
		if err == nil && d.onDisk {
			d, err = a.readDraft(ctx, id)
			d.onDisk = true
		}
		var r media.Record
		if err == nil && ctx.Err() == nil {
			// An external editor may have saved the song between indexing
			// and selection. Reuse the opened record only while it is fresh.
			if opened != nil && opened.ID == id && opened.Path == t.Path && opened.Stamp == t.Stamp {
				if stamp, e := media.FileStamp(t.Path); e == nil && stamp == opened.Stamp && (opened.CacheToken() == "" || media.SameToken(t.Path, opened.CacheToken())) {
					r = *opened
				}
			}
			if r.Path == "" {
				r, err = media.Read(t.Path)
			}
			r.ID = id
			r.LibraryTitle = t.LibraryTitle
		}
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, os.ErrNotExist) && t.ID != 0 {
			if e := a.db.MarkMissing(ctx, []int64{id}, true); e == nil {
				if counts, _, e := a.db.Statistics(ctx); e == nil {
					a.c.Post(func() {
						if seq == a.loadSeq {
							a.setCounts(counts)
						}
					})
				}
			}
		} else if err == nil && a.db.IsMissing(ctx, id) {
			if e := a.db.MarkMissing(ctx, []int64{id}, false); e == nil {
				a.c.Post(func() {
					if seq == a.loadSeq {
						a.refresh(0, false)
					}
				})
			}
		}
		var receipt media.Receipt
		var details []echo.Detail
		var updated bool
		var counts library.Counts
		var provisional bool
		var refreshed bool
		if err == nil {
			receipt, _ = a.db.Receipt(t.Path)
			if receipt.After != r.Stamp {
				receipt = media.Receipt{}
			}
			if ctx.Err() == nil {
				if withEcho {
					details = a.db.EchoDetails(ctx, id)
				}
				if ctx.Err() == nil && (t.Stamp != r.Stamp || t.HasLyrics != r.HasLyrics || t.Title != r.Title || t.Artist != r.Artist || t.Album != r.Album || t.HasCover != r.HasCover) {
					summary := r.Summary
					updated = a.db.UpdateProbe(ctx, t, summary) == nil
					if updated {
						t = summary
						var statErr error
						counts, provisional, statErr = a.db.Statistics(ctx)
						refreshed = statErr == nil
					}
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		a.c.Post(func() {
			if seq != a.loadSeq || a.active.Peek() != id {
				return
			}
			if err != nil {
				a.player.auditionID = 0
				a.failure.Set(err.Error())
				if a.recovering != nil && a.recovering.TrackID == id {
					a.openRecovered(a.recovering, nil)
				}
				return
			}
			if header, ok := a.drafts[id]; ok && header.onDisk {
				header.stamp, header.revision = d.stamp, d.revision
				a.drafts[id] = header
			}
			mutable := d.patch
			mutable.Tags = d.patch.Tags.Copy()
			e := &editor{record: r, patch: mutable, version: ui.NewSignal(0), fields: ui.NewSignal(0), cover: ui.NewSignal[*ui.Bitmap](nil), receipt: receipt, sidecars: ui.NewSignalFunc([]string(nil), nil), stale: edited && (d.stamp != r.Stamp || d.revision != "" && d.revision != r.Revision)}
			e.lyricsOnly = id == a.rhythmID
			e.sidecarCtx = ctx
			e.lyricKey = ui.NewSignal(e.lyricLane(a.mode.Peek() == simpleMode))
			if !a.hideEcho.Peek() {
				e.echo = details
			}
			if edited && !d.lyricsKnown {
				d.hasLyrics, d.lyricsKnown = e.hasLyrics(), true
				a.replaceDraft(id, d.projected(r.Summary))
			}
			a.thumbs.showActive(e)
			a.current.Set(e)
			if complete && !e.stale {
				a.startMatch(match.All)
			}
			if !withEcho && !a.hideEcho.Peek() {
				a.reloadEchoDetails(e)
			}
			if a.compareAfterLoad == id {
				a.compareAfterLoad = 0
				if e.stale {
					a.conflict.Set(e)
				}
			}
			if a.recovering != nil && a.recovering.TrackID == id {
				a.openRecovered(a.recovering, e)
			}
			if a.player.auditionID == id {
				a.player.auditionID = 0
				if a.studio.Peek() == nil {
					a.player.toggle()
				}
			}
			if updated {
				if refreshed && counts.All == a.counts.Peek().All {
					a.setCounts(counts)
					a.snapshots.Set(provisional)
				}
				for _, pg := range a.pages {
					m := pg.data.Peek()
					if _, ok := m[id]; ok {
						m[id] = t
						pg.data.Set(m)
					}
				}
			}
			if r.HasCover {
				return
			}
			go func() {
				select {
				case <-ctx.Done():
					return
				case <-time.After(160 * time.Millisecond):
				}
				if pic, err := organize.FolderCover(ctx, r.Path); err == nil && ctx.Err() == nil {
					a.c.Post(func() {
						if a.current.Peek() == e && ctx.Err() == nil {
							e.external = pic
							if !e.patch.ChangeCover {
								a.thumbs.showActive(e)
							}
						}
					})
				}
			}()
		})
	}()
}

func (a *App) importPaths(paths []string) {
	a.importSources(paths, false)
}

func (a *App) importSources(paths []string, startup bool) {
	if len(paths) == 0 {
		return
	}
	if a.work.dropArt != nil && !startup {
		a.work.dropArt(paths)
		return
	}
	if d := a.studio.Peek(); d != nil {
		d.drop(paths)
		return
	}
	if e := a.current.Peek(); e != nil && len(paths) > 1 && !slices.ContainsFunc(paths, func(path string) bool { return !lyrics.Supported(path) }) {
		if len(paths) > len(lyrics.Extensions) {
			a.c.Toast("请拖入一首歌曲的歌词文件")
			return
		}
		a.importCompanions(e, paths)
		return
	}
	if len(paths) > 0 && !slices.ContainsFunc(paths, func(path string) bool {
		ext := strings.ToLower(filepath.Ext(path))
		return ext != ".tsv" && ext != ".csv"
	}) {
		if a.hideEcho.Peek() {
			a.c.Toast("已在偏好设置中关闭标签表导入")
			return
		}
		a.tableFiles(paths, false, false)
		return
	}
	if len(paths) == 1 {
		if lyrics.Supported(paths[0]) && (a.current.Peek() == nil || a.loading.Peek()) {
			a.openLyricFile(paths[0])
			return
		}
		ext := strings.ToLower(filepath.Ext(paths[0]))
		if e := a.current.Peek(); e != nil {
			if lyrics.Supported(paths[0]) {
				a.importLyrics(e, paths[0], "")
				return
			}
			if slices.Contains([]string{".jpg", ".jpeg", ".png", ".webp", ".gif"}, ext) {
				a.readArt(e, paths[0])
				return
			}
		}
	}
	if a.scanning.Peek() || a.writing.Peek() {
		a.c.Toast("请先等待当前任务完成，或在状态栏停止")
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.scanCancel = cancel
	a.scanning.Set(true)
	a.status.Set("正在查找音乐…")
	a.clearChecks()
	a.filter.Set("all")
	a.search.Set("")
	go func() {
		defer cancel()
		last := time.Time{}
		p, opened, err := a.db.OpenForEdit(ctx, paths, func(p library.Progress) {
			update := time.Since(last) > 1100*time.Millisecond && p.Stored > 0 && (p.Seen > 1 || len(paths) > 1 || !media.Supported(paths[0]))
			if update {
				last = time.Now()
			}
			a.c.Post(func() {
				a.status.Set(fmt.Sprintf("扫描 %s 首  ·  已索引 %s  ·  跳过 %s", count(p.Seen), count(p.Stored), count(p.Skipped)))
				if update && !a.querying.Peek() {
					a.refresh(0, false)
				}
			})
		})
		a.c.Post(func() {
			a.scanning.Set(false)
			a.status.Set("")
			var target int64
			if err == nil && len(paths) == 1 && media.Supported(paths[0]) && p.Seen == 1 && p.Failed == 0 && a.filter.Peek() == "all" && a.search.Peek() == "" {
				target = p.FirstID
			}
			a.rhythmID = 0
			if p.ManualRhythm && target != 0 {
				a.rhythmID = target
				a.tab.Set("lyrics")
			}
			a.refreshAndOpen(0, false, target, opened)
			// The visible editor confirms an explicit launch. A timed toast
			// would wake the idle renderer just to remove itself four seconds
			// later. Keep drop, scan, cancellation and failure feedback.
			if startup && target != 0 && opened != nil {
				return
			}
			summary := fmt.Sprintf("已索引 %s 首，跳过 %s 首", count(p.Stored), count(p.Skipped))
			if p.ManualRhythm {
				summary = "已临时打开音游歌曲，仅支持歌词补全"
			} else if p.Blocked > 0 {
				summary = fmt.Sprintf("已索引 %s 首，已屏蔽 %s 个音游路径", count(p.Stored), count(p.Blocked))
			} else if p.Seen == 0 {
				summary = "没有找到支持的音乐文件"
			}
			if p.Moved > 0 {
				summary += fmt.Sprintf(" · 已跟随改名 %d 首", p.Moved)
			}
			if p.Lost > 0 {
				summary += fmt.Sprintf(" · 文件缺失 %d 首", p.Lost)
			}
			if errors.Is(err, context.Canceled) {
				summary = "已停止扫描 · " + summary
			} else if err != nil {
				a.notice(err)
				return
			}
			if p.Failed > 0 {
				a.c.AddToast(ui.Toast{Title: summary + fmt.Sprintf("，%d 个失败", p.Failed), Description: p.LastError})
			} else {
				a.c.Toast(summary)
			}
		})
	}()
}
func (a *App) pick(dir bool) {
	opts := mygo.OpenDialogOptions{Parent: a.win, Title: "添加音乐文件", Multiple: true, Directory: dir}
	if dir {
		opts.Title = "选择音乐文件夹"
	} else {
		opts.Filters = []mygo.FileFilter{{Name: "音乐文件", Extensions: media.Extensions}}
	}
	paths, err := mygo.Dialog.Open(opts)
	if err != nil {
		a.notice(err)
		return
	}
	a.importPaths(paths)
}
func (a *App) chooseFile(title string, exts []string) string {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: title, Filters: []mygo.FileFilter{{Name: title, Extensions: exts}, {Name: "全部文件", Extensions: []string{"*"}}}})
	if err != nil {
		a.notice(err)
	}
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}
