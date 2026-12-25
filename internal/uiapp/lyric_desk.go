package uiapp

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

// Only the expanded editor owns the sheet. Exit with "应用到草稿" to stage
// it together with any pre-existing tag and artwork edits.
type cueChange struct {
	index int
	cue   lyrics.Cue
}

type deskState struct {
	loaded    bool
	book      *lyrics.Sheet
	change    *cueChange
	row, word int
	revision  uint64
}
type cueAt struct {
	ms  int64
	row int
}
type lyricDesk struct {
	cancelSnapshot                            func()
	a                                         *App
	e                                         *editor
	book                                      *lyrics.Sheet
	file                                      *lyricFile
	before, after                             []deskState
	loaded                                    bool
	revision, serial                          uint64
	group                                     string
	last                                      time.Time
	initial                                   int
	order                                     []cueAt
	current, word, tick, redraw, playing      *ui.Signal[int]
	mode, search                              *ui.Signal[string]
	loop, follow, replace, adjust, sourceOpen *ui.Signal[bool]
	importing                                 *ui.Signal[*lyricImport]
	invalid                                   map[string]bool
	list                                      *ui.ListElement[int, int]
	searchInput                               *ui.TextInputElement
	matches                                   *ui.Memo[[]int]
}

func newDesk(a *App, e *editor, book *lyrics.Sheet) *lyricDesk {
	d := &lyricDesk{a: a, e: e, book: book,
		current: ui.NewSignal(0), word: ui.NewSignal(0), tick: ui.NewSignal(0), redraw: ui.NewSignal(0), playing: ui.NewSignal(-1),
		mode: ui.NewSignal(first(a.choices.LyricMode, "line")), search: ui.NewSignal(""), loop: ui.NewSignal(false), follow: ui.NewSignal(a.choices.Follow),
		adjust: ui.NewSignal(false), replace: ui.NewSignal(false), sourceOpen: ui.NewSignal(false), importing: ui.NewSignal[*lyricImport](nil), invalid: map[string]bool{},
	}

	if !d.main() && d.mode.Peek() == "voice" {
		d.mode.Set("line")
	}
	return d
}
func (a *App) openDesk(e *editor) {
	if e == nil || a.studio.Peek() != nil || a.current.Peek() != e {
		return
	}
	if a.writing.Peek() {
		a.c.Toast("请先等待写入完成")
		return
	}
	if a.querying.Peek() {
		a.c.Toast("曲库列表正在刷新，请稍后重试")
		return
	}
	tags := e.allTags()
	key := e.lyricKey.Peek()
	if key == "LYRICS:ECHO" && tags.First("LYRICS") != "" {
		key = lyrics.Main
	}
	base := e.fields.Peek()
	go func() {
		book, err := lyrics.OpenSheet(tags, e.record.Millis, key)
		a.c.Post(func() {
			if a.current.Peek() != e || a.studio.Peek() != nil || a.writing.Peek() {
				return
			}
			if err != nil {
				a.notice(err)
				a.tab.Set("lyrics")
				return
			}
			if e.fields.Peek() != base {
				a.c.Toast("歌曲内容已更改，请重新打开歌词")
				return
			}
			d := newDesk(a, e, book)
			d.initial = base
			d.reindex()
			if n := d.at(a.player.position()); n >= 0 {
				d.current.Set(n)
			}
			if key == lyrics.Word {
				d.mode.Set("word")
			}
			a.activateDesk(d)
		})
	}()
}
func (d *lyricDesk) main() bool {
	return d.book.Key == lyrics.Main || d.book.Key == lyrics.Word || d.book.Key == "LYRICS:ECHO"
}
func (d *lyricDesk) changed() bool {
	if d.file != nil {
		return d.revision != d.file.saved || len(d.invalid) > 0
	}
	return d.revision != 0 || len(d.invalid) > 0
}
func (d *lyricDesk) state(index int) deskState {
	state := deskState{row: d.current.Peek(), word: d.word.Peek(), revision: d.revision, loaded: d.loaded}
	if index >= 0 {
		// Words are copy-on-write. Retain just the edited cue and keep
		// the edit target independent of subsequent cursor movement.
		state.change = &cueChange{index, d.book.Cues[index]}
	} else {
		state.book = d.book
	}
	return state
}
func (d *lyricDesk) cue(i int) lyrics.Cue {
	if i >= 0 && i < len(d.book.Cues) {
		return d.book.Cues[i]
	}
	return lyrics.Cue{Start: -1}
}
func (d *lyricDesk) selected() lyrics.Cue { return d.cue(d.current.Peek()) }
func (d *lyricDesk) bounds() (int64, int64) {
	i := d.current.Peek()
	return d.cue(i).Start, d.book.EndAt(i)
}
func (d *lyricDesk) reindex() {
	d.order = d.order[:0]
	for i, c := range d.book.Cues {
		if c.Start >= 0 {
			d.order = append(d.order, cueAt{c.Start, i})
		}
	}
	slices.SortStableFunc(d.order, func(a, b cueAt) int { return cmp.Compare(a.ms, b.ms) })
	d.playing.Set(d.at(d.a.player.ms.Peek()))
}
func (d *lyricDesk) at(ms int64) int {
	j := sort.Search(len(d.order), func(i int) bool { return d.order[i].ms > ms })
	if j == 0 {
		return -1
	}
	return d.order[j-1].row
}

