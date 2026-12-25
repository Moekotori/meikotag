package uiapp

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"meikotag/internal/echo"
	"meikotag/internal/library"
	"meikotag/internal/media"
)

var fields = map[string]string{
	"ARTISTS": "独立艺人列表", "ALBUMARTISTS": "独立专辑艺人列表", "MUSICBRAINZ_PARENTWORKID": "父作品 ID", "MUSICBRAINZ_MOVEMENTID": "乐章 ID", "ORIGINALDATE": "原始发行日期", "RELEASETYPE": "发行类型", "RELEASESTATUS": "发行状态",
	"MUSICBRAINZ_RELEASETRACKID": "MusicBrainz 发行曲目 ID",
	"TAGS":                       "个人标签", "REPLAYGAIN_TRACK_GAIN": "单曲增益", "REPLAYGAIN_ALBUM_GAIN": "整专增益", "REPLAYGAIN_TRACK_PEAK": "单曲峰值", "REPLAYGAIN_ALBUM_PEAK": "整专峰值", "R128_TRACK_GAIN": "单曲 R128 增益", "R128_ALBUM_GAIN": "整专 R128 增益",
	"FEATURING": "合作艺人", "VERSION": "版本", "WORK": "作品", "MOVEMENT": "乐章", "MOVEMENTNUMBER": "乐章号", "MOVEMENTTOTAL": "总乐章数", "SHOWMOVEMENT": "显示乐章", "MUSICBRAINZ_WORKID": "作品 ID", "DISCOGS_RELEASE_ID": "Discogs 发行 ID", "DISCOGS_POSITION": "原始曲序", "DISCOGS_SUBTRACKS": "原始分段", "MEDIA": "介质", "DISCSUBTITLE": "碟片副标题", "PRODUCER": "制作人", "ENGINEER": "录音师", "ACOUSTID_ID": "AcoustID 标识",
	"ORIGINALTITLE": "原曲", "MIXER": "混音",
	"BWF_DESCRIPTION": "广播描述", "BWF_ORIGINATOR": "制作机构", "BWF_DATE": "录音日期",
	"TITLE": "曲名", "ARTIST": "艺术家", "ALBUM": "专辑", "ALBUMARTIST": "专辑艺术家", "TRACKNUMBER": "音轨号", "DISCNUMBER": "碟号", "DATE": "发行日期", "GENRE": "流派", "COMPOSER": "作曲", "BPM": "BPM", "COMMENT": "备注", "LYRICIST": "作词", "LABEL": "发行厂牌", "ISRC": "ISRC", "COPYRIGHT": "版权", "RELEASEDATE": "发布日", "TITLESORT": "曲名排序", "ARTISTSORT": "艺术家排序", "ALBUMSORT": "专辑排序", "ALBUMARTISTSORT": "专辑艺术家排序", "LYRICS": "歌词", "LANGUAGE": "语言", "CONDUCTOR": "指挥", "ARRANGER": "编曲", "MOOD": "情绪", "INITIALKEY": "调性", "GROUPING": "分组", "CATALOGNUMBER": "目录编号", "BARCODE": "条形码", "TRACKTOTAL": "总音轨数", "DISCTOTAL": "总碟数", "ENCODEDBY": "编码者", "SUBTITLE": "副标题", "ENCODING": "编码工具", "RELEASECOUNTRY": "发行地", "MUSICBRAINZ_TRACKID": "MusicBrainz 录音 ID", "MUSICBRAINZ_ALBUMID": "MusicBrainz 专辑 ID", "MUSICBRAINZ_ARTISTID": "艺人 ID", "MUSICBRAINZ_ALBUMARTISTID": "专辑艺人 ID", "MUSICBRAINZ_RELEASEGROUPID": "发行组 ID", "COMPILATION": "合辑", "PERFORMER": "演奏者",
}
var mainFields = strings.Fields("TITLE ARTIST ALBUM ALBUMARTIST DATE GENRE TRACKNUMBER DISCNUMBER COMPOSER LYRICIST COMMENT")
var classicalFields = strings.Fields("WORK MOVEMENT MOVEMENTNUMBER MOVEMENTTOTAL SHOWMOVEMENT MUSICBRAINZ_WORKID MUSICBRAINZ_PARENTWORKID MUSICBRAINZ_MOVEMENTID CONDUCTOR PERFORMER ARRANGER PRODUCER ENGINEER FEATURING VERSION MEDIA DISCSUBTITLE DISCOGS_RELEASE_ID DISCOGS_POSITION DISCOGS_SUBTRACKS")
var extraFields = strings.Fields("BPM INITIALKEY TRACKTOTAL DISCTOTAL ISRC LABEL LANGUAGE MOOD TAGS ARRANGER CONDUCTOR COPYRIGHT CATALOGNUMBER GROUPING BARCODE TITLESORT ARTISTSORT ALBUMSORT ALBUMARTISTSORT")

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
	return k == "ARTISTS" || k == "ALBUMARTISTS" || k == "LYRICIST" || k == "LABEL" || k == "LANGUAGE" || k == "ISRC" || k == "MOOD" || k == "TAGS" || k == "PERFORMER" || k == "ARRANGER" || k == "COMPOSER" || k == "CONDUCTOR" || k == "WORK" || k == "PRODUCER" || k == "ENGINEER" || k == "FEATURING" || k == "MUSICBRAINZ_WORKID" || k == "ARTIST" || k == "ALBUMARTIST" || k == "GENRE" || k == "MUSICBRAINZ_ARTISTID" || k == "MUSICBRAINZ_ALBUMARTISTID" || fields[k] == "" && !media.IsLyrics(k)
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

