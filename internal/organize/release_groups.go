package organize

import (
	"fmt"
	"maps"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ReleaseGroup contains just the metadata needed for matching. A group ID
// alone never identifies a particular release. When no release is pinned,
// keep separate physical folders apart, folding explicit CD subdirectories.
type ReleaseGroup struct {
	Title, Artist, Folder string
	Pinned                match.Album
	Files                 []media.Record
}

func GroupReleases(files []media.Record) []ReleaseGroup {
	byKey := make(map[string]int)
	var groups []ReleaseGroup
	for _, r := range files {
		dir := filepath.Dir(r.Path)
		if FolderDisc(r.Path) != "" {
			dir = filepath.Dir(dir)
		}
		k := ReleaseKey(r.Tags)
		var fixed match.Album
		switch {
		case strings.HasPrefix(k, "mb:"):
			fixed = match.Album{Source: match.MusicBrainz, ID: r.Tags.First("MUSICBRAINZ_ALBUMID")}
		case strings.HasPrefix(k, "discogs:"):
			fixed = match.Album{Source: match.Discogs, ID: r.Tags.First("DISCOGS_RELEASE_ID")}
		default:
			k = dir + "\x00" + fold(strings.TrimSpace(r.Album))
		}
		i, ok := byKey[k]
		if !ok {
			i = len(groups)
			byKey[k] = i
			title := r.Album
			if title == "" {
				title = filepath.Base(dir)
			}
			groups = append(groups, ReleaseGroup{Title: title, Artist: r.Tags.First("ALBUMARTIST"), Folder: dir, Pinned: fixed})
		}
		g := &groups[i]
		g.Files = append(g.Files, r)
	}
	return groups
}

type ReleaseDifference struct {
	Missing, Extra, Duplicate, Review, Changes int
	Details                                    []string
}

func (d *ReleaseDifference) note(v string) {
	if len(d.Details) < 300 {
		d.Details = append(d.Details, v)
	} else if len(d.Details) == 300 {
		d.Details = append(d.Details, "其余项目请在单组差异中核对")
	}
}

func (g ReleaseGroup) Inspect(tracks []Track, empty bool) ReleaseDifference {
	var d ReleaseDifference
	counts := map[string]int{}
	for _, r := range g.Files {
		n := r.Tags.First("TRACKNUMBER")
		if n == "" {
			continue
		}
		disc := r.Tags.First("DISCNUMBER")
		if disc == "" {
			disc = FolderDisc(r.Path)
		}
		if disc == "" {
			disc = "1"
		}
		dno, _, dok := Ordinal(disc, r.Tags.First("DISCTOTAL"), false)
		tno, _, tok := Ordinal(n, r.Tags.First("TRACKTOTAL"), true)
		if !dok || !tok || r.Tags.ConflictingValue("TRACKNUMBER") || r.Tags.ConflictingValue("DISCNUMBER") || r.Tags.ConflictingValue("TRACKTOTAL") || r.Tags.ConflictingValue("DISCTOTAL") {
			d.Review++
			d.note("编号或总数异常 · " + filepath.Base(r.Path))
			continue
		}
		key := strconv.Itoa(dno) + "-" + strconv.Itoa(tno)
		counts[key]++
		if counts[key] == 2 {
			d.Duplicate++
			d.note("重复轨位 · CD " + disc + " / " + n)
		}
	}
	if len(tracks) == 0 {
		return d
	}
	links := Pair(g.Files, tracks)
	present := make([]bool, len(tracks))
	for i, l := range links {
		file := g.Files[i]
		if l.Index < 0 {
			d.Extra++
			d.note("本地未配对 · " + filepath.Base(file.Path) + " · " + l.Reason)
			continue
		}
		present[l.Index] = true
		t := tracks[l.Index]
		if !l.Trusted {
			d.Review++
			d.note("待核对 · " + file.DisplayTitle() + " · " + l.Reason)
		}
		if match.EditionOf(file.Tags).Conflict(match.EditionOf(t.Tags), false) != "" {
			continue
		}
		p := (match.Resolved{Candidate: match.Candidate{Tags: t.Tags}}).ForTrack(match.OnlyTags, file, empty)
		d.Changes += len(p.Tags)
		if len(p.Tags) > 0 && len(d.Details) <= 300 {
			fields := slices.Sorted(maps.Keys(p.Tags))
			note := file.DisplayTitle() + " · " + strings.Join(fields[:min(4, len(fields))], "、")
			if len(fields) > 4 {
				note += fmt.Sprintf(" 等 %d 项", len(fields))
			}
			d.note(note)
		}
		if caution := file.Tags.CreditChange(p.Tags); caution != "" && l.Trusted {
			d.Review++
			d.note("待核对 · " + caution)
		}
	}
	for j, t := range tracks {
		if present[j] {
			continue
		}
		d.Missing++
		d.note(fmt.Sprintf("来源未配对 · %s %s %s", t.Tags.First("DISCNUMBER"), t.Tags.First("TRACKNUMBER"), t.Tags.First("TITLE")))
	}
	return d
}
