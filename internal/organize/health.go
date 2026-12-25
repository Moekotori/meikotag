package organize

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"meikotag/internal/lyrics"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func ReleaseKey(t media.Tags) string {
	if t.HasIDConflict() || len(t["DISCOGS_RELEASE_ID"]) > 1 {
		return ""
	}
	if mb := t.First("MUSICBRAINZ_ALBUMID"); mb != "" {
		return "mb:" + fold(mb)
	}
	if dg := t.First("DISCOGS_RELEASE_ID"); dg != "" {
		return "discogs:" + dg
	}
	return ""
}

// On a disc with track 0 the total counts that track too.
func lastCount(highest int, numbers map[int]bool) int {
	if numbers[0] {
		return highest + 1
	}
	return highest
}

type Health struct {
	ByRelease bool
	// The caller owns image decoding and the scan's memory and I/O budget.
	// Invoke only for distinct bytes encountered during a deep inspection.
	CompareCovers func(first int, other []byte) (similar, known bool)
	byAlbum       map[string]*healthAlbum
	albums        []*healthAlbum
	issues        []Finding
}
type healthAlbum struct {
	members                      []int
	album, credit, release, date string
	cover, lastCover             [32]byte
	coverIndex                   int
	nearArt, uncompared          bool
	fields, art, invalid         bool
	total, highest               int
	discs                        map[int]*healthDisc
}
type healthDisc struct {
	numbers            map[int]bool
	total, highest     int
	duplicate, invalid bool
}

// Unreadable records a failed inspection without inferring missing tags
// from an empty record. Keep the row selectable even for an all-bad scope.
func (h *Health) Unreadable(i int, err error) {
	kind := "无法读取"
	if errors.Is(err, media.ErrInvalidAudio) {
		kind = "音频无效"
	}
	h.issues = append(h.issues, Finding{kind, err.Error(), []int{i}})
}

func (h *Health) Check(i int, r media.Record, deep bool) {
	flag := func(k, n string) { h.issues = append(h.issues, Finding{k, n, []int{i}}) }
	t := r.Tags
	var missing []string
	for _, v := range [][2]string{{r.Title, "曲名"}, {r.Artist, "艺术家"}, {r.Album, "专辑"}, {t.First("ALBUMARTIST"), "专辑艺术家"}, {t.First("TRACKNUMBER"), "轨号"}} {
		if strings.TrimSpace(v[0]) == "" {
			missing = append(missing, v[1])
		}
	}
	if len(missing) > 0 {
		flag("标签缺失", "缺少"+strings.Join(missing, "、"))
	}
	if why := t.CreditWarning(); why != "" {
		flag("署名待核对", why)
	}
	if t.ConflictingValue("MOVEMENT") || t.ConflictingValue("MOVEMENTNUMBER") || t.ConflictingValue("MOVEMENTTOTAL") {
		flag("乐章待核对", "存在不同乐章名或编号，请核对所属作品")
	}
	if t.HasIDConflict() || len(t["ISRC"]) > 1 || t.ConflictingValue("DISCOGS_RELEASE_ID") {
		flag("标识冲突", "存在多个录音或发行标识")
	}
	for _, s := range []string{r.Title, r.Artist, r.Album, t.First("ALBUMARTIST")} {
		if strings.Contains(s, "�") || strings.Contains(s, "锟斤拷") {
			flag("疑似乱码", "含替换字符，请核对原文和编码")
			break
		}
	}
	if t.ConflictingValue("COMPILATION") || t.ConflictingValue("RELEASECOUNTRY") {
		flag("发行信息冲突", "合辑标志或发行地存在多个不同值，请在扩展页核对")
	}
	if !r.HasCover {
		flag("缺封面", "未发现内嵌主封面")
	}
	if !r.HasLyrics && !match.Instrumental(r.Title) {
		flag("缺歌词", "未发现内嵌原文")
	}
	if deep {
		if len(r.Cover) > 0 {
			_, c, e := media.CoverInfo(r.Cover)
			if e != nil {
				flag("封面异常", e.Error())
			} else if min(c.Width, c.Height) < 500 {
				flag("封面异常", fmt.Sprintf("主封面仅 %d × %d", c.Width, c.Height))
			}
		}
		if r.HasLyrics {
			key := ""
			if t.First(lyrics.Main) == "" && t.First(lyrics.Word) == "" && t.First("LYRICS:ECHO") == "" {
				for _, k := range t.LyricsKeys() {
					if media.IsOriginal(k) {
						key = k
						break
					}
				}
			}
			sheet, e := lyrics.OpenSheet(t, r.Millis, key)
			if e != nil {
				flag("歌词异常", e.Error())
			} else {
				if len(sheet.Notes) > 0 {
					flag("歌词异常", strings.Join(sheet.Notes, "、"))
				}
				for j, c := range sheet.Cues {
					if r.Millis > 0 && max(c.Start, c.End) > r.Millis+500 {
						flag("歌词异常", fmt.Sprintf("第 %d 行超出音频时长", j+1))
						break
					}
				}
			}
		}
	}
	if r.Album == "" {
		if t.ConflictingValue("DISCNUMBER") || t.ConflictingValue("DISCTOTAL") {
			flag("碟号异常", "碟号或总碟数冲突")
		}
		if t.ConflictingValue("TRACKNUMBER") || t.ConflictingValue("TRACKTOTAL") {
			flag("轨号异常", "轨号或总轨数冲突")
		}
		return
	}
	if h.byAlbum == nil {
		h.byAlbum = map[string]*healthAlbum{}
	}
	dir := filepath.Dir(r.Path)
	folder := FolderDisc(r.Path)
	if folder != "" {
		dir = filepath.Dir(dir)
	}
	release := fold(t.First("MUSICBRAINZ_ALBUMID") + "\x00" + t.First("DISCOGS_RELEASE_ID") + "\x00" + t.First("MUSICBRAINZ_RELEASEGROUPID"))
	key := dir + "\x00" + fold(strings.TrimSpace(r.Album))
	if h.ByRelease {
		if id := ReleaseKey(t); id != "" {
			key = id
		}
	}
	credit := fold(strings.Join(t["ALBUMARTIST"], " / "))
	date := t.First("DATE")
	a := h.byAlbum[key]
	if a == nil {
		a = &healthAlbum{album: r.Album, credit: credit, release: release, date: date, discs: map[int]*healthDisc{}}
		h.byAlbum[key] = a
		h.albums = append(h.albums, a)
	}
	a.members = append(a.members, i)
	if credit != a.credit || release != a.release || date != a.date || r.Album != a.album {
		a.fields = true
	}
	if deep && len(r.Cover) > 0 {
		sum := sha256.Sum256(r.Cover)
		if a.cover == [32]byte{} {
			a.cover, a.coverIndex = sum, i
		} else if a.cover != sum && sum != a.lastCover && !a.art {
			similar, known := false, false
			if h.CompareCovers != nil {
				similar, known = h.CompareCovers(a.coverIndex, r.Cover)
			}
			switch {
			case !known:
				a.uncompared = true
			case similar:
				a.nearArt = true
			default:
				a.art = true
			}
			a.lastCover = sum
		}
	}
	disc := t.First("DISCNUMBER")
	if disc == "" {
		disc = folder
	}
	if disc == "" {
		disc = "1"
	}
	dn, dt, ok := trackPair(disc, t.First("DISCTOTAL"))
	ok = ok && !t.ConflictingValue("DISCNUMBER") && !t.ConflictingValue("DISCTOTAL")
	if !ok || dt > 0 && a.total > 0 && dt != a.total {
		a.invalid = true
	}
	if !ok {
		return
	}
	a.total = max(a.total, dt)
	a.highest = max(a.highest, dn)
	d := a.discs[dn]
	if d == nil {
		d = &healthDisc{numbers: map[int]bool{}}
		a.discs[dn] = d
	}
	n, total, ok := Ordinal(t.First("TRACKNUMBER"), t.First("TRACKTOTAL"), true)
	ok = ok && !t.ConflictingValue("TRACKNUMBER") && !t.ConflictingValue("TRACKTOTAL")
	if !ok || total > 0 && d.total > 0 && total != d.total {
		d.invalid = true
	}
	if !ok {
		return
	}
	if d.numbers[n] {
		d.duplicate = true
	}
	d.numbers[n] = true
	d.total = max(d.total, total)
	d.highest = max(d.highest, n)
}

