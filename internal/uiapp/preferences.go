package uiapp

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"sync"
	"time"
)

func (a *App) savePrefsSoon() {
	if a.prefs.pending != nil {
		a.prefs.pending()
	}
	a.prefs.pending = a.c.After(250*time.Millisecond, a.savePrefs)
}

func (a *App) savePrefs() {
	v := a.appearance
	if a.prefs.pending != nil {
		a.prefs.pending()
		a.prefs.pending = nil
	}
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
	if v := a.work.lastRules.encoded; v != "" {
		settings["lastRules"] = v
	}
	if v := a.work.lastFilter.encoded; v != "" {
		settings["lastFilter"] = v
	}
	saved := a.work.saving
	a.prefs.submit(settings, a.db.SetPreferences, func(err error) {
		if a.ctx.Err() != nil || err == nil && saved == nil {
			return
		}
		a.c.Post(func() {
			if err != nil {
				if saved != nil && saved == a.work.saving {
					a.notice(fmt.Errorf("预设「%s」保存失败，本次仍可使用 · %w", saved.Name, err))
				} else {
					a.notice(fmt.Errorf("偏好设置保存失败 · %w", err))
				}
				return
			}
			if saved != nil && saved == a.work.saving {
				a.work.saving = nil
				a.c.Toast("已保存「" + saved.Name + "」")
			}
		})
	})
}

// One worker per window, at most one queued snapshot. New snapshots contain
// all active settings, including any preset still waiting for confirmation.
type preferenceWriter struct {
	pending   func() // UI timer
	mu        sync.Mutex
	next      *preferenceWrite
	running   bool
	writes    sync.WaitGroup
	committed map[string]string // worker only
}

type preferenceWrite struct {
	values map[string]string
	done   func(error)
}

func (p *preferenceWriter) submit(values map[string]string, write func(map[string]string) error, done func(error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next = &preferenceWrite{values: values, done: done}
	if !p.running {
		p.running = true
		p.writes.Go(func() { p.drain(write) })
	}
}

func (p *preferenceWriter) drain(write func(map[string]string) error) {
	for {
		p.mu.Lock()
		current := p.next
		if current == nil {
			p.running = false
			p.mu.Unlock()
			return
		}
		p.next = nil
		p.mu.Unlock()
		values := current.values
		for key, value := range values {
			if old, ok := p.committed[key]; ok && old == value {
				delete(values, key)
			}
		}
		var err error
		if len(values) > 0 {
			err = write(values)
			if err == nil {
				if p.committed == nil {
					p.committed = values
				} else {
					maps.Copy(p.committed, values)
				}
			}
		}
		current.done(err)
	}
}
