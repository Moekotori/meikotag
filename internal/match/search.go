package match

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"meikotag/internal/lazyregexp"
)

// Options is a value snapshot. Retries are only valid for the same query,
// scope and options, even if the preferences change during the request.
type Options struct {
	Routes          Routes
	QQ, Smart, AMLL bool
	// An automatic fill may need the full candidate pool, but never an
	// image that would be discarded by the empty-fields-only policy.
	SkipCover bool
}
type SourceReport struct {
	Name     string
	Attempts []string
	Count    int
	Error    string
}

func (r Result) Failed() []string {
	var out []string
	for _, v := range r.Reports {
		if v.Error != "" {
			out = append(out, v.Name)
		}
	}
	return out
}

var simplify = lazyregexp.New(`(?i)\s*(?:[（(\[][^()（）\[\]]{1,80}[）)\]]|(?:feat\.?|ft\.?)\s+.+)\s*$`)
var primaryArtist = lazyregexp.New(`(?i)\s+(?:feat\.?|ft\.?|/)\s+|[；;、]`)

func (c *Client) searchSource(ctx context.Context, name string, fn provider, q Query, more bool) ([]Candidate, SourceReport) {
	return c.searchScored(ctx, name, fn, prepare(q), more, searchGoal{})
}

// The abbreviated query must still be judged against the original
// track, with the same minimum and requested scope as the first lookup.
type searchGoal struct {
	scope   string
	minimum int
}

func (g searchGoal) sufficient(source string, e Evidence) bool {
	if e.Warning != "" || e.Total < g.minimum {
		return false
	}
	if g.scope == OnlyLyrics {
		return true
	}
	// Additional searches on a catalog without release IDs cannot
	// supply those IDs. It may still provide recording-level lyrics.
	return e.releaseIssue == "" && !e.otherRelease && (!e.unverifiedRelease || source != MusicBrainz)
}

func (c *Client) searchScored(ctx context.Context, name string, fn provider, scoring scorer, more bool, goal searchGoal) ([]Candidate, SourceReport) {
	q := scoring.q
	log := SourceReport{Name: name}
	seen := map[string]bool{}
	var out []Candidate
	tried := map[string]bool{}
	good := false
	run := func(title, artist, why string) {
		title, artist = strings.TrimSpace(title), strings.TrimSpace(artist)
		if good || title == "" || log.Error != "" || ctx.Err() != nil || utf8.RuneCountInString(title)+utf8.RuneCountInString(artist) > 512 {
			return
		}
		k := normalizedCandidate(q.Title, scoring.title, title) + "|" + normalizedCandidate(q.Artist, scoring.artist, artist)
		if tried[k] {
			return
		}
		tried[k] = true
		query := q
		query.Title = title
		query.Artist = artist
		log.Attempts = append(log.Attempts, why)
		values, err := c.lookup(ctx, name, query, fn)
		if err != nil {
			log.Error = err.Error()
			return
		}
		if out == nil && len(values) > 0 {
			out = make([]Candidate, 0, min(36, len(values)))
		}
		for _, v := range values {
			if seen[v.ID] || v.Title == "" || v.ID == "" {
				continue
			}
			seen[v.ID] = true
			evidence := scoring.assess(v)
			if len(log.Attempts) > 1 && evidence.Title < 60 && !evidence.ExactISRC &&
				similarity(simplify.ReplaceAllString(q.Title, ""), v.Title) < 90 {
				continue
			}
			if evidence.Title >= 90 && (q.Artist == "" || evidence.Artist >= 80) && goal.sufficient(name, evidence) {
				good = true
			}
			// Keep the evidence for this query on the value copy. Cached
			// provider results must not inherit a different track's score.
			v.Score = evidence
			out = append(out, v)
			if len(out) >= 36 {
				good = true
				break
			}
		}
	}
	run(q.Title, q.Artist, "原始查询")
	if more && !good && log.Error == "" {
		title := simplify.ReplaceAllString(q.Title, "")
		if title == "" {
			title = q.Title
		}
		artist := primaryArtist.Split(q.Artist, 2)[0]
		run(title, artist, "简化关键词")
		run(title, "", "仅曲名")
		run(q.Album, "", "专辑补搜")
		run(artist, "", "艺术家补搜")
	}
	log.Count = len(out)
	return out, log
}

func (c *Client) SearchWith(ctx context.Context, q Query, scope string, opt Options, retry *Result, update func(Result)) Result {
	if strings.TrimSpace(q.Title) == "" || utf8.RuneCountInString(q.Title)+utf8.RuneCountInString(q.Artist) > 512 {
		return Result{Problems: []string{"请输入有效的曲名和艺术家"}}
	}
	return c.searchProviders(ctx, q, c.providers(scope, opt), opt, searchGoal{scope: scope}, retry, update)
}

