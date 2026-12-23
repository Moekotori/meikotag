package uiapp

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/organize"
)

const (
	filtersMode     = "filters"
	actionsMode     = "rules"
	columnsMode     = "columns"
	artworkMode     = "artwork"
	albumCoverMode  = "album-cover"
	viewSettingsKey = "tagWorkbenchV1"
)

func modeLabel(mode string) string {
	switch mode {
	case filtersMode:
		return "组合筛选"
	case actionsMode:
		return "批量规则"
	case columnsMode:
		return "自定义列"
	case artworkMode:
		return "批量封面"
	case albumCoverMode:
		return "专辑封面"
	}
	return mode
}

// v0.1.1 stored translated names. Keep this mapping independent of future UI copy.
func (v *recipe) UnmarshalJSON(data []byte) error {
	type wireRecipe recipe
	if err := json.Unmarshal(data, (*wireRecipe)(v)); err != nil {
		return err
	}
	switch v.Mode {
	case "组合筛选":
		v.Mode = filtersMode
	case "批量规则":
		v.Mode = actionsMode
	case "自定义列":
		v.Mode = columnsMode
	}
	return nil
}

type recipe struct {
	Name, Mode string
	Rules      organize.Rules
	Columns    []string
}
type viewSettings struct {
	Saved            []recipe
	Columns          []string
	SkipInstrumental bool
}

type tagWorkbench struct {
	config                viewSettings
	encoded               string
	encodedSkip           bool
	saving                *recipe
	dialog                *ui.Signal[*sheetRequest]
	pictures              *ui.Signal[*editor]
	dropArt               func([]string)
	scope                 *ui.Signal[*resultScope]
	columns               *ui.Signal[*columnLayout]
	part                  *ui.Signal[int]
	fields                *library.FieldReader
	selectScope           *resultScope
	lastRules, lastFilter recentRecipe
}

type resultScope struct {
	ids        library.Order
	label      string
	filter     *recipe
	base       library.Order
	skipped    int
	firstError string
}
type sheetRequest struct {
	art       *artworkSettings
	backBatch *batchPanel
	initial   recipe
	ids       []int64
	base      library.Order
}
type columnLayout struct{ keys []string }

func newWorkbench(raw string) *tagWorkbench {
	w := &tagWorkbench{fields: library.NewFieldReader(), dialog: ui.NewSignal[*sheetRequest](nil), scope: ui.NewSignal[*resultScope](nil), columns: ui.NewSignal[*columnLayout](nil), part: ui.NewSignal(0)}
	w.pictures = ui.NewSignal[*editor](nil)
	if len(raw) > 0 && len(raw) <= 1<<20 {
		var config viewSettings
		if json.Unmarshal([]byte(raw), &config) == nil && len(config.Saved) <= 48 {
			w.config.SkipInstrumental = config.SkipInstrumental
			for _, v := range config.Saved {
				if validRecipe(v) {
					w.config.Saved = append(w.config.Saved, v)
				}
			}
			if validColumns(config.Columns) {
				w.config.Columns = config.Columns
				w.columns.Set(&columnLayout{config.Columns})
			}
		}
	}
	return w
}
func validColumns(keys []string) bool {
	if len(keys) == 0 || len(keys) > 12 {
		return false
	}
	for i, k := range keys {
		if k == "TITLE" || k == "ARTIST" || k == "" || slices.Contains(keys[:i], k) || organize.FieldKey(k) != k {
			return false
		}
		if _, err := (organize.Filter{Rows: []organize.Condition{{Field: k, Op: "set"}}}).Compile(); err != nil {
			return false
		}
	}
	return true
}
func validRecipe(v recipe) bool {
	if v.Name == "" || utf8.RuneCountInString(v.Name) > 32 || len(v.Rules.Steps) > organize.MaxActions || len(v.Rules.Where.Rows) > organize.MaxConditions {
		return false
	}
	switch v.Mode {
	case filtersMode:
		_, err := v.Rules.Where.Compile()
		return len(v.Rules.Where.Rows) > 0 && err == nil
	case actionsMode:
		_, err := v.Rules.Compile()
		return err == nil
	case columnsMode:
		return validColumns(v.Columns)
	}
	return false
}

