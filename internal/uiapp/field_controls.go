package uiapp

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/organize"
)

func displayField(key string) string {
	switch key {
	case "@FILE":
		return "文件名"
	case "@FOLDER":
		return "所在目录"
	case "@SIZE":
		return "大小 (MiB)"
	case "@FORMAT":
		return "格式"
	case "@KBPS":
		return "码率 (kbps)"
	case "@RATE":
		return "采样率 (Hz)"
	case "@TIME":
		return "时长 (秒)"
	case "@BITS":
		return "位深"
	case "@LYRICS":
		return "标签中的歌词"
	case "@COVER":
		return "标签中的封面"
	}
	return fieldName(key)
}
func opTitle(op string) string {
	switch op {
	case "empty":
		return "为空"
	case "set":
		return "有值"
	case "has":
		return "包含"
	case "not":
		return "不包含"
	case "is":
		return "等于"
	case "prefix":
		return "开头是"
	case "suffix":
		return "结尾是"
	case "regex":
		return "匹配正则"
	case "gt":
		return "大于"
	case "lt":
		return "小于"
	case "range":
		return "介于"
	}
	return op
}

func actionTitle(op string) string {
	switch op {
	case "set":
		return "设为指定值"
	case "fill":
		return "仅填空"
	case "copy":
		return "复制自字段"
	case "copyEmpty":
		return "复制填空"
	case "append":
		return "追加新值"
	case "trim":
		return "清理空格"
	case "narrow":
		return "全角转半角"
	case "upper":
		return "转为大写"
	case "lower":
		return "转为小写"
	case "unique":
		return "多值去重"
	case "split":
		return "拆分多值"
	case "join":
		return "合并为单值"
	case "prefix":
		return "加前缀"
	case "suffix":
		return "加后缀"
	case "replace":
		return "文本替换"
	case "regex":
		return "正则替换"
	case "s2t":
		return "简体转繁体"
	case "t2s":
		return "繁体转简体"
	case "encoding":
		return "修复乱码"
	case "clear":
		return "清除字段"
	}
	return op
}

func fieldMenu(key *ui.Signal[string], readOnly bool, custom *ui.Signal[bool], m *ui.Menu) {
	items := func(menu *ui.Menu, keys []string) {
		for _, k := range keys {
			menu.Item(displayField(k)).Radio(k == key.Peek()).OnClick(func() { key.Set(k); custom.Set(false) })
		}
	}
	items(m, mainFields)
	m.Separator()
	m.Submenu("扩展字段", func(sub *ui.Menu) { items(sub, extraFields) })
	m.Submenu("作品与发行", func(sub *ui.Menu) {
		items(sub, strings.Fields("ORIGINALTITLE MIXER PERFORMER SUBTITLE COMPILATION RELEASECOUNTRY RELEASEDATE MUSICBRAINZ_TRACKID MUSICBRAINZ_ALBUMID MUSICBRAINZ_RELEASETRACKID MUSICBRAINZ_RELEASEGROUPID MUSICBRAINZ_ARTISTID MUSICBRAINZ_ALBUMARTISTID"))
	})
	if readOnly {
		m.Submenu("文件与音频", func(sub *ui.Menu) {
			items(sub, strings.Fields("@FILE @FOLDER @FORMAT @TIME @SIZE @KBPS @RATE @BITS @LYRICS @COVER"))
		})
	}
	m.Submenu("响度和峰值", func(sub *ui.Menu) {
		items(sub, strings.Fields("REPLAYGAIN_TRACK_GAIN REPLAYGAIN_TRACK_PEAK REPLAYGAIN_ALBUM_GAIN REPLAYGAIN_ALBUM_PEAK R128_TRACK_GAIN R128_ALBUM_GAIN"))
	})
	m.Submenu("作品、乐章和参与者", func(sub *ui.Menu) {
		items(sub, classicalFields)
	})
	m.Item("自定义标签名…").OnClick(func() { key.Set(""); custom.Set(true) })
}
func fieldControl(key *ui.Signal[string], readOnly bool, labelText string, style s.Attr) {
	custom := ui.NewSignal(key.Peek() == "" || fields[key.Peek()] == "" && !strings.HasPrefix(key.Peek(), "@"))
	ui.Row().Style(style, s.Gap(2), s.Height(34)).Children(func() {
		open := func(m *ui.Menu) {
			fieldMenu(key, readOnly, custom, m)
		}
		ui.Show(custom, func() {
			input := ui.TextInput(key).Label(labelText+"标签名").Style(fieldStyle, grow, s.Height(33), s.FontSize(13), s.Padding(4, 7)).Placeholder("自定义标签名")
			if key.Peek() == "" {
				ui.Current().Post(func() {
					if input.Valid() {
						input.Focus()
					}
				})
			}
			tool("chevron-down", labelText+"选项", nil).Style(s.Width(24)).Menu(open)
		}, func() {
			ui.Button("").Label(labelText).Style(button, grow, s.Height(33), s.Justify(s.Start), s.Padding(0, 9)).Menu(open).Children(func() {
				ui.Text(func() string { return displayField(key.Get()) }).Style(grow, s.SingleLine(true)).Tooltip(key.Get)
				icon("chevron-down", 14).Style(s.TextColor(muted))
			})
		})
	})
}

