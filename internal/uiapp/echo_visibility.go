package uiapp

import "meikotag/internal/lyrics"

func (a *App) echoVisible() bool { return !a.hideEcho.Get() }

func (a *App) echoBusy() bool {
	return a.scanning.Get() || a.writing.Get() || a.hideEcho.Get()
}

// Keep file formats and links intact. Only optional lookups and UI change.
func (a *App) echoVisibilityChanged() {
	a.savePrefs()
	e := a.current.Peek()
	if !a.hideEcho.Peek() {
		if e != nil {
			a.reloadEchoDetails(e)
		}
		return
	}
	a.openEcho.Set(false)
	a.echoAnalysis.Set(nil)
	if a.filter.Peek() == "echo" {
		a.filter.Set("all")
	}
	if a.tab.Peek() == "echo" {
		a.tab.Set("tags")
	}
	if e != nil && len(e.echo) > 0 {
		e.echo = nil
		e.fields.Update(inc)
		e.version.Update(inc)
	}
}

func (a *App) reloadEchoDetails(e *editor) {
	id := e.record.ID
	ctx := e.sidecarCtx
	if ctx == nil || id == 0 || a.hideEcho.Peek() {
		return
	}
	go func() {
		details := a.db.EchoDetails(ctx, id)
		a.c.Post(func() {
			if ctx.Err() != nil || a.hideEcho.Peek() || a.current.Peek() != e || len(details) == 0 {
				return
			}
			e.echo = details
			e.fields.Update(inc)
			e.version.Update(inc)
		})
	}()
}

func neutralFormat(format string) string {
	if format == lyrics.EchoJSON {
		return "多轨 JSON"
	}
	return format
}

func (a *App) formatName(format string) string {
	if a.hideEcho.Get() {
		return neutralFormat(format)
	}
	return format
}