func (a *App) apply(e *editor, p media.Patch) { a.applyProfile(e, p, "") }
func (a *App) applyProfile(e *editor, p media.Patch, profile string) {
	if a.current.Peek() != e || a.writing.Peek() {
		return
	}
	if p.ChangeCover && e.patch.Pictures != nil && p.Pictures == nil {
		p.Pictures = e.patch.Pictures.ReplaceMain(p.Cover)
		p.Cover = p.Pictures.Patch().Cover
		if err := p.Pictures.Validate(); err != nil {
			a.notice(err)
			return
		}
	}
	for k, v := range p.Tags {
		e.changeField(k, v)
	}
	if p.ChangeCover {
		e.changeArtwork(p)
		a.thumbs.showActive(e)
	}
	a.publishProfile(e, "", profile)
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
		})
	}()
}
func (a *App) pickCover(e *editor) {
	a.readArt(e, a.chooseFile("选择封面", []string{"jpg", "jpeg", "png", "webp", "gif"}))
}
func (a *App) exportCover(e *editor) {
	a.exportPicture(e, e.art(), "cover")
}
func (a *App) exportPicture(e *editor, b []byte, stem string) {
	mime, err := media.CheckCover(b)
	if err != nil {
		a.notice(err)
		return
	}
	ext := strings.TrimPrefix(mime, "image/")
	if ext == "jpeg" {
		ext = "jpg"
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出封面", DefaultPath: filepath.Join(filepath.Dir(e.record.Path), stem+"."+ext), Filters: []mygo.FileFilter{{Name: "图片", Extensions: []string{ext}}}})
	if err != nil || path == "" {
		a.notice(err)
		return
	}
	if !strings.EqualFold(filepath.Ext(path), "."+ext) {
		a.notice(errors.New("请保留图片的原始扩展名"))
		return
	}
	if !a.canWrite() {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.writing.Set(true)
	a.status.Set("正在导出封面…")
	a.jobCancel = cancel
	go func() {
		defer cancel()
		err := media.ExportCover(ctx, path, b)
		a.c.Post(func() {
			a.jobCancel = nil
			a.status.Set("")
			a.writing.Set(false)
			if err != nil {
				a.notice(err)
			} else {
				a.c.Toast("封面已导出")
			}
		})
	}()
}

// Remove a completed draft from the filtered list only after an explicit
// restore. Requerying on every keystroke can unmount an active text field.
func (a *App) afterRestore(id int64) {
	if a.usesDrafts() && (a.filter.Peek() != "dirty" || !a.dirty.PeekHas(id) || a.search.Peek() != "") {
		a.clearChecks()
		a.refresh(0, false)
	}
}

func (a *App) reload() {
	id := a.active.Peek()
	if id == 0 || a.writing.Peek() {
		return
	}
	fn := func() {
		a.forgetHistory([]int64{id})
		if _, dirty := a.drafts[id]; dirty {
			a.replaceDraft(id, draft{})
			a.rememberDrafts(changeset{id: {}})
		}
		a.load(id)
		a.afterRestore(id)
	}
	if a.dirty.PeekHas(id) {
		a.ask("放弃当前歌曲的修改？", "将从文件重新读取标签，其他曲目的草稿会保留。", "放弃修改并重读", fn)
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
	if e == nil || e.patch.Empty() {
		return
	}
	a.savePrepared(e, e.patch, false)
}
func (a *App) savePrepared(e *editor, p media.Patch, forceBackup bool) {
	if a.current.Peek() != e || !a.canWrite() || p.Empty() {
		return
	}
	if e.stale {
		a.conflict.Set(e)
		return
	}
	a.player.reset()
	a.status.Set("正在保存 " + e.record.DisplayTitle())
	a.writing.Set(true)
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	p.Tags = p.Tags.Copy()
	backup := forceBackup || a.backup.Peek()
	var related []int64
	plain := a.filter.Peek() == "all" && a.search.Peek() == "" && !a.querying.Peek()
	if plain {
		related = a.affectedTitles(e.record, p)
	}
	seq := a.querySeq
	cover := e.cover.Peek()
	filled := a.drafts[e.record.ID].filled
	go func() {
		defer cancel()
		ctx, closeSession := library.EchoSession(ctx)
		defer closeSession()
		id := e.record.ID
		err := a.journal.flush()
		edit := a.db.EditVersion(id)
		if err == nil {
			err = a.db.CheckEdit(ctx, id, edit)
		}
		if err == nil {
			err = a.db.CheckEcho(ctx, id, e.record.Path)
		}
		var after media.Record
		var rec media.Receipt
		if err == nil {
			after, rec, err = media.SaveGuarded(ctx, e.record, p, backup, func() error {
				if err := a.db.CheckEcho(ctx, id, e.record.Path); err != nil {
					return err
				}
				return a.db.CheckEdit(ctx, id, edit)
			})
		}
		var ix error
		var counts library.Counts
		var snapshots, counted bool
		var peers map[int64]string
		if err == nil {
			a.notifyEchoSaved(after.Path, rec.Before, rec.After, e.record.Tags.First("BPM") != after.Tags.First("BPM"))
			ix = a.db.RecordFill(after, rec, filled, edit)
			if ix == nil && plain {
				var statErr error
				counts, snapshots, statErr = a.db.Statistics(ctx)
				if statErr == nil {
					peers, statErr = a.refreshPeerPaths(ctx, related)
				}
				counted = statErr == nil
			}
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			if err != nil {
				if errors.Is(err, media.ErrChanged) && a.current.Peek() == e {
					a.loader.compareID = id
					a.load(id)
				} else {
					a.notice(err)
				}
				return
			}
			a.forgetHistory([]int64{id})
			a.replaceDraft(id, draft{})
			if ix == nil && cover != nil && len(after.Cover) > 0 {
				// Save verified the artwork bytes, even for a text-only edit.
				a.thumbs.remember(artworkKey(after.Summary), cover)
			}
			a.draftSeq++
			if a.active.Peek() == id {
				// load checks both the index and the live file stamp before
				// reusing the record that Save just read for verification.
				if ix == nil {
					a.loader.cached = &after
				}
				a.load(id)
			}
			if !counted || seq != a.querySeq || !a.updateSavedRow(after.Summary, counts, snapshots, peers) {
				a.refresh(0, false)
			}
			if ix != nil {
				if errors.Is(ix, library.ErrRepairUnrecorded) {
					a.c.Toast(library.IndexRescanPrefix + ix.Error())
					return
				}
				a.repairCount++
				a.c.ToastAction("标签已保存，索引更新失败 · "+ix.Error(), "修复索引", a.repairIndexes)
				return
			}
			if a.mode.Peek() == simpleMode {
				a.hideTips.Set(true)
			}
			message := "已保存 · " + after.DisplayTitle()
			if after.ExternalTags() {
				message = "已保存独立标签 · " + filepath.Base(media.TagPath(after.Path))
			} else if len(e.echo) > 0 {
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
func (a *App) confirmRestore(id int64, receipt media.Receipt) {
	desc := "将恢复上一次保存前的完整音频文件。"
	if receipt.SidecarBackup() {
		desc = "只恢复独立标签，音频文件不会改变。上次保存前没有独立标签时，会移除新建的 .meikotag 文件。"
	}
	a.ask("恢复备份？", desc, "恢复", func() { a.undo(id, receipt) })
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
		var r media.Record
		ctx, closeSession := library.EchoSession(a.ctx)
		defer closeSession()
		err := a.db.CheckEcho(ctx, id, receipt.Path)
		if err == nil {
			var bpmChanged bool
			r, bpmChanged, err = media.RestoreWithBPM(receipt, func() error {
				if err := a.db.CheckEcho(ctx, id, receipt.Path); err != nil {
					return err
				}
				return a.db.CheckEdit(ctx, id, 0)
			})
			if err == nil {
				a.notifyEchoSaved(r.Path, receipt.After, r.Stamp, bpmChanged)
				err = a.db.RecordSave(r.Summary, media.Receipt{})
			}
		}
		a.c.Post(func() {
			a.writing.Set(false)
			if err != nil {
				a.notice(err)
				return
			}
			a.forgetHistory([]int64{id})
			if a.active.Peek() == id {
				r.ID = id
				a.loader.cached = &r
				a.load(id)
			}
			a.refresh(0, false)
			if receipt.SidecarBackup() {
				a.c.Toast("已恢复保存前的独立标签状态")
			} else {
				a.c.Toast("已恢复上一次保存前的音频文件")
			}
		})
	}()
}
func (a *App) relink() {
	id := a.active.Peek()
	if id == 0 || !a.canWrite() {
		return
	}
	path := a.chooseFile("重新关联缺失的音频", media.Extensions)
	if path == "" {
		return
	}
	pending, hasDraft := a.drafts[id]
	version := a.draftSeq
	go func() {
		old, err := a.db.Track(id)
		if err == nil && hasDraft && pending.onDisk {
			pending, err = readDraft(a.ctx, a.db, id)
		}
		if err != nil {
			a.c.Post(func() { a.notice(err) })
			return
		}
		r, err := media.Read(path)
		if err != nil {
			a.c.Post(func() { a.notice(err) })
			return
		}
		linked, backups, err := a.db.RemovalImpact(a.ctx, slices.Values([]int64{id}))
		a.c.Post(func() {
			if err != nil {
				a.notice(err)
				return
			}
			detail := old.Path + "\n→ " + path + "\n只更新索引，音频内容不变。"
			if linked > 0 {
				detail += " ECHO 关联需重新导入后才能写入。"
			}
			if backups > 0 {
				detail += " 上一版备份仍在原目录。"
			}
			if version != a.draftSeq {
				a.c.Toast("草稿已变更，请重新选择文件")
				return
			}
			if hasDraft {
				if pending.revision == "" || pending.revision != r.Revision || pending.stamp != r.Stamp {
					a.c.Toast("新文件与草稿原件不匹配，请先导出或撤销草稿")
					return
				}
				detail += " 已核对并保留当前草稿。"
			}
			a.ask("将「"+old.DisplayTitle()+"」关联到此文件？", detail, "重新关联", func() {
				if version != a.draftSeq {
					a.c.Toast("草稿已变更，请重新选择文件")
					return
				}
				if !a.canWrite() {
					return
				}
				a.writing.Set(true)
				go func() {
					err := a.db.Relink(a.ctx, id, old.Path, r.Summary, false)
					a.c.Post(func() {
						a.writing.Set(false)
						if err != nil {
							a.notice(err)
							return
						}
						a.filter.Set("all")
						a.search.Set("")
						a.active.Set(id)
						a.load(id)
						a.refresh(0, false)
						a.c.Toast("已重新关联 · " + r.DisplayTitle())
					})
				}()
			})
		})
	}()
}