// remember records either an edit to a single cue or the old sheet
// before an atomic structural change. Callers replace, never modify,
// the arrays of a sheet stored in the history.
func (d *lyricDesk) remember(index int, group string) {
	now := time.Now()
	match := false
	if n := len(d.before); n > 0 && group != "" && group == d.group {
		last := d.before[n-1].change
		match = last != nil && last.index == index
	}
	if !match || now.Sub(d.last) > 850*time.Millisecond || len(d.after) > 0 {
		d.before = append(d.before, d.state(index))
		budget, keep := 48000, 0
		for i := len(d.before) - 1; i >= 0 && keep < 80; i-- {
			cost := 1
			if sheet := d.before[i].book; sheet != nil {
				cost = len(sheet.Cues)
			}
			if budget < cost && keep >= 2 {
				break
			}
			keep++
			budget -= cost
		}
		if len(d.before) > keep {
			d.before = slices.Delete(d.before, 0, len(d.before)-keep)
		}
		d.after = nil
		d.serial++
		d.revision = d.serial
	}
	d.group = group
	d.last = now
}

func (d *lyricDesk) replaceSheet(next *lyrics.Sheet) {
	d.remember(-1, "")
	d.book = next
}

func (d *lyricDesk) mark(timing, refresh bool) {
	if timing {
		d.reindex()
	}
	d.scheduleSnapshot()
	d.tick.Update(inc)
	if refresh {
		clear(d.invalid)
		d.redraw.Update(inc)
	}
}
func (d *lyricDesk) mutate(fn func(*lyrics.Sheet) error) bool {
	next := d.book.Clone()
	if err := fn(next); err != nil {
		d.a.notice(err)
		return false
	}
	d.replaceSheet(next)
	d.current.Set(min(d.current.Peek(), len(next.Cues)-1))
	d.word.Set(max(0, min(d.word.Peek(), len(d.selected().Words)-1)))
	d.mark(true, true)
	return true
}
func (d *lyricDesk) history(redo bool) {
	src, dst := &d.before, &d.after
	if redo {
		src, dst = dst, src
	}
	if len(*src) == 0 {
		return
	}
	state := (*src)[len(*src)-1]
	*src = slices.Delete(*src, len(*src)-1, len(*src))
	if edit := state.change; edit != nil {
		*dst = append(*dst, d.state(edit.index))
		d.book.Cues[edit.index] = edit.cue
	} else {
		*dst = append(*dst, d.state(-1))
		d.book = state.book
	}
	d.revision = state.revision
	d.loaded = state.loaded
	d.group = ""
	d.current.Set(state.row)
	d.word.Set(state.word)
	d.mark(true, true)
	d.visible(state.row)
}
func (d *lyricDesk) visible(i int) {
	d.a.c.Post(func() {
		if d.a.studio.Peek() == d && d.list != nil && d.list.Valid() && i >= 0 && i < len(d.book.Cues) {
			revealCue(d.list, i)
		}
	})
}
func (d *lyricDesk) selectRow(i int, seek, scroll bool) {
	if i < 0 || i >= len(d.book.Cues) {
		return
	}
	if d.current.Peek() != i {
		clear(d.invalid)
		d.group = ""
		d.current.Set(i)
		d.word.Set(0)
	}
	if seek && d.cue(i).Start >= 0 {
		d.a.player.seek(d.cue(i).Start)
	}
	if scroll {
		d.visible(i)
	}
}
func (d *lyricDesk) selectWord(j int, seek bool) {
	c := d.selected()
	if j >= 0 && j < len(c.Words) {
		d.group = ""
		clear(d.invalid)
		d.word.Set(j)
		if seek && c.Words[j].Start >= 0 {
			d.a.player.seek(c.Words[j].Start)
		}
	}
}
func (d *lyricDesk) back() {
	if !d.changed() {
		d.leave()
		return
	}
	q := &question{
		title: "保留这次歌词编辑？", detail: "应用到草稿后，可以回到歌曲继续编辑。",
		alternative: "放弃更改", chooseAlternative: d.leave,
		confirm: "应用到草稿", run: func() { d.apply(false) },
	}
	if d.file != nil {
		q.detail, q.confirm = "另存为新文件后返回曲库。", "另存为…"
		q.run = func() { d.saveSeparateCopy(true) }
	}
	d.a.prompt.Set(q)
}
func (d *lyricDesk) apply(save bool) {
	if d.file == nil && !d.changed() && (!save || d.e.patch.Empty()) {
		return
	}
	if d.file == nil && d.changed() && d.book.RebuildsTTML(d.book.Mode) {
		rev := d.revision
		d.a.ask("确认转换 TTML？", "本次结构或格式变化需要重建歌词，可能失去原布局、样式与专用标记。可以取消并先导出原文。", "继续应用", func() {
			if d.a.studio.Peek() == d && d.revision == rev {
				d.applyConfirmed(save)
			}
		})
		return
	}
	d.applyConfirmed(save)
}
func (d *lyricDesk) applyConfirmed(save bool) {
	a := d.a
	if d.file != nil {
		d.saveSeparate()
		return
	}
	if save && !a.canWrite() {
		return
	}
	if d.e != a.current.Peek() || a.writing.Peek() || d.e.fields.Peek() != d.initial {
		a.c.Toast("歌曲或草稿已更改，请先导出当前歌词")
		return
	}
	if len(d.invalid) != 0 {
		a.c.Toast("请检查标红的时间")
		return
	}
	if d.changed() {
		if loss := d.book.NamedLoss(); loss != "" {
			if strings.HasPrefix(d.book.Key, "SYLT:") {
				a.c.Toast("SYLT 不能保存" + loss + "，请导出 ECHO JSON 或移除该修改")
			} else {
				a.ask("当前格式不能保存"+loss, "可以将此命名轨改用 ECHO JSON 保存，原格式仍可从导出菜单另存。", "改用 ECHO JSON", func() {
					next := d.book.Clone()
					next.Mode = lyrics.EchoJSON
					d.replaceSheet(next)
					d.mark(false, true)
					d.apply(save)
				})
			}
			return
		}
		if i, err := d.book.Validate(d.book.Mode); err != nil {
			d.selectRow(i, false, true)
			a.notice(err)
			return
		}
		tags, err := d.book.Patch()
		if err != nil {
			a.notice(err)
			return
		}
		patch := media.Patch{Tags: tags}
		if err = patch.Validate(); err != nil {
			a.notice(err)
			return
		}
		if patch.Empty() {
			a.c.Toast("当前格式没有生成可写更改，已保留编辑。请检查格式或另行导出")
			return
		}
		a.apply(d.e, patch)
	}
	if d.main() {
		d.e.lyricKey.Set(lyrics.Main)
	}
	a.tab.Set("lyrics")
	d.leave()
	if save {
		a.save()
	}
}
func (d *lyricDesk) moveLine(ms int64) {
	d.nudge(ms, false)
}