func (h *Health) Results(ctx context.Context) ([]Finding, error) {
	out := h.issues
	for _, a := range h.albums {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		flag := func(k, n string) { out = append(out, Finding{k, n, a.members}) }
		if a.fields {
			flag("可能拆专", "专辑名、专辑艺术家、日期或发行 ID 不一致")
		}
		switch {
		case a.art:
			flag("封面不统一", "同专辑的主封面构图或配色不同，请核对设计")
		case a.uncompared:
			flag("封面不统一", "主封面文件内容有差异，无法核对构图")
		case a.nearArt:
			flag("封面近似", "构图和配色相近，尺寸或压缩方式可能不同")
		}
		if a.invalid || a.total != 0 && a.highest > a.total {
			flag("碟号异常", "碟号或总碟数冲突")
		} else if len(a.discs) < max(a.total, a.highest) {
			flag("疑似缺碟", "当前范围未包含全部碟片")
		}
		// Keep one report per album and category, even for a huge boxed set.
		dup, bad, gap := 0, 0, 0
		for dn, d := range a.discs {
			if d.duplicate && (dup == 0 || dn < dup) {
				dup = dn
			}
			if d.invalid || d.total > 0 && lastCount(d.highest, d.numbers) > d.total {
				if bad == 0 || dn < bad {
					bad = dn
				}
				continue
			}
			if !a.fields && !d.duplicate && len(d.numbers) < max(d.total, lastCount(d.highest, d.numbers)) && (gap == 0 || dn < gap) {
				gap = dn
			}
		}
		if dup != 0 {
			flag("轨号重复", fmt.Sprintf("第 %d 碟存在相同轨号", dup))
		}
		if bad != 0 {
			flag("轨号异常", fmt.Sprintf("第 %d 碟轨号缺失、越界或总数冲突", bad))
		}
		if gap != 0 {
			d := a.discs[gap]
			var absent []string
			end := max(d.total, lastCount(d.highest, d.numbers))
			if d.numbers[0] {
				end--
			}
			for n := 1; n <= end && len(absent) < 8; n++ {
				if !d.numbers[n] {
					absent = append(absent, strconv.Itoa(n))
				}
			}
			flag("疑似缺轨", fmt.Sprintf("第 %d 碟未见 %s 轨，请确认选区完整", gap, strings.Join(absent, "、")))
		}
	}
	return out, nil
}
