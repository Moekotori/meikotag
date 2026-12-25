package uiapp

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

// Freeze the destination and selection before leaving the picker. A nil
// selection means the ECHO scope, never the current MeikoTag search results.
type echoAnalysisRequest struct {
	src   echo.Source
	scope echo.Scope
	ids   []int64
}

func (a *App) confirmAnalysis(src echo.Source, scope echo.Scope, ids []int64) {
	if a.hideEcho.Peek() || !a.canWrite() || ids != nil && len(ids) == 0 {
		return
	}
	a.echoAnalysis.Set(&echoAnalysisRequest{src: src, scope: scope, ids: ids})
}

func (a *App) echoAnalysisDialog(req *echoAnalysisRequest, panel ui.Element) {
	closeDialog := func() { a.echoAnalysis.Set(nil) }
	panel.Style(s.Width(510), s.MaxWidth(s.Percent(93)), s.Padding(24), s.Gap(16), s.Radius(16), enter)
	dialogTitle("audio-lines", "分析并写回 ECHO", closeDialog)
	ui.Column().Style(s.Gap(5)).Children(func() {
		ui.Text(req.scope.Name).Style(subhead).Tooltip(req.scope.Name)
		ui.Text(req.src.Path).Style(caption, s.SingleLine(false), s.MaxLines(2)).Tooltip(req.src.Path)
	})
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
			n, _ := strconv.Atoi(workers.Peek())
			opts := echo.AnalysisOptions{BPM: bpm.Peek(), Loudness: loud.Peek(), Workers: n}
			closeDialog()
			a.runEchoAnalysis(req, opts)
		}).Disabled(func() bool {
			return !bpm.Get() && !loud.Get() || a.scanning.Get() || a.writing.Get() || a.hideEcho.Get()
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