// Fine keyboard adjustments share drag constraints and move the preceding
// end with a shared boundary. Only the affected cue enters undo history.
func (d *lyricDesk) nudge(ms int64, word bool) {
	if len(d.invalid) > 0 {
		d.a.c.Toast("请先修正标红的时间")
		return
	}
	i, j := d.current.Peek(), d.word.Peek()
	c := d.cue(i)
	if word && d.mode.Peek() == "word" && j >= 0 && j < len(c.Words) {
		from := c.Words[j].Start
		if from < 0 {
			d.a.c.Toast("请先标记这个字的开始时间")
			return
		}
		next, to := moveBoundary(c, d.book.EndAt(i), boundary{index: j, at: from}, from+ms)
		if from == to {
			return
		}
		c = next
	} else {
		next, err := c.Shift(ms)
		if err != nil {
			d.a.notice(err)
			return
		}
		c = next
	}
	d.follow.Set(false)
	d.remember(i, "")
	d.book.Cues[i] = c
	d.mark(true, false)
}
func (d *lyricDesk) stamp(end bool) {
	ms := d.a.player.position()
	row, j := d.current.Peek(), d.word.Peek()
	words := d.mode.Peek() == "word"
	d.follow.Set(false)
	d.loop.Set(false)
	ok := d.mutate(func(b *lyrics.Sheet) error {
		c := &b.Cues[row]
		if end {
			if c.Start < 0 || ms <= c.Start {
				return fmt.Errorf("请在本行开始之后标记结束时间")
			}
			if len(c.Words) > 0 {
				if ms <= c.Words[len(c.Words)-1].Start {
					return fmt.Errorf("请在最后一个字之后标记结束时间")
				}
				c.Words = slices.Clone(c.Words)
				c.Words[len(c.Words)-1].End = ms
			}
			c.End = ms
			return nil
		}
		if words {
			return c.StampWord(j, ms)
		}
		if c.Start < 0 {
			c.Start = ms
			return nil
		}
		return b.Shift(row, row+1, ms-c.Start)
	})
	if !ok || end {
		return
	}
	if words && j+1 < len(d.selected().Words) {
		d.selectWord(j+1, false)
		return
	}
	if row+1 < len(d.book.Cues) {
		d.selectRow(row+1, false, true)
	}
}
func (d *lyricDesk) matchRows() []int {
	query := strings.ToLower(strings.TrimSpace(d.search.Get()))
	if query == "" {
		return nil
	}
	d.tick.Get()
	var rows []int
	for i, c := range d.book.Cues {
		for _, v := range [...]string{c.Text, c.Translation, c.Roman, c.Kana} {
			if strings.Contains(strings.ToLower(v), query) {
				rows = append(rows, i)
				break
			}
		}
	}
	return rows
}

func (d *lyricDesk) find(next int) {
	if strings.TrimSpace(d.search.Peek()) == "" {
		focusSearch(d.searchInput, d.search)
		return
	}
	rows := ui.Untrack(d.matches.Get)
	if len(rows) == 0 {
		return
	}
	j, found := slices.BinarySearch(rows, d.current.Peek())
	if next < 0 {
		j--
	} else if found {
		j++
	}
	d.follow.Set(false)
	d.selectRow(rows[(j+len(rows))%len(rows)], false, true)
}
