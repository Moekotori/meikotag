package library

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
	"meikotag/internal/playlist"
)

// Only the display report is exported. The executor re-plans from the
// original selection and compares all file versions before writing.
type ArchivePlan struct {
	Rows        []ArchiveImpact
	store       *Store
	root, extra string
	rootInfo    os.FileInfo
	targets     []ArchiveTarget
	move        bool
	files       []archiveFile
	changes     map[string]archiveRef
	backup      map[int64]media.Receipt
	versions    []int64
	claimed     map[string]int
	parents     map[string]error
}
type archiveRef struct {
	path string
	id   int64
}
type archiveFile struct {
	row            int
	kind, from, to string
	retire         bool // original must be kept as a separate move backup
	info           os.FileInfo
	key, version   string
	list           [sha256.Size]byte
}

const (
	archiveAudio     = "音频"
	archiveCompanion = "独立标签"
	archiveLyric     = "外置歌词"
	archivePicture   = "共享图片"
	archiveBackup    = "恢复备份"
	archiveList      = "歌单副本"
	archiveUpdate    = "更新原歌单"
)

func (p *ArchivePlan) Count() int { return len(p.files) }
func (p *ArchivePlan) Ready() bool {
	if p == nil || len(p.targets) == 0 || len(p.files) == 0 || len(p.Rows) != len(p.targets) {
		return false
	}
	for _, r := range p.Rows {
		if len(r.Issues) > 0 {
			return false
		}
	}
	return true
}
func validArchiveTarget(root, to string) bool {
	rel, e := filepath.Rel(root, to)
	if !filepath.IsAbs(to) || filepath.Clean(to) != to || e != nil || !filepath.IsLocal(rel) || rel == "." {
		return false
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || strings.TrimRight(part, " .") != part || strings.EqualFold(part, media.BackupFolder) || strings.ContainsAny(part, "<>:\"/\\|?*\r\n\x00") || len(utf16.Encode([]rune(part))) > 255 {
			return false
		}
	}
	return true
}

func (p *ArchivePlan) lookup(path string) (string, int64) {
	v := p.changes[pathKey(path)]
	return v.path, v.id
}

