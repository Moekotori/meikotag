package uiapp

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/artwork"
	"meikotag/internal/echo"
	"meikotag/internal/lyrics"
	"meikotag/internal/match"
)

// Store tool defaults, never the selected songs, file contents, or a
// previous confirmation. An explicit command may still override a default.
const choicesKey = "toolChoicesV1"

const (
	simpleMode = iota
	advancedMode
)

type toolChoices struct {
	Quick                                                       quickTags
	Mode                                                        int
	HideTips                                                    bool
	Sort, Tab, ThemeFamily                                      string
	Desc                                                        bool
	ColumnPart                                                  int
	MatchScope, BatchSource, BatchScope                         string
	Routes                                                      match.Routes
	BatchEmpty, EditEmpty                                       *bool
	AlbumSource, Region                                         string
	AlbumArt, AlbumEmpty, PasteEmpty, ExtractEmpty, FolderEmpty bool
	ExportWords, ExportArt                                      bool
	ExportFormat, ExportDir                                     string
	RenamePattern, ExtractPattern, PlaylistDir                  string
	RenameConditional                                           bool
	Start, Disc                                                 string
	ByDisc, Totals                                              bool
	Adjust                                                      artwork.Adjustments
	Smaller, MissingArt                                         bool
	LyricMode, ReplaceLane                                      string
	Follow, ByIndex, OffsetAll, OnlyProblems                    bool
	ReviewTab                                                   int
	EchoPath, EchoScope                                         string
	EchoAnalysisWorkers                                         int
}

func loadChoices(raw string, columns []string) toolChoices {
	defaults := toolChoices{
		Quick: defaultQuickTags,
		Tab:   "tags", ThemeFamily: "全部", MatchScope: match.All, BatchSource: webSource, BatchScope: match.All,
		AlbumSource: match.ITunes, Region: "JP", FolderEmpty: true,
		ExportWords: true, ExportArt: true, ExportFormat: "原文",
		Start: "1", Disc: "1", ByDisc: true, LyricMode: "line", ReplaceLane: lyrics.Main,
		Adjust: artwork.Adjustments{Longest: 1200, Quality: 90}, Smaller: true,
	}
	c := defaults
	if raw == "" || len(raw) > 128<<10 || json.Unmarshal([]byte(raw), &c) != nil {
		return defaults
	}
	for i, q := range c.Quick {
		if !q.valid() {
			c.Quick[i] = defaults.Quick[i]
		}
	}
	// Old or unsupported values must not turn into invisible selections.
	valid := func(value *string, options ...string) {
		if !slices.Contains(options, *value) {
			*value = options[0]
		}
	}
	valid(&c.Tab, "tags", "extra", "lyrics", "cover", "file", "echo", "preview")
	// A library last used on the extended tab predates the mode switch.
	// Keep that page accessible when restoring its saved position.
	if c.Tab == "extra" {
		c.Mode = advancedMode
	} else if c.Mode != advancedMode {
		c.Mode = simpleMode
	}
	valid(&c.ThemeFamily, "全部", "简约", "渐变", "柔和", "纸感", "夜色", "工作室", "个性")
	if !slices.Contains(columns, strings.TrimPrefix(c.Sort, "field/")) || !strings.HasPrefix(c.Sort, "field/") {
		valid(&c.Sort, "", "title", "artist", "album", "format", "duration", "field/TRACKNUMBER", "field/@FILE")
	}
	if c.ColumnPart < 0 || c.ColumnPart >= len(columns) {
		c.ColumnPart = 0
	}
	if c.EchoAnalysisWorkers < 0 || c.EchoAnalysisWorkers > echo.MaxAnalysisWorkers {
		c.EchoAnalysisWorkers = 0
	}
	if !trackStart.valid(c.Start) {
		c.Start = defaults.Start
	}
	if !discStart.valid(c.Disc) {
		c.Disc = defaults.Disc
	}
	valid(&c.BatchSource, webSource, echoSource, fileSource)
	valid(&c.MatchScope, match.All, match.OnlyTags, match.OnlyLyrics, match.OnlyCover)
	valid(&c.BatchScope, match.All, match.OnlyTags, match.OnlyLyrics, match.OnlyCover)
	valid(&c.Routes.Tags, "", match.NetEase, match.QQ, match.MusicBrainz, match.ITunes)
	valid(&c.Routes.Cover, "", match.NetEase, match.QQ, match.MusicBrainz, match.ITunes)
	valid(&c.Routes.Lyrics, "", match.NetEase, match.QQ, match.LRCLib, match.ITunes)
	valid(&c.AlbumSource, match.ITunes, match.MusicBrainz, match.Discogs)
	valid(&c.Region, "JP", "CN", "US", "TW", "GB")
	valid(&c.LyricMode, "line", "word", "voice", "preview")
	valid(&c.ReplaceLane, deskLanes[:4]...)
	if !slices.Contains(outputKind, c.ExportFormat) && !slices.Contains(lyrics.ExtraFormats(), c.ExportFormat) {
		c.ExportFormat = "原文"
	}
	if c.ReviewTab < 0 || c.ReviewTab > 2 {
		c.ReviewTab = 0
	}
	valid(&c.Adjust.Format, "", "jpeg", "png")
	if c.Adjust.Longest < 0 || c.Adjust.Longest > 4096 || c.Adjust.Quality < 1 || c.Adjust.Quality > 100 {
		c.Adjust = defaults.Adjust
	}
	return c
}