type recentRecipe struct {
	recipe
	encoded string
}

func (r *recentRecipe) set(v recipe) {
	r.recipe = v
	r.encoded = ""
	if data, err := json.Marshal(v); err == nil && len(data) <= 128<<10 {
		r.encoded = string(data)
	}
}

func (w *tagWorkbench) encode() string {
	if w.encoded == "" || w.encodedSkip != w.config.SkipInstrumental {
		b, _ := json.Marshal(w.config)
		w.encoded = string(b)
		w.encodedSkip = w.config.SkipInstrumental
	}
	return w.encoded
}

func (w *tagWorkbench) removeRecipe(v recipe) {
	w.config.Saved = slices.DeleteFunc(w.config.Saved, func(x recipe) bool { return x.Mode == v.Mode && x.Name == v.Name })
	w.encoded = ""
	if w.saving != nil && w.saving.Mode == v.Mode && w.saving.Name == v.Name {
		w.saving = nil
	}
}

func (a *App) saveRecipe(v recipe) bool {
	w := a.work
	v.Name = strings.TrimSpace(v.Name)
	if !validRecipe(v) {
		a.c.Toast("请填写 1–32 字的预设名，并检查所选内容")
		return false
	}
	items := slices.Clone(w.config.Saved)
	idx := slices.IndexFunc(items, func(x recipe) bool { return x.Mode == v.Mode && strings.EqualFold(x.Name, v.Name) })
	if idx < 0 {
		items = append(items, v)
	} else {
		items[idx] = v
	}
	updated := w.config
	updated.Saved = items
	data, err := json.Marshal(updated)
	if err != nil || len(items) > 48 || len(data) > 980<<10 {
		a.c.Toast("预设空间不足，请移除不再需要的预设")
		return false
	}
	w.config = updated
	w.encoded = string(data)
	w.encodedSkip = updated.SkipInstrumental
	w.saving = &v
	a.savePrefs()
	return true
}

func (a *App) openSheet(mode string) {
	if a.querying.Peek() || a.writing.Peek() || a.scanning.Peek() {
		a.c.Toast("请等待当前任务结束")
		return
	}
	w := a.work
	req := &sheetRequest{initial: recipe{Mode: mode}, base: a.ids.Peek()}
	switch mode {
	case columnsMode:
		req.initial.Columns = slices.Clone(w.config.Columns)
		if len(req.initial.Columns) == 0 {
			req.initial.Columns = albumColumns()
		}
	case filtersMode:
		if w.lastFilter.Mode == mode {
			req.initial = w.lastFilter.recipe
		}
		if s := w.scope.Peek(); s != nil && s.filter != nil {
			req.base = s.base
			req.initial = *s.filter
		} else if a.multi.Peek() && ui.Untrack(a.numChecked) > 0 {
			req.base = library.IDs(a.selectedIDs())
		}
		if len(req.initial.Rules.Where.Rows) == 0 {
			req.initial.Rules.Where.Rows = []organize.Condition{{Field: "ALBUMARTIST", Op: "empty"}}
		}
	case actionsMode, artworkMode:
		req.ids = slices.Collect(a.selectionSnapshot(true).ids)
		if len(req.ids) == 0 {
			a.c.Toast("请先选择要处理的歌曲")
			return
		}
		if w.lastRules.Mode == mode {
			req.initial = w.lastRules.recipe
		}
		if mode == actionsMode && len(req.initial.Rules.Steps) == 0 {
			req.initial.Rules.Steps = []organize.Action{{Field: "ALBUMARTIST", Op: "copyEmpty", From: "ARTIST"}}
		}
	}
	w.dialog.Set(req)
}
func albumColumns() []string {
	return []string{"DISCNUMBER", "TRACKNUMBER", "ALBUM", "ALBUMARTIST", "DATE", "LABEL", "ISRC"}
}

func (a *App) sheetDialog(req *sheetRequest, panel ui.Element) {
	switch req.initial.Mode {
	case columnsMode:
		a.columnsDialog(req, panel)
	case artworkMode:
		a.artworkDialog(req, panel)
	default:
		a.rulesDialog(req, panel)
	}
}