func (p *ArchivePlan) add(i int, kind, from, to string, retire bool, snap *listSnapshot) {
	r := &p.Rows[i]
	if len(p.files) >= 100000 {
		r.issue("归档项目超过 100,000 项，请拆分选区")
		return
	}
	if prev, ok := p.claimed[pathKey(to)]; ok {
		v := p.files[prev]
		if v.from == from && v.kind == kind && kind == archivePicture {
			return
		}
		r.issue("多个归档项将写入同一路径 · " + to)
		p.Rows[v.row].issue("多个归档项将写入同一路径 · " + to)
		return
	}
	if kind != archiveUpdate {
		if !validArchiveTarget(p.root, to) && kind != archiveBackup {
			r.issue("归档文件名无效 · " + to)
			return
		}
		if e := archiveParent(p.root, to, p.parents); e != nil {
			r.issue(e.Error())
			return
		}
		if e := checkDestination(to); e != nil {
			r.issue(e.Error())
			return
		}
	} else if pathKey(from) != pathKey(to) || !p.move || snap == nil {
		r.issue("歌单更新范围无效")
		return
	}
	if !filepath.IsAbs(from) || filepath.Clean(from) != from || strings.ContainsAny(from, "\r\n\x00") {
		r.issue("源路径无效")
		return
	}
	info, e := renameIdentity(from)
	if e != nil {
		r.issue(e.Error())
		return
	}
	key, version, e := media.MoveKeys(from, info)
	if e != nil {
		r.issue(e.Error())
		return
	}
	if retire && key == "" {
		r.issue("无法验证文件身份或存在硬链接，请改用复制 · " + from)
		return
	}
	f := archiveFile{row: i, kind: kind, from: from, to: to, retire: retire, info: info, key: key, version: version}
	if snap != nil {
		if !sameFileAt(info, snap.info) {
			r.issue("歌单已变化，请重新检查")
			return
		}
		f.list = snap.hash
	}
	if kind == archiveAudio || kind == archiveLyric {
		p.changes[pathKey(from)] = archiveRef{to, p.targets[i].Track.ID}
	}
	p.claimed[pathKey(to)] = len(p.files)
	p.files = append(p.files, f)
}
func (p *ArchivePlan) gather(ctx context.Context, plans []RenamePlan, pictures map[string][]string) error {
	p.claimed = map[string]int{}
	p.parents = map[string]error{}
	p.changes = map[string]archiveRef{}
	p.backup = map[int64]media.Receipt{}
	p.versions = make([]int64, len(plans))
	dirs := map[string][]int{}
	lists := map[string][]int{}
	snaps := map[string]*listSnapshot{}
	seen := map[int64]bool{}
	for i, v := range plans {
		if err := ctx.Err(); err != nil {
			return err
		}
		row := &p.Rows[i]
		if v.ID <= 0 || seen[v.ID] {
			row.issue("曲目编号无效或重复")
		}
		seen[v.ID] = true
		if len(row.Issues) > 0 {
			continue
		}
		t, e := p.store.Track(v.ID)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e != nil || t.Path != v.From || t.Stamp != p.targets[i].Track.Stamp {
			row.issue("曲库记录已变化")
			continue
		}
		if err := p.store.db.QueryRowContext(ctx, editQuery, v.ID).Scan(&p.versions[i]); err != nil {
			return err
		}
		if (p.versions[i] != 0) != p.targets[i].Draft {
			row.issue("草稿状态已变化，请重新预览")
			continue
		}
		if p.move {
			var pending bool
			if err := p.store.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM index_repairs WHERE track_id=?) OR EXISTS(SELECT 1 FROM lyric_recovery WHERE track_id=?)", v.ID, v.ID).Scan(&pending); err != nil {
				return err
			}
			if pending {
				row.issue("请先完成索引修复或恢复歌词工作台")
				continue
			}
		}
		p.add(i, archiveAudio, v.From, v.To, p.move, nil)
		if len(row.Issues) > 0 {
			continue
		}
		if f := p.files[len(p.files)-1]; t.FileKey != "" && t.FileKey != f.key {
			row.issue("音频身份已变化，请重新扫描")
			continue
		}
		src, dst := filepath.Dir(v.From), filepath.Dir(v.To)
		dirs[dst] = append(dirs[dst], i)
		side := media.TagPath(v.From)
		if _, e := os.Lstat(side); e == nil {
			p.add(i, archiveCompanion, side, media.TagPath(v.To), p.move, nil)
			row.note("独立标签 → " + media.TagPath(v.To))
			if len(row.Issues) == 0 && t.CompanionKey != "" && p.files[len(p.files)-1].version != t.CompanionKey {
				row.issue("独立标签已变化，请重新扫描")
			}
		} else if !errors.Is(e, os.ErrNotExist) || t.CompanionKey != "" {
			row.issue("请核对独立标签文件")
		}
		// Directory enumeration order may change as staging files appear.
		slices.SortFunc(v.Lyrics, func(a, b LyricMove) int { return strings.Compare(a.From, b.From) })
		for _, x := range v.Lyrics {
			p.add(i, archiveLyric, x.From, x.To, p.move, nil)
		}
		if pathKey(src) != pathKey(dst) {
			for _, pic := range pictures[src] {
				p.add(i, archivePicture, pic, filepath.Join(dst, filepath.Base(pic)), false, nil)
			}
		}
		if p.move {
			rec, e := p.store.readReceipt(ctx, v.From)
			if e == nil {
				to := backupOf(v.To)
				if rec.SidecarBackup() {
					to = backupOf(media.TagPath(v.To))
					if _, e = os.Lstat(side); e != nil {
						row.issue("缺少对应独立标签")
					}
				}
				if dir, err := os.Lstat(filepath.Dir(rec.Backup)); err != nil || !dir.IsDir() || dir.Mode()&os.ModeSymlink != 0 {
					row.issue("无法验证备份目录")
					continue
				}
				if !rec.SidecarBackup() {
					if _, err := regular(rec.Backup, rec.Before); err != nil {
						row.issue("备份内容已变化")
						continue
					}
				}
				p.backup[v.ID] = rec
				p.add(i, archiveBackup, rec.Backup, to, true, nil)
				row.note("恢复备份 → " + to)
			} else if !errors.Is(e, sql.ErrNoRows) {
				return e
			}
		}
		for _, ref := range v.Playlists {
			lists[ref.Path] = append(lists[ref.Path], i)
			snaps[ref.Path] = ref.source
		}
	}
	for dir, ids := range dirs {
		if e := p.checkLyrics(ctx, dir, ids, plans); e != nil {
			return e
		}
	}
	for _, from := range slices.Sorted(maps.Keys(lists)) {
		if e := ctx.Err(); e != nil {
			return e
		}
		ids := lists[from]
		first := ids[0]
		dir := filepath.Dir(plans[first].To)
		for _, i := range ids {
			if pathKey(filepath.Dir(plans[i].To)) != pathKey(dir) {
				dir = filepath.Join(p.root, "Playlists")
				break
			}
		}
		to := filepath.Join(dir, filepath.Base(from))
		if pathKey(to) == pathKey(from) && !p.move {
			to = filepath.Join(p.root, "Playlists", filepath.Base(from))
		}
		if pathKey(to) != pathKey(from) {
			p.add(first, archiveList, from, to, false, snaps[from])
		}
		if p.move {
			p.add(first, archiveUpdate, from, from, true, snaps[from])
		}
		for _, i := range ids {
			if pathKey(to) != pathKey(from) {
				p.Rows[i].note("歌单副本 → " + to)
			}
			if p.move {
				p.Rows[i].note("备份并更新原歌单 · " + from)
			}
		}
	}
	p.claimed = nil
	p.parents = nil
	return ctx.Err()
}

