package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/uiapp"
)

func main() {
	dir, _ := os.UserConfigDir()
	dbPath := flag.String("library", filepath.Join(dir, "meikotag", "library.sqlite"), "曲库索引文件")
	echoStdin := flag.Bool("echo-stdin", false, "从标准输入读取 ECHO 补全选曲")
	flag.Parse()
	paths := flag.Args()
	complete := *echoStdin || os.Getenv("MEIKOTAG_ECHO_COMPLETE") == "1"
	_ = os.Unsetenv("MEIKOTAG_ECHO_COMPLETE")
	var inputErr error
	if *echoStdin {
		paths, inputErr = echoSelection(os.Stdin)
	}
	mygo.App.SetName(uiapp.Name)
	store, err := library.Open(*dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		mygo.App.WhenReady(func() {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{Title: uiapp.Name, Type: mygo.MessageError, Message: "无法打开曲库索引", Detail: err.Error()})
			mygo.App.Quit()
		})
	} else {
		defer store.Close()
		registerEchoEditor()
		app := uiapp.New(store, paths)
		app.EnableEchoNotifications()
		defer app.CloseEchoNotifications()
		if complete {
			var receipts *os.File
			if os.Getenv("MEIKOTAG_ECHO_RECEIPTS") == "1" {
				receipts = os.Stdout
				_ = os.Unsetenv("MEIKOTAG_ECHO_RECEIPTS")
			}
			app.CompleteEchoSelection(inputErr, receipts)
		}
		mygo.App.WhenReady(func() {
			work := mygo.Screen.PrimaryDisplay().WorkArea
			width, height := 1420, 888
			if work.Width > 0 && work.Height > 0 {
				width = max(940, min(width, work.Width-40))
				height = max(580, min(height, work.Height-36))
			}
			w := mygo.NewWindow(mygo.WindowOptions{
				Title: uiapp.Name, Width: width, Height: height, MinWidth: min(990, width), MinHeight: min(640, height),
				StateKey: "workspace-v1", TitleBarStyle: mygo.TitleBarHidden, Hidden: true,
				TitleBarHeight: 43, BackgroundColor: "#ffffff", Content: ui.View(app.View),
			})
			prepareHostInput(w)
			_ = w.SetIcon(uiapp.Logo())
			app.Attach(w)
			w.Show()
		})
	}
	if err = mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}
