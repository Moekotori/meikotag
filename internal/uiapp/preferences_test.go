package uiapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func TestPreferenceCommitAndCoalescing(t *testing.T) {
	var p preferenceWriter
	start, release := make(chan struct{}), make(chan struct{})
	diskErr := errors.New("storage unavailable")
	writes := 0
	write := func(values map[string]string) error {
		writes++
		if writes == 1 {
			close(start)
			<-release
			return diskErr
		}
		if values["preset"] != "A" || values["theme"] != "last" {
			t.Errorf("lost pending changes: %v", values)
		}
		return nil
	}
	var replies []error
	done := func(err error) { replies = append(replies, err) }
	send := func(theme string) { p.submit(map[string]string{"preset": "A", "theme": theme}, write, done) }
	send("first")
	<-start
	send("unused")
	send("last")
	if len(replies) != 0 {
		t.Error("acknowledged before commit")
	}
	close(release)
	p.writes.Wait()
	send("last")
	p.writes.Wait()
	if writes != 2 || len(replies) != 3 || !errors.Is(replies[0], diskErr) || replies[1] != nil || replies[2] != nil {
		t.Fatal(writes, replies)
	}
}

func TestRecipeCommitNotice(t *testing.T) {
	for _, state := range []string{"closed", "committed"} {
		t.Run(state, func(t *testing.T) {
			fail := state == "closed"
			a, tt := newTestView(t)
			eventually(t, tt, func() bool { return !a.loading.Peek() && !a.querying.Peek() })
			preset := builtins(columnsMode)[0]
			preset.Name = "试听列表"
			if fail {
				a.db.Close()
			}
			a.c.Post(func() { a.saveRecipe(preset) })
			tt.Frame()
			a.prefs.writes.Wait()
			tt.Frame()
			if fail {
				if a.work.saving == nil || tt.HasText("已保存「试听列表」") || !tt.HasText("保存失败") {
					t.Fatal("failed write acknowledged", tt.Texts())
				}
				return
			}
			raw := a.db.Preference(viewSettingsKey)
			restored := newWorkbench(raw)
			if a.work.saving != nil || !tt.HasText("已保存「试听列表」") || len(restored.config.Saved) != 1 || restored.config.Saved[0].Name != preset.Name {
				t.Fatal("expected commit and success notice", raw, tt.Texts())
			}
		})
	}
}

func TestStableRecipeModes(t *testing.T) {
	for mode, old := range map[string]string{actionsMode: "批量规则", columnsMode: "自定义列", filtersMode: "组合筛选"} {
		r := builtins(mode)[0]
		current, _ := json.Marshal(viewSettings{Saved: []recipe{r}})
		if strings.Contains(string(current), `"Mode":"`+old+`"`) {
			t.Fatal("stored label", old)
		}
		legacy := strings.Replace(string(current), `"Mode":"`+mode+`"`, `"Mode":"`+old+`"`, 1)
		if legacy == string(current) {
			t.Fatal(mode)
		}
		w := newWorkbench(legacy)
		if len(w.config.Saved) != 1 || w.config.Saved[0].Mode != mode {
			t.Fatal(legacy)
		}
		if w.encode() != string(current) {
			t.Fatal(w.encode(), string(current))
		}
		w.config.SkipInstrumental = true
		if !newWorkbench(w.encode()).config.SkipInstrumental {
			t.Fatal("stale instrumental option")
		}
		w.removeRecipe(r)
		if len(newWorkbench(w.encode()).config.Saved) != 0 {
			t.Fatal("stale preset")
		}
	}
}

func TestJobOptionsRoundTrip(t *testing.T) {
	for flags := range 128 {
		enabled := func(bit uint) bool { return flags&(1<<bit) != 0 }
		j := job{batchPanel: batchPanel{scope: match.OnlyTags, drafts: enabled(0)}, source: webSource,
			threshold: 87, emptyOnly: enabled(1), backup: enabled(2), force: enabled(3), exportArt: enabled(4),
			skipInstrumental: enabled(5), guardCompletion: enabled(6), options: match.Options{Smart: true}, output: "folder",
			values: media.Tags{"ARTIST": {"A"}}, exportFormat: "TTML"}
		raw := j.encodeOptions()
		var saved jobOptions
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			t.Fatal(err)
		}
		got := saved.resume(library.BatchStats{}, true, false, true, 4)
		if got.encodeOptions() != raw || !got.retry || got.parallel != 4 || !got.hideEcho ||
			got.drafts != j.drafts || got.emptyOnly != j.emptyOnly || got.backup != j.backup || got.force != j.force ||
			got.exportArt != j.exportArt || got.exportFormat != j.exportFormat || got.skipInstrumental != j.skipInstrumental || got.guardCompletion != j.guardCompletion {
			t.Fatal(raw, got)
		}
	}
	old := jobOptions{ExportWords: true}
	got := old.resume(library.BatchStats{}, false, true, false, 1)
	if got.exportFormat != "原文" || !got.backup {
		t.Fatal(got)
	}
}

// Measure the work done when an unrelated preference changes with a
// nearly full preset list. The byte-identical snapshot is already known.
func BenchmarkWorkbenchSnapshot(b *testing.B) {
	w := newWorkbench("")
	for i := range 48 {
		v := recipe{Name: fmt.Sprintf("filter-%d", i), Mode: filtersMode}
		for k := range 10 {
			row := organize.Condition{Field: "ALBUM", Op: "has", Value: strings.Repeat("a", 1950) + fmt.Sprint(i, k)}
			v.Rules.Where.Rows = append(v.Rules.Where.Rows, row)
		}
		if !validRecipe(v) {
			b.Fatal("invalid preset")
		}
		w.config.Saved = append(w.config.Saved, v)
	}
	snapshot := w.encode()
	if len(snapshot) > 980<<10 {
		b.Fatal("fixture exceeds preset limit")
	}
	b.Run("Reencode", func(b *testing.B) {
		var got string
		for b.Loop() {
			data, _ := json.Marshal(w.config)
			got = string(data)
		}
		if got != snapshot {
			b.Fatal("snapshot mismatch")
		}
	})
	b.Run("Cached", func(b *testing.B) {
		var got string
		for b.Loop() {
			got = w.encode()
		}
		if got != snapshot {
			b.Fatal("stale snapshot")
		}
	})
}