// Never silently acquire a preexisting loose lyric at the destination,
// or give the newly copied lyric a second possible audio owner.
func (p *ArchivePlan) checkLyrics(ctx context.Context, dir string, ids []int, plans []RenamePlan) error {
	wanted := map[string][]int{}
	owners := map[string]int{}
	for _, i := range ids {
		eachAudioName(plans[i].To, func(k string) { wanted[k] = append(wanted[k], i); owners[k]++ })
		for _, side := range plans[i].Lyrics {
			for _, k := range lyrics.SidecarBases(filepath.Base(side.To)) {
				if _, ok := owners[lyricBaseKey(k)]; !ok {
					owners[lyricBaseKey(k)] = 0
				}
			}
		}
	}
	if _, e := os.Lstat(dir); e == nil {
		if e = readNames(ctx, dir, func(entry os.DirEntry) error {
			if entry.IsDir() {
				return nil
			}
			if media.Supported(entry.Name()) {
				eachAudioName(entry.Name(), func(k string) {
					if _, ok := owners[k]; ok {
						owners[k]++
					}
				})
			}
			for _, base := range lyrics.SidecarBases(entry.Name()) {
				for _, i := range wanted[lyricBaseKey(base)] {
					p.Rows[i].issue("目标已有关联歌词 · " + entry.Name())
				}
			}
			return nil
		}); e != nil {
			return e
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	for _, i := range ids {
		for _, x := range plans[i].Lyrics {
			a := pairing{oldBases: lyrics.SidecarBases(filepath.Base(x.To))}
			if !a.soleOwner(plans[i].To, owners) {
				p.Rows[i].issue("目标歌词存在多个可能的归属 · " + x.To)
			}
		}
	}
	return nil
}

func (p *ArchivePlan) recheck(ctx context.Context) error {
	next, e := p.store.PlanArchive(ctx, p.root, p.extra, p.targets, p.move)
	if e != nil {
		return e
	}
	if !next.Ready() || !os.SameFile(next.rootInfo, p.rootInfo) || len(next.files) != len(p.files) || !maps.Equal(p.backup, next.backup) || !slices.Equal(p.versions, next.versions) {
		return fmt.Errorf("目录、草稿或附件已变化，请重新检查 · %w", media.ErrChanged)
	}
	for i, a := range p.files {
		b := next.files[i]
		if a.row != b.row || a.from != b.from || a.to != b.to || a.kind != b.kind || a.version != b.version || a.key != b.key || a.list != b.list || !sameFileAt(a.info, b.info) {
			return fmt.Errorf("%s · %w", a.from, media.ErrChanged)
		}
	}
	return nil
}
func (p *ArchivePlan) listBytes(ctx context.Context, f archiveFile) ([]byte, error) {
	snap, raw, e := readList(f.from)
	if e != nil {
		return nil, e
	}
	if snap.hash != f.list || !sameFileAt(snap.info, f.info) {
		return nil, media.ErrChanged
	}
	out, counts, e := playlist.Relocate(ctx, f.from, f.to, raw, p.lookup)
	if e != nil {
		return nil, e
	}
	if len(counts) == 0 {
		return nil, errors.New("歌单引用在检查后发生变化")
	}
	return out, nil
}
