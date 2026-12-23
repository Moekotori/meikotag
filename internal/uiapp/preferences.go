package uiapp

import (
	"encoding/json"
	"maps"
	"strconv"
	"time"
)

func (a *App) savePrefsSoon() {
	if a.prefPending != nil {
		a.prefPending()
	}
	a.prefPending = a.c.After(250*time.Millisecond, a.savePrefs)
}

func (a *App) savePrefs() {
	v := a.appearance
	if a.prefPending != nil {
		a.prefPending()
		a.prefPending = nil
	}
	seq := a.prefSeq.Add(1)
	choices, _ := json.Marshal(a.choices)
	settings := map[string]string{
		"parallel":      strconv.Itoa(a.parallel.Peek()),
		choicesKey:      string(choices),
		"updateSource":  a.updates.source.Peek(),
		"autoUpdate":    strconv.FormatBool(a.updates.auto.Peek()),
		"autoInstall":   strconv.FormatBool(a.updates.autoInstall.Peek()),
		"hideEcho":      strconv.FormatBool(a.hideEcho.Peek()),
		viewSettingsKey: a.work.encode(),
		"qq":            strconv.FormatBool(a.qq.Peek()), "amll": strconv.FormatBool(a.amll.Peek()), "smart": strconv.FormatBool(a.smart.Peek()),
		"backup": strconv.FormatBool(a.backup.Peek()), "auto": strconv.FormatBool(a.auto.Peek()),
		"emptyOnly": strconv.FormatBool(a.emptyOnly.Peek()), "threshold": strconv.Itoa(a.threshold.Peek()), "theme": v.mode.Peek(),
		"themePreset": v.preset.Peek().id, "themeAccent": hexColor(v.accent.Peek()), "wallpaper": v.wall.encode(),
		"preferPinyin": strconv.FormatBool(a.pinyin.Peek()), "reduceMotion": strconv.FormatBool(a.reduceMotion.Peek()),
	}
	if prefix := a.updates.mirror.Peek(); prefix == "" || validMirror(prefix) {
		settings["updateMirror"] = prefix
	} else {
		// Never retain credentials or silently reactivate an older host.
		settings["updateMirror"] = ""
	}
	for key, recent := range map[string]recipe{"lastRules": a.work.lastRules, "lastFilter": a.work.lastFilter} {
		if recent.Mode != "" {
			if data, err := json.Marshal(recent); err == nil && len(data) <= 128<<10 {
				settings[key] = string(data)
			}
		}
	}
	a.prefWrites.Add(1)
	go func() {
		defer a.prefWrites.Done()
		a.prefLock.Lock()
		defer a.prefLock.Unlock()
		if seq != a.prefSeq.Load() {
			return
		}
		// Compare with the last committed values, never with a skipped
		// snapshot. A slider change need not rewrite all saved recipes.
		for k, v := range settings {
			if old, ok := a.prefSaved[k]; ok && old == v {
				delete(settings, k)
			}
		}
		if err := a.db.SetPreferences(settings); err != nil {
			if a.ctx.Err() == nil {
				a.c.Post(func() { a.notice(err) })
			}
			return
		}
		if a.prefSaved == nil {
			a.prefSaved = settings
		} else {
			maps.Copy(a.prefSaved, settings)
		}
	}()
}
