package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"meikotag/internal/media"
)

// ArchiveImpact is deliberately separate from RenamePlan. A report about
// cross-directory dependencies must never be passed to the move journal.
type ArchiveTarget struct {
	Track       media.Summary
	To, Problem string
	Draft       bool
}
type ArchiveImpact struct {
	From, To      string
	Issues, Notes []string
}

func (a *ArchiveImpact) issue(s string) {
	if s != "" && !slices.Contains(a.Issues, s) {
		a.Issues = append(a.Issues, s)
	}
}
func (a *ArchiveImpact) note(s string) {
	if len(a.Notes) < 256 {
		a.Notes = append(a.Notes, s)
	} else if len(a.Notes) == 256 {
		a.Notes = append(a.Notes, "还有更多关联项，请缩小选区后核对")
	}
}

// Inspect only descendants of the chosen root. A symlink or non-directory
// on an existing component makes the would-be target ambiguous.
func archiveParent(root, to string, checked map[string]error) error {
	rel, e := filepath.Rel(root, filepath.Dir(to))
	if e != nil || !filepath.IsLocal(rel) {
		return errors.New("目标超出归档根目录")
	}
	parent := root
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		if name == "." {
			continue
		}
		parent = filepath.Join(parent, name)
		if err, ok := checked[parent]; ok {
			if err != nil {
				return err
			}
			continue
		}
		st, err := os.Lstat(parent)
		if errors.Is(err, os.ErrNotExist) {
			checked[parent] = nil
			continue
		}
		if err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
			err = fmt.Errorf("目录是链接或被文件占用 · %s", parent)
		}
		checked[parent] = err
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) archiveTrack(ctx context.Context, t ArchiveTarget, r *ArchiveImpact, root string, parents map[string]error) error {
	orig, dest := t.Track.Path, t.To
	r.From, r.To = orig, dest
	r.issue(t.Problem)
	if t.Draft {
		r.note("路径使用了尚未保存的草稿")
	}
	if orig == "" {
		r.issue("文件已移出曲库")
		return nil
	}
	if _, e := regular(orig, t.Track.Stamp); e != nil {
		r.issue(e.Error())
	}
	refs, err := s.EchoRefs(ctx, t.Track.ID)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		r.note("ECHO · " + ref.Source + "  #" + ref.ID)
	}
	if len(refs) > 0 {
		r.issue("已关联 ECHO，改变路径会影响源库")
	}
	if len(refs) == 0 {
		r.note("ECHO · 无关联")
	}
	valid := dest != "" && filepath.IsAbs(dest) && filepath.Clean(dest) == dest && filepath.Ext(dest) == filepath.Ext(orig)
	if valid {
		if err := archiveParent(root, dest, parents); err != nil {
			r.issue(err.Error())
			valid = false
		}
	}
	if valid {
		if pathKey(dest) == pathKey(orig) {
			r.issue("路径没有变化")
		} else {
			if err := checkDestination(dest); err != nil {
				r.issue(err.Error())
			}
			var used bool
			if e := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM tracks WHERE path=?) OR EXISTS(SELECT 1 FROM history WHERE path=? COLLATE NOCASE)", dest, dest).Scan(&used); e != nil {
				return e
			}
			if used {
				r.issue("目标已有曲库索引或恢复记录")
			}
		}
		if !strings.EqualFold(filepath.VolumeName(orig), filepath.VolumeName(dest)) {
			r.note("跨卷归档，无法使用原子改名")
		}
	} else if t.Problem == "" {
		r.issue("目标路径无效")
	}
	receipt, e := s.readReceipt(ctx, orig)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	registered := e == nil && receipt.Backup != ""
	if registered {
		r.note("已登记备份 · " + receipt.Backup)
		if receipt.After != t.Track.Stamp {
			r.issue("恢复记录已过期")
		}
		if st, err := os.Lstat(receipt.Backup); err != nil || !st.Mode().IsRegular() {
			r.issue("登记的备份缺失或无效")
		}
	}
	for _, tag := range []bool{false, true} {
		old, next := orig, dest
		if tag {
			old, next = media.TagPath(orig), media.TagPath(dest)
			if st, e := os.Lstat(old); e == nil {
				if !st.Mode().IsRegular() {
					r.issue("伴随标签文件类型异常")
				}
				r.note("伴随标签 · " + old)
			} else if !errors.Is(e, os.ErrNotExist) {
				r.issue(e.Error())
			}
			if valid && pathKey(orig) != pathKey(dest) {
				if err := checkDestination(next); err != nil {
					r.issue(err.Error())
				}
			}
		}
		if _, err := os.Lstat(backupOf(old)); err == nil && (!registered || pathKey(backupOf(old)) != pathKey(receipt.Backup)) {
			r.issue("发现未登记备份 · " + backupOf(old))
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			r.issue(err.Error())
		}
		if valid && pathKey(orig) != pathKey(dest) {
			if err := checkDestination(backupOf(next)); err != nil {
				r.issue("目标备份位置被占用 · " + backupOf(next))
			}
		}
	}
	if !registered {
		r.note("备份 · 没有登记的恢复记录")
	}
	return nil
}

func (s *Store) InspectArchive(ctx context.Context, root, extra string, targets []ArchiveTarget) ([]ArchiveImpact, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, errors.New("请选择完整的归档根目录")
	}
	st, err := os.Lstat(root)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("请选择存在且不是链接的归档根目录")
	}
	reports := make([]ArchiveImpact, len(targets))
	sources := map[string][]int{}
	claimed := map[string]int{}
	parents := map[string]error{}
	plans := make([]RenamePlan, len(targets))
	for i, t := range targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := &reports[i]
		if err := s.archiveTrack(ctx, t, r, root, parents); err != nil {
			return nil, err
		}
		if t.To != "" {
			k := strings.ToLower(t.To)
			if prev, ok := claimed[k]; ok {
				r.issue("选区内目标重名")
				reports[prev].issue("选区内目标重名")
			} else {
				claimed[k] = i
			}
		}
		plans[i] = RenamePlan{ID: t.Track.ID, From: r.From, To: r.To}
		if r.From != "" {
			dir := filepath.Dir(r.From)
			sources[dir] = append(sources[dir], i)
			if r.To == "" {
				plans[i].To = r.From
			}
		} else {
			plans[i].Err = media.ErrChanged
		}
	}
	lists := make(listPaths)
	if err := archiveAttachments(ctx, root, plans, reports, sources, lists, claimed, parents); err != nil {
		return nil, err
	}
	if err := lists.discover(ctx, sources, extra); err != nil {
		return nil, err
	}
	if err := lists.match(ctx, plans, nil); err != nil {
		return nil, err
	}
	for i, p := range plans {
		r := &reports[i]
		if p.Err != nil {
			r.issue(p.Err.Error())
		}
		r.issue(p.Warning)
		for _, v := range p.Playlists {
			r.note(fmt.Sprintf("歌单 · %s · 引用 %d 处", v.Path, v.Entries))
		}
		if len(p.Playlists) == 0 {
			r.note("歌单 · 检查范围内未找到引用")
		}
	}
	return reports, ctx.Err()
}
