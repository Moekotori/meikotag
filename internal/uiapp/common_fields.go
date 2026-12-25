package uiapp

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

var batchFieldPairs = [][2]string{{"ARTIST", "ALBUMARTIST"}, {"ALBUM", "GENRE"}, {"DATE", "DISCNUMBER"}, {"COMPOSER", "LYRICIST"}, {"LABEL", "COPYRIGHT"}}

type sharedValue struct {
	values           []string
	different        bool
	present, missing int
}

// Preserve the spelling a user entered while navigating back. Converting
// to steps is allowed only when it yields exactly the same field values.
type batchForm struct {
	text  map[string]string
	empty bool
}

func captureBatch(fields map[string]*ui.Signal[string], empty bool) *batchForm {
	f := &batchForm{text: map[string]string{}, empty: empty}
	for k, v := range fields {
		f.text[k] = v.Peek()
	}
	return f
}
func (f *batchForm) rules() (organize.Rules, error) {
	op := "set"
	if f.empty {
		op = "fill"
	}
	var rules organize.Rules
	expected := media.Tags{}
	for _, pair := range batchFieldPairs {
		for _, k := range pair {
			vs := fieldValues(k, f.text[k])
			if len(vs) == 0 {
				continue
			}
			expected[k] = vs
			rules.Steps = append(rules.Steps, organize.Action{Field: k, Op: op, From: strings.Join(vs, "；")})
		}
	}
	if len(rules.Steps) == 0 {
		return rules, nil
	}
	p, err := rules.Compile()
	if err != nil {
		return rules, err
	}
	check, _, err := p.Apply(media.Summary{}, nil)
	if err != nil {
		return rules, err
	}
	for k, values := range expected {
		if !slices.Equal(values, check.Tags[k]) {
			return rules, fmt.Errorf("「%s」包含会改变原意的分隔符或空格，请在批量编辑里预览", fieldName(k))
		}
	}
	return rules, nil
}

func (v *sharedValue) add(values []string) {
	if len(values) == 0 {
		v.missing++
		return
	}
	if v.present == 0 {
		v.values = values
	} else if !slices.Equal(v.values, values) {
		v.different = true
	}
	v.present++
}
func (v sharedValue) label() string {
	if v.present == 0 {
		return "全部为空"
	}
	suffix := ""
	if v.missing > 0 {
		suffix = fmt.Sprintf(" · %d 空", v.missing)
	}
	if v.different {
		return "多个值" + suffix
	}
	return fmt.Sprintf("%d 同值", v.present) + suffix
}
func (v sharedValue) text(k string) string {
	if v.different || v.present == 0 {
		return ""
	}
	text := fieldText(k, v.values)
	// Never flatten an unknown embedded separator or a non-editable list.
	if len(text) > 4096 || strings.ContainsAny(text, "\r\n") || !slices.Equal(v.values, fieldValues(k, text)) {
		return ""
	}
	return text
}

type sharedSummary struct {
	fields                    map[string]*sharedValue
	checked, failed, excluded int
	problem                   string
}

func (src fieldSource) common(ctx context.Context, ids []int64) *sharedSummary {
	out := &sharedSummary{fields: map[string]*sharedValue{}}
	for _, pair := range batchFieldPairs {
		for _, k := range pair {
			out.fields[k] = &sharedValue{}
		}
	}
	usable := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, pending := src.drafts[id]; pending {
			out.excluded++
			continue
		}
		usable = append(usable, id)
	}
	err := src.walk(ctx, library.IDs(usable), true, func(t media.Summary, tags media.Tags, err error) error {
		if err != nil {
			out.failed++
			if out.problem == "" {
				out.problem = err.Error()
			}
			return nil
		}
		out.checked++
		for k, v := range out.fields {
			v.add(tags[k])
		}
		return nil
	})
	if err != nil {
		out.problem = err.Error()
		out.failed++
	}
	return out
}

