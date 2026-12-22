package uiapp

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/organize"
)

type formLine struct {
	key, op, from, to *ui.Signal[string]
	on                *ui.Signal[bool]
}

func lineFor(key, op, from, to string, disabled bool) formLine {
	return formLine{ui.NewSignal(key), ui.NewSignal(op), ui.NewSignal(from), ui.NewSignal(to), ui.NewSignal(!disabled)}
}

type ruleForm struct {
	name              *ui.Signal[string]
	rev               *ui.Signal[int]
	any               *ui.Signal[bool]
	conditions, steps []formLine
	mode              string
}

func (f *ruleForm) load(v recipe) {
	f.name.Set(v.Name)
	f.any.Set(v.Rules.Where.Any)
	f.conditions = nil
	f.steps = nil
	for _, row := range v.Rules.Where.Rows {
		f.conditions = append(f.conditions, lineFor(row.Field, row.Op, row.Value, row.High, false))
	}
	if f.mode == actionsMode {
		for _, step := range v.Rules.Steps {
			f.steps = append(f.steps, lineFor(step.Field, step.Op, step.From, step.To, step.Disabled))
		}
	}
	f.rev.Update(inc)
}
func (f *ruleForm) read() recipe {
	f.rev.Get()
	v := recipe{Name: strings.TrimSpace(f.name.Get()), Mode: f.mode}
	v.Rules.Where.Any = f.any.Get()
	for _, l := range f.conditions {
		v.Rules.Where.Rows = append(v.Rules.Where.Rows, organize.Condition{Field: organize.FieldKey(l.key.Get()), Op: l.op.Get(), Value: l.from.Get(), High: l.to.Get()})
	}
	for _, l := range f.steps {
		v.Rules.Steps = append(v.Rules.Steps, organize.Action{Field: organize.FieldKey(l.key.Get()), Op: l.op.Get(), From: l.from.Get(), To: l.to.Get(), Disabled: !l.on.Get()})
	}
	return v
}
func (f *ruleForm) current() recipe { return ui.Untrack(f.read) }

func (a *App) rulesDialog(req *sheetRequest, panel ui.Element) {
	mode := req.initial.Mode
	f := &ruleForm{mode: mode, rev: ui.NewSignal(0), any: ui.NewSignal(false), name: ui.NewSignal("")}
	f.load(req.initial)
	filters := mode == filtersMode
	total := len(req.ids)
	cta, ico := "预览差异", "sliders-horizontal"
	if filters {
		total = req.base.Len()
		cta = "筛选曲目"
		ico = "list-filter"
	}
	close := func() { a.work.dialog.Set(nil) }
	panel.Style(s.Width(866), s.MaxWidth(s.Percent(95)), s.Height(648), s.MaxHeight(s.Percent(92)), s.Padding(22), s.Radius(13), s.Gap(12), enter)
	dialogTitle(ico, mode+"  ·  "+count(total)+" 首", close)
	a.recipeBar(mode, f.name, f.current, f.load)
	ui.Box().Style(rule)
	ui.ScrollView().Style(grow, s.Gap(9), s.Padding(0, 9, 4, 0)).Children(func() {
		ui.DynamicOn(f.rev.Get, func(_ int) {
			ui.Row().Style(s.Gap(9), s.NoShrink(true), s.Height(34)).Children(func() {
				ui.Text("匹配条件").Style(subhead)
				if len(f.conditions) > 1 {
					action("", "全部满足", ghost, func() { f.any.Set(false) }).Style(smallStyle, s.When(func() bool { return !f.any.Get() }, s.Background(tint), s.TextColor(blue)))
					action("", "满足任一", ghost, func() { f.any.Set(true) }).Style(smallStyle, s.When(f.any.Get, s.Background(tint), s.TextColor(blue)))
				} else if len(f.conditions) == 0 {
					ui.Text("对所选歌曲全部应用").Style(caption)
				}
				ui.Spacer()
				action("plus", "添加条件", ghost, func() {
					f.conditions = append(f.conditions, lineFor("ARTIST", "set", "", "", false))
					f.rev.Update(inc)
				}).Style(smallStyle, s.TextColor(blue)).Disabled(len(f.conditions) >= organize.MaxConditions)
			})
			for i, l := range f.conditions {
				f.condition(i, l)
			}
			if filters {
				ui.Text("各条件可用不同字段。筛选会纳入已有草稿，未能核对的文件单独统计。").Style(caption, s.MaxLines(2), s.Margin(7, 0))
				return
			}
			ui.Box().Style(rule, s.Margin(5, 0))
			ui.Row().Style(s.Gap(9), s.NoShrink(true), s.Height(34)).Children(func() {
				ui.Text("依次执行").Style(subhead)
				ui.Text("上一步的结果会传给下一步").Style(caption)
				ui.Spacer()
				action("plus", "添加操作", ghost, func() {
					f.steps = append(f.steps, lineFor("TITLE", "trim", "", "", false))
					f.rev.Update(inc)
				}).Style(smallStyle, s.TextColor(blue)).Disabled(len(f.steps) >= organize.MaxActions)
			})
			for i, l := range f.steps {
				f.step(i, l)
			}
		})
	})
	a.ruleSample(req, f)
	ui.Row().Style(s.Gap(9), s.NoShrink(true)).Children(func() {
		tip := "先核对每一项改动，再暂存或撤销整组。"
		if filters {
			tip = "结果保留在当前列表，可继续搜索或重新核对。"
		}
		if req.backBatch != nil {
			action("arrow-left", "返回批量编辑", ghost, func() { close(); a.batch.Set(req.backBatch) }).Style(smallStyle).Tooltip("返回进入规则前的输入内容")
		}
		ui.Text(tip).Style(caption, grow, s.MaxLines(2))
		action("", "取消", button, close)
		apply := func() {
			v := f.current()
			if filters {
				a.applyFilter(req.base, v)
				return
			}
			program, err := v.Rules.Compile()
			if err != nil {
				a.notice(err)
				return
			}
			a.work.lastRules = v
			a.savePrefsSoon()
			close()
			back := *req
			back.initial = v
			a.preparePlan(planOptions{mode: actionsMode, ids: req.ids, rules: program, backTo: &back})
		}
		ui.Shortcut(ui.Cmd, ui.KeyEnter, apply)
		action(ico, cta, primary, apply).Tooltip(cta + "  ·  Ctrl+Enter")
	})
}

