package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"meikotag/internal/echo"
	"meikotag/internal/media"
)

var fields = map[string]string{
	"BWF_DESCRIPTION": "广播描述", "BWF_ORIGINATOR": "制作机构", "BWF_DATE": "录音日期",
	"TITLE": "曲名", "ARTIST": "艺术家", "ALBUM": "专辑", "ALBUMARTIST": "专辑艺术家", "TRACKNUMBER": "音轨号", "DISCNUMBER": "碟号", "DATE": "发行日期", "GENRE": "流派", "COMPOSER": "作曲", "BPM": "BPM", "COMMENT": "备注", "LYRICIST": "作词", "LABEL": "发行厂牌", "ISRC": "ISRC", "COPYRIGHT": "版权", "RELEASEDATE": "发布日", "TITLESORT": "曲名排序", "ARTISTSORT": "艺术家排序", "ALBUMSORT": "专辑排序", "ALBUMARTISTSORT": "专辑艺术家排序", "LYRICS": "歌词", "LANGUAGE": "语言", "CONDUCTOR": "指挥", "ARRANGER": "编曲", "MOOD": "情绪", "INITIALKEY": "调性", "GROUPING": "分组", "CATALOGNUMBER": "目录编号", "BARCODE": "条形码", "TRACKTOTAL": "总音轨数", "DISCTOTAL": "总碟数", "ENCODEDBY": "编码者", "SUBTITLE": "副标题", "ENCODING": "编码工具", "RELEASECOUNTRY": "发行地", "MUSICBRAINZ_TRACKID": "MusicBrainz 录音 ID", "MUSICBRAINZ_ALBUMID": "MusicBrainz 专辑 ID", "MUSICBRAINZ_ARTISTID": "艺人 ID", "MUSICBRAINZ_ALBUMARTISTID": "专辑艺人 ID", "MUSICBRAINZ_RELEASEGROUPID": "发行组 ID", "COMPILATION": "合辑", "PERFORMER": "演奏者",
}
var mainFields = strings.Fields("TITLE ARTIST ALBUM ALBUMARTIST DATE GENRE TRACKNUMBER DISCNUMBER COMPOSER LYRICIST COMMENT")
var extraFields = strings.Fields("BPM INITIALKEY TRACKTOTAL DISCTOTAL ISRC LABEL LANGUAGE MOOD ARRANGER CONDUCTOR COPYRIGHT CATALOGNUMBER GROUPING BARCODE TITLESORT ARTISTSORT ALBUMSORT ALBUMARTISTSORT")

func fieldName(k string) string {
	if name := fields[k]; name != "" {
		return name
	}
	if strings.HasPrefix(k, "LYRICS:") {
		return lyricName(k) + "歌词"
	}
	return k
}
func many(k string) bool {
	return k == "ARTIST" || k == "ALBUMARTIST" || k == "GENRE" || k == "MUSICBRAINZ_ARTISTID" || k == "MUSICBRAINZ_ALBUMARTISTID" || fields[k] == "" && !media.IsLyrics(k)
}
func fieldText(k string, vs []string) string {
	if many(k) || len(vs) > 1 {
		return echo.Join(vs)
	}
	return strings.Join(vs, "")
}
func fieldValues(k, text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if many(k) {
		return echo.Split(text)
	}
	return []string{text}
}
func inc(n int) int { return n + 1 }