func (a *App) recipeBar(mode string, name *ui.Signal[string], current func() recipe, load func(recipe)) {
	editing := ui.NewSignal(false)
	previous := ui.NewSignal[*recipe](nil)
	use := func(item recipe) {
		last := current()
		previous.Set(&last)
		load(item)
		editing.Set(false)
	}
	ui.Row().Style(s.NoShrink(true), s.Height(37), s.Gap(7)).Children(func() {
		action("list-music", "全部预设", button, nil).Style(smallStyle).Menu(func(m *ui.Menu) {
			for _, item := range builtins(mode) {
				m.Item(item.Name).OnClick(func() { use(item) })
			}
			var own []recipe
			for _, v := range a.work.config.Saved {
				if v.Mode == mode {
					own = append(own, v)
				}
			}
			if len(own) == 0 {
				return
			}
			m.Separator()
			for _, v := range own {
				m.Item(v.Name).OnClick(func() { use(v) })
			}
			m.Separator()
			m.Submenu("移除我的预设", func(sub *ui.Menu) {
				for _, v := range own {
					sub.Item(v.Name).OnClick(func() {
						a.ask("移除预设？", "只移除「"+v.Name+"」，保留当前内容。", "移除", func() {
							a.work.removeRecipe(v)
							a.savePrefs()
						})
					})
				}
			})
		})
		ui.Show(editing, func() {
			save := func() {
				v := current()
				v.Name = strings.TrimSpace(name.Peek())
				for _, saved := range a.work.config.Saved {
					if saved.Mode == v.Mode && strings.EqualFold(saved.Name, v.Name) {
						a.ask("更新同名预设？", fmt.Sprintf("替换「%s」的现有设置，不写入音频文件。", saved.Name), "更新", func() {
							if a.saveRecipe(v) {
								editing.Set(false)
							}
						})
						return
					}
				}
				if a.saveRecipe(v) {
					editing.Set(false)
				}
			}
			input := ui.TextInput(name).OnSubmit(save).Label("预设名称").Placeholder("为这组设置命名").Style(fieldStyle, grow, s.Height(32), s.FontSize(13))
			a.c.Post(func() {
				if input.Valid() {
					input.Focus()
				}
			})
			action("save", "保存预设", gentle, save).Style(smallStyle).Disabled(func() bool { return strings.TrimSpace(name.Get()) == "" })
			tool("x", "取消命名", func() { editing.Set(false) })
		}, func() {
			items := builtins(mode)
			limit := 3
			if mode == columnsMode {
				limit = 2
			}
			for _, item := range items[:min(limit, len(items))] {
				action("", item.Name, ghost, func() { use(item) }).Style(smallStyle, s.Background(mist), s.When(func() bool { return name.Get() == item.Name }, s.TextColor(blue), s.Background(tint)))
			}
			ui.Spacer()
			ui.Show(func() bool { return previous.Get() != nil }, func() {
				tool("undo-2", "撤销载入预设", func() {
					if v := previous.Peek(); v != nil {
						load(*v)
						previous.Set(nil)
					}
				})
			})
			action("save", "存为预设", gentle, func() { editing.Set(true) }).Style(smallStyle)
		})
	})
}
func builtins(mode string) []recipe {
	var result []recipe
	add := func(name string, cols []string, where []organize.Condition, steps ...organize.Action) {
		result = append(result, recipe{Name: name, Mode: mode, Columns: cols, Rules: organize.Rules{Where: organize.Filter{Rows: where}, Steps: steps}})
	}
	switch mode {
	case filtersMode:
		add("缺少专辑艺术家", nil, []organize.Condition{{Field: "ALBUMARTIST", Op: "empty"}, {Field: "ARTIST", Op: "set"}})
		add("有封面但缺歌词", nil, []organize.Condition{{Field: "@COVER", Op: "set"}, {Field: "@LYRICS", Op: "empty"}})
		add("高采样率 FLAC", nil, []organize.Condition{{Field: "@FORMAT", Op: "is", Value: "FLAC"}, {Field: "@RATE", Op: "gt", Value: "48000"}})
		add("专辑中缺少音轨号", nil, []organize.Condition{{Field: "ALBUM", Op: "set"}, {Field: "TRACKNUMBER", Op: "empty"}})
		add("疑似乱码", nil, []organize.Condition{{Field: "TITLE", Op: "regex", Value: "[�ÃÂ]|[À-ÿ]{3,}"}})
	case actionsMode:
		add("补齐专辑艺术家", nil, nil, organize.Action{Field: "ALBUMARTIST", Op: "copyEmpty", From: "ARTIST"})
		add("整理曲名与艺人空格", nil, nil, organize.Action{Field: "TITLE", Op: "trim"}, organize.Action{Field: "ARTIST", Op: "trim"}, organize.Action{Field: "ALBUM", Op: "trim"})
		add("拆分流派并去重", nil, nil, organize.Action{Field: "GENRE", Op: "split", From: " / "}, organize.Action{Field: "GENRE", Op: "unique"})
		add("曲名繁体转简体", nil, nil, organize.Action{Field: "TITLE", Op: "t2s"})
		add("修复旧中文曲名", nil, nil, organize.Action{Field: "TITLE", Op: "encoding", From: "Latin-1", To: "GB18030"})
		add("去除曲名前的音轨序号", nil, nil, organize.Action{Field: "TITLE", Op: "regex", From: "^\\s*[0-9]{1,3}[.、_-]\\s*"})
	case columnsMode:
		add("专辑校对", albumColumns(), nil)
		add("作品署名", []string{"COMPOSER", "LYRICIST", "ARRANGER", "PERFORMER", "LABEL"}, nil)
		add("文件与音质", []string{"@FILE", "@FORMAT", "@RATE", "@BITS", "@KBPS", "@TIME", "@SIZE"}, nil)
		add("DJ 整理", []string{"BPM", "INITIALKEY", "MOOD", "GENRE", "COMMENT"}, nil)
	}
	return result
}