func (f *ruleForm) condition(i int, l formLine) {
	tag := fmt.Sprintf("条件 %d", i+1)
	ui.Row().Style(s.Gap(8), s.NoShrink(true), s.Height(38)).Children(func() {
		ui.Text(fmt.Sprintf("%02d", i+1)).Style(caption, figures, s.Width(22))
		fieldControl(l.key, true, tag+"字段", s.Width(170))
		ui.SelectNamed(l.op, strings.Fields("empty set has not is prefix suffix gt lt range regex"), opTitle).Label(tag+"关系").Style(s.Width(119), s.Height(34))
		ui.DynamicOn(l.op.Get, func(op string) {
			switch op {
			case "empty", "set":
				ui.Spacer()
			case "range":
				ui.TextInput(l.from).Label(tag+"下限").Placeholder("包含下限").Style(fieldStyle, grow, s.Height(34))
				ui.Text("至").Style(caption)
				ui.TextInput(l.to).Label(tag+"上限").Placeholder("包含上限").Style(fieldStyle, grow, s.Height(34))
			default:
				hint := "输入内容"
				if op == "regex" {
					hint = "RE2 正则表达式"
				}
				ui.TextInput(l.from).Label(tag+"值").Placeholder(hint).Style(fieldStyle, grow, s.Height(34))
			}
		})
		tool("x", "移除"+tag, func() { f.conditions = slices.Delete(f.conditions, i, i+1); f.rev.Update(inc) })
	})
}

func (f *ruleForm) step(i int, l formLine) {
	name := fmt.Sprintf("操作 %d", i+1)
	ui.Row().Style(s.Gap(7), s.NoShrink(true), s.Height(38)).Children(func() {
		ui.Checkbox(l.on, "").Label("启用" + name)
		fieldControl(l.key, false, name+"目标", s.Width(145))
		ui.SelectNamed(l.op, strings.Fields("copyEmpty copy fill set append prefix suffix replace regex trim narrow unique split join lower upper t2s s2t encoding clear"), actionTitle).Label(name+"类型").Style(s.Width(134), s.Height(34))
		ui.Watch(l.op.Get, func(next, prev string) {
			if prev == "" || prev == next {
				return
			}
			if (prev == "copy" || prev == "copyEmpty") && (next == "copy" || next == "copyEmpty") {
				return
			}
			if (prev == "regex" || prev == "replace") && (next == "regex" || next == "replace") {
				return
			}
			l.from.Set("")
			l.to.Set("")
			switch next {
			case "copy", "copyEmpty":
				l.from.Set("ARTIST")
			case "encoding":
				l.from.Set("Latin-1")
				l.to.Set("GB18030")
			case "join", "split":
				l.from.Set(" / ")
			}
		})
		ui.DynamicOn(l.op.Get, func(op string) {
			input := func(v *ui.Signal[string], help, key string) {
				ui.TextInput(v).Label(name+key).Placeholder(help).Style(fieldStyle, grow, s.Height(34), s.FontSize(13), s.Padding(5, 8))
			}
			switch op {
			case "copy", "copyEmpty":
				fieldControl(l.from, true, name+"来源", grow)
			case "replace", "regex":
				hint := "查找内容"
				if op == "regex" {
					hint = "RE2 表达式"
				}
				input(l.from, hint, "查找")
				icon("arrow-right", 13).Style(s.TextColor(muted))
				input(l.to, "替换为", "替换为")
			case "encoding":
				sets := []string{"Latin-1", "Windows-1252", "Windows-1251", "UTF-8", "GB18030", "Big5", "Shift JIS", "EUC-JP", "EUC-KR"}
				ui.SelectNamed(l.from, sets, func(v string) string { return v }).Style(grow, s.Height(34)).Label("原显示编码")
				icon("arrow-right", 13).Style(s.TextColor(muted))
				ui.SelectNamed(l.to, sets, func(v string) string { return v }).Style(grow, s.Height(34)).Label("正确编码")
			case "fill", "set", "append":
				input(l.from, "输入标签值，中文分号分隔多值", "内容")
			case "join", "split":
				input(l.from, "分隔符", "内容")
			case "prefix", "suffix":
				input(l.from, "输入要添加的文字", "内容")
			case "clear":
				ui.Text("默认不勾选，预览中确认清除").Style(caption, grow, s.TextColor(danger))
			case "t2s", "s2t":
				ui.Text("核对人名和中日同形字").Style(caption, grow, s.TextColor(amber))
			default:
				ui.Spacer()
			}
		})
		move := func(j int) { f.steps[i], f.steps[j] = f.steps[j], f.steps[i]; f.rev.Update(inc) }
		tool("arrow-up", "上移"+name, func() { move(i - 1) }).Disabled(i == 0).Style(s.Width(24))
		tool("arrow-down", "下移"+name, func() { move(i + 1) }).Disabled(i == len(f.steps)-1).Style(s.Width(24))
		tool("x", "移除"+name, func() { f.steps = slices.Delete(f.steps, i, i+1); f.rev.Update(inc) })
	})
}
