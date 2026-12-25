package uiapp

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"meikotag/internal/echo"
	"meikotag/internal/lyrics"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

const (
	webSource  = "web"
	echoSource = "echo"
	fileSource = "sidecars"
)

// A second possible source for the same lane is ambiguous. Never pick it
// according to filesystem order or merge unrelated versions automatically.
func companionTracks(ctx context.Context, files []string) (media.Tags, error) {
	tags, err := readCompanions(ctx, files, "", "", nil)
	if err != nil {
		return nil, err
	}
	if err := (media.Patch{Tags: tags}).Validate(); err != nil {
		return nil, err
	}
	return tags, nil
}

// Batch import keeps both the original ECHO document and split tags.
// The editor loads that document once so vocal roles and word metadata
// cannot be overwritten by the same tracks exported as separate files.
func readCompanions(ctx context.Context, files []string, forced, charset string, desk *lyricImport) (media.Tags, error) {
	tags := media.Tags{}
	var echoTracks map[string][]string
	total := 0
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !lyrics.Supported(path) {
			return nil, fmt.Errorf("请选择歌词文件")
		}
		key := forced
		if key == "" {
			key = lyrics.CompanionIn(path, files)
		}
		doc, err := lyrics.Open(path, charset)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(doc.Text) == "" {
			if desk != nil {
				return nil, fmt.Errorf("歌词文件为空 · %s", filepath.Base(path))
			}
			continue
		}
		if doc.Alternative != nil {
			if desk == nil || len(files) > 1 {
				return nil, fmt.Errorf("%s 的编码不确定，请单独导入并选择编码", filepath.Base(path))
			}
			desk.ambiguous = &doc
			desk.key = key
		}
		total += len(doc.Text)
		if total > media.MaxText {
			return nil, fmt.Errorf("歌词文件合计超过 4 MiB")
		}
		kind := lyrics.Detect(doc.Text)
		if desk != nil {
			desk.files = append(desk.files, lyricName(key)+"   ·   "+filepath.Base(path)+"   ·   "+neutralFormat(kind)+"   ·   "+doc.Encoding)
		}
		if key == lyrics.Main && kind == lyrics.EchoJSON && (desk == nil || len(files) > 1) {
			key = "LYRICS:ECHO"
			echoTracks, err = lyrics.EchoTracks(doc.Text)
			if err != nil {
				return nil, err
			}
		}
		if len(tags[key]) != 0 {
			return nil, fmt.Errorf("发现多份%s，请单独选择 · %s", lyricName(key), filepath.Base(path))
		}
		tags[key] = []string{doc.Text}
	}
	for k, v := range echoTracks {
		if len(tags[k]) > 0 && !lyrics.SameTrack(k, tags.First(k), v[0]) {
			return nil, fmt.Errorf("多轨文档和同名文件中的%s不一致，请单独选择", lyricName(k))
		}
		if desk != nil {
			delete(tags, k)
		} else if len(tags[k]) == 0 {
			tags[k] = v
		}
	}
	if desk != nil {
		if rich := tags.First("LYRICS:ECHO"); rich != "" {
			if len(tags[lyrics.Main]) > 0 {
				return nil, fmt.Errorf("多轨文档与原文无法对齐，请单独选择")
			}
			tags[lyrics.Main] = []string{rich}
			delete(tags, "LYRICS:ECHO")
		}
		for k := range tags {
			desk.lanes[k] = tags.First(k)
		}
	}
	return tags, nil
}
func (a *App) importCompanions(e *editor, paths []string) {
	go func() {
		tags, err := companionTracks(a.ctx, paths)
		a.c.Post(func() {
			if a.current.Peek() != e || a.writing.Peek() {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			keys := tags.LyricsKeys()
			if len(keys) == 0 {
				a.c.Toast("没有可载入的歌词")
				return
			}
			var replace []string
			for _, k := range keys {
				old := e.values(k)
				if len(tags[k]) == 1 && firstValue(old) == tags[k][0] || slices.Equal(old, tags[k]) {
					delete(tags, k)
					continue
				}
				if len(old) > 0 {
					replace = append(replace, lyricName(k))
				}
			}
			apply := func() {
				if a.current.Peek() != e || a.writing.Peek() {
					return
				}
				if len(tags) > 0 {
					a.applyLyricTracks(e, tags)
				}
				e.lyricKey.Set(keys[0])
				a.tab.Set("lyrics")
				if len(tags) > 1 {
					a.c.Toast(fmt.Sprintf("已载入 %d 条歌词轨", len(tags)))
				}
			}
			if len(replace) > 0 {
				a.ask("替换已有歌词轨？", "将更新草稿中的"+strings.Join(replace, "、")+"，其他轨道保持原样。", "载入", apply)
			} else {
				apply()
			}
		})
	}()
}

func (a *App) offlinePatch(ctx context.Context, r media.Record, j job) (media.Patch, string, error) {
	patch := media.Patch{Tags: media.Tags{}}
	var note string
	if j.source == echoSource {
		info := a.db.EchoDetails(ctx, r.ID)
		if len(info) == 0 {
			return patch, "没有关联的 ECHO 曲库", nil
		}
		if len(info) > 1 {
			return patch, "关联多个曲库，请在 ECHO 页选择来源", nil
		}
		d := info[0]
		if d.Warning != "" {
			return patch, d.Warning, nil
		}
		note = d.Name
		if j.scope != match.OnlyLyrics {
			patch = (echo.TableRow{Tags: d.Tags}).Patch(r)
		}
		if j.scope != match.OnlyTags {
			for k, v := range d.Lyrics {
				patch.Tags[k] = v
			}
			if d.Document != "" {
				patch.Tags["LYRICS:ECHO"] = []string{d.Document}
			}
		}
	} else {
		files := lyrics.FindSidecars(ctx, r.Path)
		if len(files) == 0 {
			return patch, "没有同名歌词", ctx.Err()
		}
		tracks, err := companionTracks(ctx, files)
		if err != nil {
			return patch, "", err
		}
		patch.Tags = tracks
		note = "同名歌词"
	}
	for key, vs := range patch.Tags {
		if len(vs) == 1 && media.IsLyrics(key) {
			vs = media.KeepOtherLyrics(r.Tags[key], vs[0])
			patch.Tags[key] = vs
		}
		if len(vs) == 0 || slices.Equal(vs, r.Tags[key]) || j.emptyOnly && len(r.Tags[key]) > 0 {
			delete(patch.Tags, key)
		}
	}
	return patch, note, nil
}