// The watcher belongs to the control's view. Do not write on opening it,
// including when its normal choice is temporarily unavailable.
func remember[T comparable](a *App, signal *ui.Signal[T], dest *T) {
	rememberValid(a, signal, dest, nil)
}

func rememberValid[T comparable](a *App, signal *ui.Signal[T], dest *T, valid func(T) bool) {
	initial := true
	ui.Watch(signal.Get, func(value, _ T) {
		if initial {
			initial = false
			return
		}
		if value != *dest && (valid == nil || valid(value)) {
			*dest = value
			a.savePrefsSoon()
		}
	})
}

func choice[T comparable](a *App, dest *T) *ui.Signal[T] {
	s := ui.NewSignal(*dest)
	remember(a, s, dest)
	return s
}

func (a *App) restoreChoices(pref func(string) string) {
	c := loadChoices(pref(choicesKey), a.work.config.Columns)
	if a.hideEcho.Peek() && c.Tab == "echo" {
		c.Tab = "tags"
	}
	a.choices = c
	a.mode = ui.NewSignal(c.Mode)
	a.hideTips = ui.NewSignal(c.HideTips)
	a.sort.Set(c.Sort)
	a.desc.Set(c.Desc)
	a.tab.Set(c.Tab)
	a.work.part.Set(c.ColumnPart)
	for key, dest := range map[string]*recentRecipe{"lastRules": &a.work.lastRules, "lastFilter": &a.work.lastFilter} {
		raw := pref(key)
		var value recipe
		if len(raw) == 0 || len(raw) > 128<<10 || json.Unmarshal([]byte(raw), &value) != nil {
			continue
		}
		// An applied rule need not have been given a preset name.
		probe := value
		probe.Name = "最近使用"
		if validRecipe(probe) && ((key == "lastFilter" && value.Mode == filtersMode) || (key == "lastRules" && value.Mode == actionsMode)) {
			dest.set(value)
		}
	}
}

func (a *App) watchChoices() {
	remember(a, a.mode, &a.choices.Mode)
	remember(a, a.hideTips, &a.choices.HideTips)
	ui.Watch(a.mode.Get, func(mode, _ int) {
		if mode == simpleMode && a.tab.Peek() == "extra" {
			a.tab.Set("tags")
		}
	})
	remember(a, a.sort, &a.choices.Sort)
	remember(a, a.desc, &a.choices.Desc)
	remember(a, a.tab, &a.choices.Tab)
	remember(a, a.work.part, &a.choices.ColumnPart)
}