func (a *App) commonFields(p *batchPanel, panel ui.Element, fields map[string]*ui.Signal[string], empty *ui.Signal[bool]) {
	state := ui.NewSignal[*sharedSummary](nil)
	// The footer must see fields revealed later by "更多字段" too.
	for _, pair := range batchFieldPairs {
		for _, k := range pair {
			var initial string
			if p.form != nil {
				initial = p.form.text[k]
			}
			fields[k] = ui.NewSignal(initial)
		}
	}
	// Keep a returned form and actionable shared values visible. Never
	// submit an input that the simplified form has collapsed.
	const commonRows = 2
	expanded := ui.NewSignal(a.mode.Peek() == advancedMode)
	showAll := ui.NewMemo(func() bool {
		if expanded.Get() {
			return true
		}
		info := state.Get()
		for _, pair := range batchFieldPairs[commonRows:] {
			for _, k := range pair {
				if p.form != nil && p.form.text[k] != "" {
					return true
				}
				if info != nil && info.failed == 0 {
					if v := info.fields[k]; v.missing > 0 && v.text(k) != "" {
						return true
					}
				}
			}
		}
		return false
	}).Get
	compact := func() bool { return !showAll() }
	panel.Style(s.Width(624), s.MaxWidth(s.Percent(94)), s.Height(636), s.Gap(11), s.When(compact, s.Height(455)))
	loading := ui.NewSignal(false)
	ctx, stop := context.WithCancel(a.ctx)
	ui.OnCleanup(stop)
	start := func() {
		if loading.Peek() {
			return
		}
		loading.Set(true)
		source := a.fieldSource()
		go func() {
			info := source.common(ctx, slices.Collect(p.targets.ids))
			if ctx.Err() == nil {
				a.c.Post(func() {
					if ctx.Err() == nil {
						state.Set(info)
						loading.Set(false)
					}
				})
			}
		}()
	}
	if p.targets.n <= 100 {
		start()
	}
	ui.Row().Style(s.Gap(8), s.NoShrink(true), s.Height(31)).Children(func() {
		ui.Text("已选 "+count(p.targets.n)+" 首").Style(subhead, s.NoShrink(true))
		ui.DynamicOn(state.Get, func(info *sharedSummary) {
			if info == nil {
				ui.Spacer()
				ui.Show(loading.Get, func() {
					ui.Text("正在核对共同值…").Style(caption)
				}, func() {
					action("", "查看共同值", gentle, start).Style(smallStyle)
				})
			} else {
				var notes []string
				if info.excluded > 0 {
					notes = append(notes, fmt.Sprintf("%d 首已有草稿，已跳过", info.excluded))
				}
				if info.failed > 0 {
					notes = append(notes, fmt.Sprintf("%d 首未核对", info.failed))
				} else {
					for k, group := range info.fields {
						if group.missing > 0 && group.text(k) != "" {
							notes = append(notes, "点击同值可补空")
							break
						}
					}
				}
				line := strings.Join(notes, " · ")
				ui.Text(line).Style(caption, grow).Tooltip(first(info.problem, line))
			}
		})
		action("sliders-horizontal", "批量规则", gentle, func() {
			input := captureBatch(fields, empty.Peek())
			rules, err := input.rules()
			if err != nil {
				a.notice(err)
				return
			}
			a.openSheet(actionsMode)
			if next := a.work.dialog.Peek(); next != nil {
				req := *next
				req.backBatch = &batchPanel{targets: p.targets, form: input}
				if len(rules.Steps) > 0 {
					req.initial = recipe{Mode: actionsMode, Rules: rules}
				}
				a.work.dialog.Set(&req)
				a.batch.Set(nil)
			}
		}).Style(smallStyle).Tooltip("把已填内容转为可调整的规则，预览后再暂存")
	})
	ui.ScrollView().Style(grow, s.Gap(9), s.Padding(0, 6, 4, 0)).Children(func() {
		fieldPair := func(pair [2]string) {
			ui.Row().Style(s.Gap(16), s.NoShrink(true)).Children(func() {
				for _, k := range pair {
					v := fields[k]
					ui.Column().Style(grow, s.Gap(4)).Children(func() {
						ui.Row().Style(s.Height(23), s.Gap(6)).Children(func() {
							ui.Text(fieldName(k)).Style(label, s.NoShrink(true))
							value := func() string {
								if info := state.Get(); info != nil && info.checked > 0 {
									return info.fields[k].text(k)
								}
								return ""
							}
							ui.Text(value).Style(caption, grow, s.TextColor(blue)).Tooltip(value)
							ui.DynamicOn(state.Get, func(info *sharedSummary) {
								if info == nil || info.checked == 0 {
									return
								}
								group := info.fields[k]
								if group.present == 0 {
									return
								}
								shared := group.text(k)
								if shared == "" || group.missing == 0 || info.failed > 0 {
									ui.Text(group.label()).Style(caption).Tooltip(first(shared, group.label()))
								} else {
									action("", group.label(), ghost, func() {
										v.Set(shared)
										empty.Set(true)
									}).Disabled(func() bool { return v.Get() != "" && v.Get() != shared }).
										Style(smallStyle, s.Height(24), s.TextColor(blue), s.Background(tint), s.Padding(0, 6)).Tooltip("填入「" + shared + "」并开启仅填空")
								}
							})
						})
						field := ui.TextInput(v).Placeholder("保持原值").Label("批量"+fieldName(k)).Style(fieldStyle, s.Height(35), s.Width(s.Fill))
						if p.form == nil && k == batchFieldPairs[0][0] {
							field.AutoFocus()
						}
					})
				}
			})
		}
		for _, pair := range batchFieldPairs[:commonRows] {
			fieldPair(pair)
		}
		ui.Show(showAll, func() {
			for _, pair := range batchFieldPairs[commonRows:] {
				fieldPair(pair)
			}
		}, func() {
			action("chevron-down", "更多字段", ghost, func() { expanded.Set(true) }).
				Style(smallStyle, s.TextColor(blue), s.NoShrink(true)).Tooltip("发行日期、碟号、作曲、作词、厂牌与版权")
		})
	})
	ui.Row().Style(s.Gap(14), s.NoShrink(true)).Children(func() {
		ui.Checkbox(empty, "只填入空字段")
		ui.Text("多个艺术家或流派用中文分号分隔").Style(caption, grow)
	})
}
