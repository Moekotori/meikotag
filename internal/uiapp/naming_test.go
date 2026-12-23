package uiapp

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNumberPreferences(t *testing.T) {
	for _, tc := range []struct{ raw, track, disc string }{
		{`{"Start":"0","Disc":"1"}`, "0", "1"},
		{`{"Start":"9999","Disc":"999"}`, "9999", "999"},
		{`{"Start":"8","Disc":"1000"}`, "8", "1"},
		{`{"Start":"10000","Disc":"2"}`, "1", "2"},
		{`{"Start":"-1","Disc":"0"}`, "1", "1"},
		{`{"Start":"text","Disc":""}`, "1", "1"},
	} {
		v := loadChoices(tc.raw, nil)
		if v.Start != tc.track || v.Disc != tc.disc {
			t.Fatalf("%s restored as %q, %q", tc.raw, v.Start, v.Disc)
		}
	}
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Advance(time.Second)
	for _, v := range []string{"3", "9999"} {
		if err := tt.Focus("输入默认碟号"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(v)
		tt.Frame()
	}
	clickControl(t, tt, "识别并预览")
	if a.choices.Disc != "3" || a.organizer.Peek() == nil || a.plan.Peek() != nil {
		t.Fatalf("out-of-range disc became the default or reached preview: %q", a.choices.Disc)
	}
}

func TestConditionalRenamePreview(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Advance(time.Second)
	const pattern = "选曲-[{艺术家} - ]{文件名}"
	if err := tt.Focus("文件名模板"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(pattern)
	clickControl(t, tt, "使用条件模板")
	for i := 0; i < 2; i++ {
		tt.Advance(time.Second)
		clickControl(t, tt, "识别并预览")
		eventually(t, tt, func() bool { return a.plan.Peek() != nil })
		rows := a.plan.Peek().rows
		if len(rows) != 1 || filepath.Base(rows[0].rename.To) != "选曲-private-wave.wav" {
			t.Fatalf("preview #%d: %+v", i, rows)
		}
		tt.Advance(time.Second)
		clickControl(t, tt, "返回调整")
	}
	tt.Advance(time.Second)
	a.prefs.writes.Wait()
	c := loadChoices(a.db.Preference(choicesKey), nil)
	if !c.RenameConditional || c.RenamePattern != pattern {
		t.Fatalf("template %q, conditional %v", c.RenamePattern, c.RenameConditional)
	}
}