func (a *App) changed(e *editor) {
	id := e.record.ID
	if e.patch.Empty() {
		delete(a.drafts, id)
		a.dirty.Delete(id)
	} else {
		stamp := e.record.Stamp
		if e.stale {
			stamp = a.drafts[id].stamp
		}
		a.drafts[id] = draft{stamp, e.patch}
		a.dirty.Add(id)
	}
	e.fields.Update(inc)
}
func (a *App) set(e *editor, k string, values []string) {
	if slices.Equal(e.record.Tags[k], values) {
		delete(e.patch.Tags, k)
	} else {
		e.patch.Tags[k] = values
	}
	a.changed(e)
}
func (a *App) apply(e *editor, p media.Patch) {
	if a.current.Peek() != e || a.writing.Peek() {
		return
	}
	for k, v := range p.Tags {
		a.set(e, k, v)
	}
	if p.ChangeCover {
		e.patch.ChangeCover = !bytes.Equal(p.Cover, e.record.Cover) || len(p.Cover) == 0 && e.record.HasCover
		e.patch.Cover = p.Cover
		if !e.patch.ChangeCover {
			e.patch.Cover = nil
		}
		a.thumbs.showActive(e)
		a.changed(e)
	}
	e.version.Update(inc)
}
func (a *App) readArt(e *editor, path string) {
	if path == "" {
		return
	}
	go func() {
		b, err := media.LoadCover(path)
		a.c.Post(func() {
			if a.current.Peek() != e {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			a.apply(e, media.Patch{ChangeCover: true, Cover: b})
			a.c.Toast("已更换封面，保存后写入文件")
		})
	}()
}
func (a *App) pickCover(e *editor) {
	a.readArt(e, a.chooseFile("选择封面", []string{"jpg", "jpeg", "png", "webp", "gif"}))
}
func (a *App) exportCover(e *editor) {
	b := e.art()
	mime, err := media.CheckCover(b)
	if err != nil {
		a.notice(err)
		return
	}
	ext := strings.TrimPrefix(mime, "image/")
	if ext == "jpeg" {
		ext = "jpg"
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出封面", DefaultPath: filepath.Join(filepath.Dir(e.record.Path), "cover."+ext), Filters: []mygo.FileFilter{{Name: "图片", Extensions: []string{ext}}}})
	if err != nil || path == "" {
		a.notice(err)
		return
	}
	if !strings.EqualFold(filepath.Ext(path), "."+ext) {
		a.notice(errors.New("请保留图片的原始扩展名"))
		return
	}
	if err = os.WriteFile(path, b, 0644); err != nil {
		a.notice(err)
	} else {
		a.c.Toast("封面已导出")
	}
}

func (a *App) reload() {
	id := a.active.Peek()
	if id == 0 || a.writing.Peek() {
		return
	}
	fn := func() { delete(a.drafts, id); a.dirty.Delete(id); a.load(id) }
	if a.dirty.PeekHas(id) {
		a.ask("丢弃当前草稿？", "其他曲目的修改仍会保留。", "重新读取", fn)
	} else {
		fn()
	}
}
func (a *App) canWrite() bool {
	if a.writing.Peek() || a.scanning.Peek() {
		a.c.Toast("请等待当前任务完成，或在状态栏停止")
		return false
	}
	return true
}
func (a *App) save() {
	e := a.current.Peek()
	if e == nil || e.patch.Empty() || !a.canWrite() {
		return
	}
	if e.stale {
		a.notice(media.ErrChanged)
		return
	}
	a.player.reset()
	a.status.Set("正在保存 " + e.record.DisplayTitle())
	a.writing.Set(true)
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	p := e.patch
	p.Tags = p.Tags.Copy()
	backup := a.backup.Peek()
	go func() {
		defer cancel()
		id := e.record.ID
		err := a.db.CheckEcho(ctx, id, e.record.Path)
		var after media.Record
		var rec media.Receipt
		if err == nil {
			after, rec, err = media.Save(ctx, e.record, p, backup)
		}
		var ix error
		if err == nil {
			ix = a.db.RecordSave(after.Summary, rec)
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			if err != nil {
				a.notice(err)
				return
			}
			delete(a.drafts, id)
			a.dirty.Delete(id)
			if a.active.Peek() == id {
				a.load(id)
			}
			a.refresh(0, false)
			if ix != nil {
				a.notice(fmt.Errorf("音频已保存，索引更新失败 · %w", ix))
				return
			}
			message := "已保存 · " + after.DisplayTitle()
			if len(e.echo) > 0 {
				message = "已写入音频，ECHO 可通过目录监听或增量扫描更新"
			}
			if rec.Backup != "" {
				a.c.ToastAction(message, "撤销", func() { a.undo(id, rec) })
			} else {
				a.c.Toast(message)
			}
		})
	}()
}
func (a *App) undo(id int64, receipt media.Receipt) {
	if !a.canWrite() {
		return
	}
	if a.dirty.PeekHas(id) {
		a.c.Toast("当前有草稿，请先保存或丢弃")
		return
	}
	a.player.reset()
	a.writing.Set(true)
	go func() {
		err := a.db.CheckEcho(a.ctx, id, receipt.Path)
		if err == nil {
			var r media.Record
			r, err = media.Restore(receipt)
			if err == nil {
				err = a.db.RecordSave(r.Summary, media.Receipt{})
			}
		}
		a.c.Post(func() {
			a.writing.Set(false)
			if err != nil {
				a.notice(err)
				return
			}
			if a.active.Peek() == id {
				a.load(id)
			}
			a.refresh(0, false)
			a.c.Toast("已恢复上一次保存前的文件")
		})
	}()
}
