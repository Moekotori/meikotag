package uiapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const sourceLyricsMode = "按专辑或歌单核对歌词"

type listClient interface {
	SourceTracks(context.Context, string, string, bool) (match.SourceList, error)
	ResolveWith(context.Context, match.Candidate, string, match.Options) match.Resolved
}

type sourceLyrics struct {
	provider, input, filter, table string
	playlist, empty, all, amll     bool
	source                         match.SourceList
	files                          []media.Record
	links                          []organize.Link
	skipped                        []string
	results                        []*match.Resolved // indexed by source occurrence, not song ID
	staged                         map[int64]bool
	focus                          int
}

func (s *sourceLyrics) load(ctx context.Context, client listClient, src fieldSource, set trackSet) error {
	if set.n > 2000 {
		return errors.New("本地配对上限为 2,000 首，请勾选要核对的歌曲或先筛选")
	}
	files, skipped, _, e := src.readMatchFiles(ctx, set, "", false)
	if e != nil {
		return e
	}
	var remote match.SourceList
	if s.table != "" {
		text, err := readCatalogText(ctx, s.table)
		if err != nil {
			return err
		}
		remote, e = match.SourceTable(s.provider, text, s.playlist)
		remote.Name = filepath.Base(s.table)
	} else {
		remote, e = client.SourceTracks(ctx, s.provider, s.input, s.playlist)
	}
	if e != nil {
		return e
	}
	if len(remote.Tracks) == 0 || len(remote.Tracks) > 2000 {
		return errors.New("未取得可用的来源曲目表")
	}
	s.source, s.files, s.skipped = remote, files, skipped
	v := make([]organize.Track, len(remote.Tracks))
	for i, x := range remote.Tracks {
		v[i] = organize.Track{Tags: x.Tags, Millis: x.Millis}
	}
	s.links = organize.Pair(files, v)
	s.results = make([]*match.Resolved, len(v))
	s.staged = map[int64]bool{}
	s.focus = 0
	return ctx.Err()
}

func lyricsBytes(r *match.Resolved) int {
	if r == nil {
		return 0
	}
	v := r.Candidate
	return len(v.Lyrics) + len(v.Translation) + len(v.WordLyrics) + len(v.Romanization) + 1024
}

func (s *sourceLyrics) fetch(ctx context.Context, c listClient, indices []int, progress func(string)) error {
	budget := previewLimit / 2
	for _, r := range s.results {
		budget -= lyricsBytes(r)
	}
	for n, i := range indices {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i < 0 || i >= len(s.links) {
			continue
		}
		j := s.links[i].Index
		if j < 0 {
			continue
		}
		x := s.source.Tracks[j]
		progress(fmt.Sprintf("核对歌词 %d / %d · %s", n+1, len(indices), x.Title))
		result := c.ResolveWith(ctx, x, match.OnlyLyrics, match.Options{AMLL: s.amll, SkipCover: true})
		if err := ctx.Err(); err != nil {
			return err
		}
		size := lyricsBytes(&result)
		budget += lyricsBytes(s.results[j])
		if size > media.MaxText || size > budget {
			return errors.New("歌词预览超过预算，请缩小范围，已完成的结果仍可查看")
		}
		budget -= size
		s.results[j] = &result
	}
	return nil
}
func (s *sourceLyrics) result(i int) *match.Resolved {
	if i < 0 || i >= len(s.links) || s.links[i].Index < 0 {
		return nil
	}
	return s.results[s.links[i].Index]
}
func (s *sourceLyrics) issues(i int) []string {
	l := s.links[i]
	if l.Index < 0 {
		return []string{"未配对"}
	}
	var issues []string
	t, x := s.files[i], s.source.Tracks[l.Index]
	if l.Reason == "时长冲突" || t.Millis > 0 && x.Millis > 0 && max(t.Millis, x.Millis)-min(t.Millis, x.Millis) > 4000 {
		issues = append(issues, "时长冲突")
	}
	if !l.Trusted && l.Reason != "时长冲突" {
		issues = append(issues, "配对待核对")
	}
	v := s.result(i)
	if v == nil {
		return append(issues, "尚未查询")
	}
	if len(v.Problems) > 0 {
		issues = append(issues, "来源提醒")
	}
	original := strings.TrimSpace(v.Candidate.Lyrics) != ""
	translation := strings.TrimSpace(v.Candidate.Translation) != ""
	word := strings.TrimSpace(v.Candidate.WordLyrics) != ""
	if !original && !word {
		return append(issues, "无结果")
	}
	if original && !translation && !word && v.Candidate.Romanization == "" {
		issues = append(issues, "仅原文")
	}
	if !translation {
		issues = append(issues, "缺翻译")
	}
	if !word {
		issues = append(issues, "缺逐字")
	}
	return issues
}
func (s *sourceLyrics) filtered(name string) []int {
	var out []int
	for i := range s.links {
		issues := s.issues(i)
		if name == "全部" || name == "" || name == "仅问题" && len(issues) > 0 || name == "完整" && len(issues) == 0 || slices.Contains(issues, name) {
			out = append(out, i)
		}
	}
	return out
}
func (s *sourceLyrics) available(i int) bool {
	r := s.result(i)
	return r != nil && (strings.TrimSpace(r.Candidate.Lyrics) != "" || strings.TrimSpace(r.Candidate.WordLyrics) != "")
}
func (s *sourceLyrics) sourceOnly() []int {
	used := make([]bool, len(s.source.Tracks))
	for _, l := range s.links {
		if l.Index >= 0 {
			used[l.Index] = true
		}
	}
	var missing []int
	for j, ok := range used {
		if !ok {
			missing = append(missing, j)
		}
	}
	return missing
}

type lyricsSelection struct {
	list    *sourceLyrics
	indices []int
}

func (a *App) reviewSourceLyrics(w *organizer, indices []int) {
	s := w.sourceLyrics
	job := &lyricsSelection{list: s}
	o := planOptions{mode: sourceLyricsMode, empty: s.empty, returnTo: w, lyricList: job}
	for _, i := range indices {
		if !s.available(i) {
			continue
		}
		job.indices = append(job.indices, i)
		o.ids = append(o.ids, s.files[i].ID)
	}
	if len(o.ids) == 0 {
		a.c.Toast("当前范围没有可预览的原文或逐字歌词")
		return
	}
	a.organizer.Set(nil)
	a.preparePlan(o)
}
func (job *lyricsSelection) propose(row *planFile, n int, local media.Record) error {
	i, s := job.indices[n], job.list
	r := s.result(i)
	old := s.files[i]
	if r == nil || local.ID != old.ID || local.Path != old.Path || local.Stamp != old.Stamp || local.Title != old.Title || local.Artist != old.Artist {
		return media.ErrChanged
	}
	row.proposal = r.ForTrack(match.OnlyLyrics, local, s.empty)
	row.note = r.Candidate.Source + " · " + r.Candidate.Title + " · " + r.Candidate.Artist
	issues := s.issues(i)
	if len(issues) > 0 {
		row.note += " · " + strings.Join(issues, "、")
	}
	if !s.links[i].Trusted || slices.Contains(issues, "时长冲突") {
		row.caution = s.links[i].Reason + "，请试听后确认"
	}
	if r.Candidate.Lyrics != "" && local.Tags.First("LYRICS") != "" && r.Candidate.Lyrics != local.Tags.First("LYRICS") && s.empty && !row.proposal.Empty() {
		row.caution = "已有原文与来源不同，请核对翻译和逐字时间"
	}
	return row.proposal.Validate()
}
