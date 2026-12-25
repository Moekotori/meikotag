package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/library"
	"meikotag/internal/uiapp"
)

func main() {
	dir, dirErr := os.UserConfigDir()
	dbPath := flag.String("library", filepath.Join(dir, "meikotag", "library.sqlite"), "曲库索引文件")
	echoStdin := flag.Bool("echo-stdin", false, "从标准输入读取 ECHO 补全选曲")
	args := os.Args[1:]
	desktop := runtime.GOOS == "linux" && desktopCommand(args)
	if desktop {
		args = args[1:]
	} // keep the -- that separates paths from options
	flag.CommandLine.Parse(args)
	if dirErr != nil && *dbPath == filepath.Join(dir, "meikotag", "library.sqlite") {
		fmt.Fprintln(os.Stderr, dirErr)
		os.Exit(1)
	}
	paths := flag.Args()
	complete := *echoStdin || os.Getenv("MEIKOTAG_ECHO_COMPLETE") == "1"
	_ = os.Unsetenv("MEIKOTAG_ECHO_COMPLETE")
	source := os.Getenv("MEIKOTAG_ECHO_DATABASE")
	_ = os.Unsetenv("MEIKOTAG_ECHO_DATABASE")
	var inputErr error
	if *echoStdin {
		paths, inputErr = echoSelection(os.Stdin)
	}
	mygo.App.SetName(uiapp.Name)
	if desktop && !complete && !mygo.App.RequestSingleInstanceLock() {
		return
	}
	var receipts *os.File
	if complete && os.Getenv("MEIKOTAG_ECHO_RECEIPTS") == "1" {
		// ECHO can quit while this editor still owns unsaved drafts. A broken
		// stdout pipe must return EPIPE, never terminate the Unix process.
		if runtime.GOOS != "windows" {
			signal.Ignore(syscall.SIGPIPE)
		}
		receipts = os.Stdout
		_ = os.Unsetenv("MEIKOTAG_ECHO_RECEIPTS")
	}
	// Overlap native startup with verification, migrations and preferences.
	// The single window is usable even when an old FTS index takes time.
	ready := make(chan struct{})
	var store *library.Store
	var create func() *uiapp.App
	var openErr error
	go func() {
		defer close(ready)
		store, openErr = library.Open(*dbPath)
		if openErr == nil {
			echo.RegisterEditor()
			create = uiapp.PrepareEditor(store, paths)
		}
	}()
	var app *uiapp.App
	var pending []string
	openDocument := func(path string) {
		if app != nil {
			app.OpenDocument(path)
		} else if len(pending) <= uiapp.DocumentLimit {
			// One extra entry signals overflow once a window can show the warning.
			pending = append(pending, path)
		}
	}
	if runtime.GOOS == "darwin" {
		mygo.App.OnOpenFile(openDocument)
	} else if desktop && !complete {
		mygo.App.OnSecondInstance(func(args []string, wd string) {
			if !desktopCommand(args) {
				return
			}
			if app != nil {
				app.FocusDesktop()
			}
			for _, path := range args[2:] {
				if path = desktopPath(path, wd); path != "" {
					openDocument(path)
				}
			}
		})
	}
	mygo.App.WhenReady(func() {
		var w *mygo.Window
		shown, mountedView := false, false
		view := func() {
			c := ui.Current()
			mounted := ui.NewSignal(false)
			loaded := func() {
				if openErr != nil {
					if complete && source != "" {
						fmt.Fprintln(os.Stdout, "ECHO-FAILED")
					}
					fmt.Fprintln(os.Stderr, openErr)
					_, _ = mygo.Dialog.Message(mygo.MessageOptions{Title: uiapp.Name, Type: mygo.MessageError, Message: "无法打开曲库索引", Detail: openErr.Error()})
					mygo.App.Quit()
					return
				}
				app = create()
				if !complete {
					app.AddLaunchDocuments(pending)
				} else {
					for _, path := range pending {
						app.OpenDocument(path)
					}
				}
				pending = nil
				create = nil
				app.EnableEchoNotifications()
				if complete {
					app.CompleteEchoRequest(inputErr, receipts, source)
				}
				app.Attach(w)
				mounted.Set(true)
			}
			ui.DynamicOn(mounted.Get, func(ok bool) {
				if !ok {
					uiapp.OpeningIndex()
					return
				}
				app.View()
				mountedView = true
				if shown {
					app.WindowReady()
				}
			})
			closed := make(chan struct{})
			ui.OnCleanup(func() { close(closed) })
			go func() {
				select {
				case <-closed:
					return
				case <-ready:
				}
				c.Post(func() {
					select {
					case <-closed:
						return
					default:
						loaded()
					}
				})
			}()
		}
		work := mygo.Screen.PrimaryDisplay().WorkArea
		width, height := 1420, 888
		if work.Width > 0 && work.Height > 0 {
			width = max(940, min(width, work.Width-40))
			height = max(580, min(height, work.Height-36))
		}
		w = mygo.NewWindow(mygo.WindowOptions{
			Title: uiapp.Name, Width: width, Height: height, MinWidth: min(990, width), MinHeight: min(640, height),
			StateKey: "workspace-v1", TitleBarStyle: mygo.TitleBarHiddenInset, Hidden: true,
			TitleBarHeight: 43, BackgroundColor: "#ffffff", Content: ui.View(view),
		})
		prepareHostInput(w)
		_ = w.SetIcon(uiapp.Logo())
		w.OnReadyToShow(func() {
			shown = true
			if mountedView {
				app.WindowReady()
			}
		})
		w.Show()
	})
	runErr := mygo.App.Run()
	if err := runErr; err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if app != nil {
		app.CloseEchoNotifications()
	}
	select {
	case <-ready:
		if store != nil {
			store.Close()
		}
	default: // Early close during a slow migration must not block exit.
	}
	if runErr != nil {
		os.Exit(1)
	}
}