func (c *Client) providers(scope string, opt Options) map[string]provider {
	providers := map[string]provider{NetEase: c.netease}
	if scope == OnlyLyrics || scope == All {
		providers[LRCLib] = c.lrclib
	}
	if scope != OnlyLyrics {
		providers[MusicBrainz] = c.brainz
	}
	if scope == All || scope == TagsAndCover || scope == OnlyTags || scope == OnlyCover || scope == OnlyLyrics && opt.AMLL {
		providers[ITunes] = c.itunes
	}
	if opt.QQ || opt.Routes.Tags == QQ || opt.Routes.Lyrics == QQ || opt.Routes.Cover == QQ {
		providers[QQ] = c.qq
	}
	if opt.Routes != (Routes{}) {
		for name := range providers {
			if !opt.Routes.permits(name, scope, opt) {
				delete(providers, name)
			}
		}
	}
	return providers
}
func (c *Client) searchProviders(ctx context.Context, q Query, providers map[string]provider, opt Options, goal searchGoal, retry *Result, update func(Result)) Result {
	scoring := prepare(q)
	out := Result{Total: len(providers)}
	if retry != nil {
		// Keep successful earlier queries from a provider whose later
		// supplemental lookup failed. Retry may fail before returning any.
		for _, v := range retry.List {
			if providers[v.Source] != nil {
				v.Score = scoring.assess(v)
				out.List = append(out.List, v)
			}
		}
		for _, r := range retry.Reports {
			if r.Error == "" && providers[r.Name] != nil {
				out.Reports = append(out.Reports, r)
				out.Finished++
				delete(providers, r.Name)
			}
		}
	}
	type part struct {
		values []Candidate
		report SourceReport
	}
	jobs := make(chan part, len(providers))
	for name, fn := range providers {
		go func() {
			list, report := c.searchScored(ctx, name, fn, scoring, opt.Smart, goal)
			jobs <- part{list, report}
		}()
	}
	for range providers {
		select {
		case <-ctx.Done():
			if update == nil {
				sortScored(out.List)
			}
			return out
		case p := <-jobs:
			out.Finished++
			if retry != nil {
				seen := make(map[string]bool, len(p.values))
				for _, v := range p.values {
					seen[v.ID] = true
				}
				out.List = slices.DeleteFunc(out.List, func(v Candidate) bool {
					if v.Source != p.report.Name {
						return false
					}
					if seen[v.ID] {
						return true
					}
					p.report.Count++
					return false
				})
			}
			out.Reports = append(out.Reports, p.report)
			slices.SortFunc(out.Reports, func(a, b SourceReport) int { return cmp.Compare(a.Name, b.Name) })
			if p.report.Error != "" {
				out.Problems = append(out.Problems, p.report.Name+" · "+p.report.Error)
			}
			if out.List == nil && len(p.values) > 0 {
				out.List = make([]Candidate, 0, len(p.values)*len(providers))
			}
			out.List = append(out.List, p.values...)
			if update != nil {
				sortScored(out.List)
				update(Result{List: slices.Clone(out.List), Problems: slices.Clone(out.Problems), Finished: out.Finished, Total: out.Total, Reports: slices.Clone(out.Reports)})
			}
		}
	}
	if update == nil {
		sortScored(out.List)
	}
	return out
}

// Group only affects presentation. Score all raw candidates before grouping
// so alternate releases and conflicts still prevent automatic application.
func Group(list []Candidate) [][]Candidate {
	if len(list) == 0 {
		return nil
	}
	// A provider can return dozens of alternatives with near-identical
	// durations. Normalize credits once per item, never per pair.
	type release struct{ title, artist, album string }
	type group struct {
		first, count int
		isrc         string
		ids          EditionIDs
	}
	buckets := make(map[release][]int)
	var groups []group
	membership := make([]int, len(list))
	for i := range list {
		c := &list[i]
		key := release{}
		isrc := canonical(c.ISRC)
		ids := c.Edition()
		// A user needs to see the separate edition or position when
		// automation requested that decision, even behind a leading hit
		// from an unrelated catalogue with identical text.
		if !c.ambiguousRelease && !c.ambiguousPosition && c.Score.releaseIssue == "" && c.Millis > 0 && c.Artist != "" && c.Album != "" {
			key.title, key.artist, _ = creditKey(c.Query)
			key.album = canonical(c.Album)
		}
		id := len(groups)
		if key.title != "" && key.artist != "" && key.album != "" {
			for _, j := range buckets[key] {
				g := &groups[j]
				a := &list[g.first]
				if a.Millis-c.Millis > 2000 || c.Millis-a.Millis > 2000 || variant(a.Title, c.Title) ||
					isrc != "" && g.isrc != "" && g.isrc != isrc || !g.ids.include(ids, false) {
					continue
				}
				id = j
				break
			}
			if id == len(groups) {
				buckets[key] = append(buckets[key], id)
			}
		}
		if id == len(groups) {
			groups = append(groups, group{first: i, ids: ids})
		}
		groups[id].count++
		if isrc != "" {
			groups[id].isrc = isrc
		}
		membership[i] = id
	}
	// Allocate a single backing array and preserve rank within each group.
	out := make([][]Candidate, len(groups))
	items := make([]Candidate, len(list))
	for i, g := range groups {
		out[i] = items[:0:g.count]
		items = items[g.count:]
	}
	for i, id := range membership {
		out[id] = append(out[id], list[i])
	}
	return out
}
func (c *Client) augment(ctx context.Context, d Resolved, scope string, opt Options) Resolved {
	x := d.Candidate
	if opt.AMLL && (scope == All || scope == OnlyLyrics) && (x.Source == NetEase || x.Source == QQ || x.Source == ITunes) {
		word, err := c.FetchAMLL(ctx, x)
		if err == nil {
			d.Candidate.WordLyrics = word
			d.WordSource = AMLL
			d.Problems = slices.DeleteFunc(d.Problems, func(v string) bool { return v == "此版本没有可用歌词" })
		} else if ctx.Err() == nil {
			d.Problems = append(d.Problems, "AMLL · "+err.Error())
		}
	}
	return d
}
