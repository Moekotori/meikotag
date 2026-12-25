package uiapp

import (
	"context"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

// A nil selection always means the ECHO scope, never the current MeikoTag
// search results. Only the whole-library shortcut starts without a source.
type echoAnalysisRequest struct {
	src   echo.Source
	scope echo.Scope
	ids   []int64
}

const wholeEchoTip = "分析整个 ECHO 曲库的 BPM 和响度，逐首写回，无需先导入"

func (a *App) analyzeWholeEcho() {
	a.confirmAnalysis(echo.Source{}, echo.Scope{Kind: "all", Name: "全部本地音乐"}, nil)
}

func (a *App) confirmAnalysis(src echo.Source, scope echo.Scope, ids []int64) {
	if a.hideEcho.Peek() || !a.canWrite() || ids != nil && len(ids) == 0 {
		return
	}
	a.echoAnalysis.Set(&echoAnalysisRequest{src: src, scope: scope, ids: ids})
}

// Skip the playlist, folder and album queries for the fixed all-tracks scope.
func (a *App) wholeEchoSource(ready *ui.Signal[echo.Source]) {
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	current, remember := a.echoSourceField(ctx, echo.Source{})
	errText := ui.NewSignal("")
	ui.Watch(current.Get, func(src, _ echo.Source) {
		ready.Set(echo.Source{})
		errText.Set("")
		if src.Path == "" {
			return
		}
		check, stop := context.WithCancel(ctx)
		ui.OnCleanup(stop)
		go func() {
			c, err := echo.Open(src)
			if err == nil {
				c.Close()
			}
			a.c.Post(func() {
				if check.Err() != nil || current.Peek() != src || a.hideEcho.Peek() {
					return
				}
				if err != nil {
					errText.Set(err.Error())
					return
				}
				remember(src)
				ready.Set(src)
			})
		}()
	})
	ui.Show(func() bool { return errText.Get() != "" }, func() {
		ui.Text(errText).Style(s.FontSize(13), s.TextColor(danger))
	})
}

func (a *App) echoAnalysisDialog(req *echoAnalysisRequest, panel ui.Element) {
	closeDialog := func() { a.echoAnalysis.Set(nil) }
	panel.Style(s.Width(510), s.MaxWidth(s.Percent(93)), s.Padding(24), s.Gap(16), s.Radius(16), enter)
	source := ui.NewSignal(req.src)
	whole := req.src.Path == "" && req.scope.Kind == "all" && req.ids == nil
	if whole {
		dialogTitle("audio-lines", "分析整个 ECHO 曲库", closeDialog)
		ui.Column().Style(s.Gap(7)).Children(func() {
			a.wholeEchoSource(source)
		})
		ui.Text("全部本地音乐 · 不受当前选曲和筛选影响").Style(subhead).
			Tooltip("跳过音游、远程、缺失、隐藏的歌曲和 CUE 分轨")
	} else {
		dialogTitle("audio-lines", "分析并写回 ECHO", closeDialog)
		ui.Column().Style(s.Gap(5)).Children(func() {
			ui.Text(req.scope.Name).Style(subhead).Tooltip(req.scope.Name)
			ui.Text(req.src.Path).Style(caption, s.SingleLine(false), s.MaxLines(2)).Tooltip(req.src.Path)
		})
	}
	bpm, loud := ui.NewSignal(true), ui.NewSignal(true)
	workers := ui.NewSignal(strconv.Itoa(a.choices.EchoAnalysisWorkers))
	ui.Column().Style(s.Background(soft), s.Padding(15), s.Gap(12), s.Radius(10)).Children(func() {
		ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Checkbox(bpm, "BPM 分析").Style(s.Width(112))
			ui.Text("最多分析前 90 秒，节拍不可靠时留空").Style(caption, grow)
		})
		ui.Box().Style(rule)
		ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Checkbox(loud, "响度分析").Style(s.Width(112))
			ui.Text("测量整首的综合响度（LUFS）和真峰值").Style(caption, grow)
		})
		if len(req.ids) != 1 {
			ui.Box().Style(rule)
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Text("并发分析").Style(label)
				analysisWorkerPicker(workers)
				ui.Text("机械硬盘可适当调低").Style(caption, grow)
			})
		}
	})
	note := "只补缺失项，不改动音乐文件和草稿。停止后保留已写回的结果。"
	if whole {
		note = "无需导入，逐首将缺失的结果写回 ECHO。不改动音乐文件和草稿。停止后保留已写回的结果。"
	}
	if req.ids != nil {
		note += "未关联的歌曲按完整路径匹配，关联保存在 MeikoTag。"
	}
	ui.Text(note).Style(s.FontSize(13), s.TextColor(body), s.LineHeight(1.55))
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Show(func() bool { return !bpm.Get() && !loud.Get() }, func() {
			ui.Text("请至少选择一项分析").Style(caption)
		})
		ui.Spacer()
		action("", "取消", button, closeDialog)
		action("", "开始分析", primary, func() {
			run := *req
			run.src = source.Peek()
			if run.src.Path == "" {
				return
			}
			n, _ := strconv.Atoi(workers.Peek())
			opts := echo.AnalysisOptions{BPM: bpm.Peek(), Loudness: loud.Peek(), Workers: n}
			closeDialog()
			a.runEchoAnalysis(&run, opts)
		}).Disabled(func() bool {
			return source.Get().Path == "" || !bpm.Get() && !loud.Get() || a.echoBusy()
		})
	})
}

func analysisWorkerPicker(workers *ui.Signal[string]) {
	options := make([]string, echo.MaxAnalysisWorkers+1)
	for i := range options {
		options[i] = strconv.Itoa(i)
	}
	auto := "自动 · " + strconv.Itoa(echo.AnalysisOptions{}.WorkerCount()) + " 首"
	ui.SelectNamed(workers, options, func(v string) string {
		if v == "0" {
			return auto
		}
		return v + " 首"
	}).Label("并发分析数量").Style(s.Width(144)).Tooltip("时长接近的歌曲可共用解码进程。每首完成后单独校验并写回 ECHO。")
}
