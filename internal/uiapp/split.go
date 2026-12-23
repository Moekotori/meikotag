package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func (a *App) splitDialog(w *organizer) {
	initial := w.split
	if initial == nil {
		initial = &organize.SplitOptions{Credit: true, Version: true, Disc: true, Keep: true, CreditField: "FEATURING", VersionField: "VERSION"}
	}
	guest, version, disc, keep := ui.NewSignal(initial.Credit), ui.NewSignal(initial.Version), ui.NewSignal(initial.Disc), ui.NewSignal(initial.Keep)
	guestKey, versionKey := ui.NewSignal(initial.CreditField), ui.NewSignal(initial.VersionField)
	for _, line := range []struct {
		flag           *ui.Signal[bool]
		label, example string
		key            *ui.Signal[string]
	}{
		{guest, "合作艺人", "A feat. B → B", guestKey}, {version, "曲名版本", "夜航 (Live) → Live", versionKey}, {disc, "专辑碟号", "夜航 Disc 2 → 2", nil},
	} {
		ui.Row().Style(s.Gap(12), s.Height(39), s.NoShrink(true)).Children(func() {
			ui.Checkbox(line.flag, line.label)
			ui.Text(line.example).Style(caption, grow)
			if line.key != nil {
				fieldControl(line.key, false, line.label+"的目标列", s.Width(196))
			} else {
				ui.Text("碟号").Style(label, s.Width(196))
			}
		})
	}
	ui.Checkbox(keep, "保留原字段中的后缀")
	ui.Text("已有目标值会保留。取消保留后缀时，只移除成功提取的部分。").Style(caption, s.SingleLine(false), s.MaxLines(2))
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Spacer()
		action("", "取消", button, func() { a.organizer.Set(nil) })
		dialogAction("scissors", "预览拆分", func() {
			opt := organize.SplitOptions{Credit: guest.Peek(), Version: version.Peek(), Disc: disc.Peek(), Keep: keep.Peek(), CreditField: organize.FieldKey(guestKey.Peek()), VersionField: organize.FieldKey(versionKey.Peek())}
			if err := opt.Check(); err != nil {
				a.notice(err)
				return
			}
			w.split = &opt
			a.organizer.Set(nil)
			a.preparePlan(planOptions{mode: actionsMode, ids: w.ids, returnTo: w, textOp: func(_ int, r media.Record) (media.Patch, string, error) { return opt.Propose(r.Tags) }})
		}, nil)
	})
}
