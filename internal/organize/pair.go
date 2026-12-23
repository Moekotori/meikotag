package organize

import (
	"path/filepath"
	"strconv"
	"strings"

	"meikotag/internal/lazyregexp"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

type Link struct {
	Index   int // -1 leaves a file unpaired
	Reason  string
	Trusted bool
}

var discDir = lazyregexp.New(`(?i)^(?:CD|DISC|DISK|碟)[ ._-]*([0-9]{1,3})$`)
var filePrefix = lazyregexp.New(`(?i)^(?:(?:cd|disc|disk)?([0-9]{1,2})[-_. ]+)?([0-9]{1,3})(?:[ .、_-]+|$)`)

func FolderDisc(path string) string {
	if d := discDir.FindStringSubmatch(filepath.Base(filepath.Dir(path))); d != nil {
		return number(d[1])
	}
	return ""
}

type hint struct {
	ids                                  match.EditionIDs
	title, stem, artist, disc, num, isrc string
	millis                               int64
}

func localHint(r media.Record) hint {
	h := hint{ids: match.EditionOf(r.Tags), title: compact(r.Title), artist: compact(r.Artist), disc: number(r.Tags.First("DISCNUMBER")), num: number(r.Tags.First("TRACKNUMBER")), isrc: compact(r.Tags.First("ISRC")), millis: r.Millis}
	stem := strings.TrimSuffix(filepath.Base(r.Path), filepath.Ext(r.Path))
	if m := filePrefix.FindStringSubmatch(stem); m != nil {
		if h.num == "" {
			h.num = number(m[2])
		}
		if h.disc == "" {
			h.disc = number(m[1])
		}
		stem = strings.TrimPrefix(stem, m[0])
	}
	if h.disc == "" {
		h.disc = FolderDisc(r.Path)
	}
	if parts := dash.Split(stem, 2); len(parts) == 2 {
		stem = parts[1]
	}
	h.stem = compact(stem)
	return h
}

type choice struct {
	index, score, second int
	reason               string
}

func (c *choice) consider(i, score int, reason string) {
	if score > c.score {
		c.second = c.score
		c.score = score
		c.index = i
		c.reason = reason
	} else if score > c.second {
		c.second = score
	}
}

// Pair accepts only mutually unambiguous matches. A missing song never
// shifts subsequent tracks. A conflicting title/edition requires review.
func Pair(files []media.Record, tracks []Track) []Link {
	local := make([]hint, len(files))
	remote := make([]hint, len(tracks))
	left, right := make([]choice, len(files)), make([]choice, len(tracks))
	zero := len(files) == len(tracks) && len(files) > 0
	used := make(map[string]bool)
	for i, r := range files {
		h := localHint(r)
		local[i] = h
		n, _ := strconv.Atoi(h.num)
		if n < 1 || n > len(files) || used[h.num] {
			zero = false
		}
		used[h.num] = true
	}
	for j, t := range tracks {
		h := hint{ids: match.EditionOf(t.Tags), title: compact(t.Tags.First("TITLE")), artist: compact(strings.Join(t.Tags["ARTIST"], " / ")), disc: number(t.Tags.First("DISCNUMBER")), num: number(t.Tags.First("TRACKNUMBER")), isrc: compact(t.Tags.First("ISRC")), millis: t.Millis}
		remote[j] = h
		if h.num != strconv.Itoa(j) {
			zero = false
		}
	}
	for i, a := range local {
		if zero {
			n, _ := strconv.Atoi(a.num)
			a.num = strconv.Itoa(n - 1)
		}
		for j, b := range remote {
			exactTrack := a.ids.Track != "" && strings.EqualFold(a.ids.Track, b.ids.Track)
			if !exactTrack && a.disc != "" && b.disc != "" && a.disc != b.disc {
				continue
			}
			score, why := 0, ""
			if a.num != "" && a.num == b.num {
				score += 48
				why = "音轨号"
				if a.disc != "" && a.disc == b.disc {
					score += 16
					why = "碟号和音轨"
				}
				if zero {
					why = "从 00 编号"
				}
			}
			if a.millis > 0 && b.millis > 0 && a.millis-b.millis <= 3000 && b.millis-a.millis <= 3000 {
				score += 18
				if why == "" {
					why = "仅时长"
				}
			}
			if b.title != "" {
				if a.title == b.title {
					score += 115
					why = "曲名"
				} else if a.stem == b.title {
					score += 100
					why = "文件名"
				}
			}
			if a.isrc != "" && a.isrc == b.isrc {
				score += 140
				why = "ISRC"
			}
			if exactTrack {
				score += 500
				why = "发行曲目 ID"
			} else if a.ids.Recording != "" && strings.EqualFold(a.ids.Recording, b.ids.Recording) {
				score += 180
				why = "录音 ID"
			}
			if score == 0 {
				continue
			}
			if a.artist != "" && a.artist == b.artist {
				score += 9
			}
			left[i].consider(j, score, why)
			right[j].consider(i, score, why)
		}
	}
	out := make([]Link, len(files))
	for i, p := range left {
		out[i] = Link{-1, "未配对", false}
		if p.score == 0 {
			continue
		}
		q := right[p.index]
		if p.score-p.second < 8 || q.index != i || q.score-q.second < 8 {
			out[i].Reason = "配对有歧义"
			continue
		}
		a, b := local[i], remote[p.index]
		t := tracks[p.index]
		l := Link{p.index, p.reason, p.score >= 48}
		mismatch := func(reason string) { l.Trusted = false; l.Reason = reason }
		switch {
		case a.ids.Conflict(b.ids, false) != "":
			mismatch(a.ids.Conflict(b.ids, false))
		case a.disc != "" && b.disc != "" && a.disc != b.disc:
			mismatch("碟号不同")
		case a.isrc != "" && b.isrc != "" && a.isrc != b.isrc:
			mismatch("ISRC 冲突")
		case a.millis > 0 && b.millis > 0 && (a.millis-b.millis > 4000 || b.millis-a.millis > 4000):
			mismatch("时长冲突")
		case files[i].Title != "" && match.VersionConflict(files[i].Title, t.Tags.First("TITLE")):
			mismatch("版本不同")
		case a.title != "" && a.title != b.title:
			mismatch("曲名不同")
		case a.title == "" && a.stem != "" && a.stem != b.title:
			mismatch("文件名不同")
		case a.num != "" && b.num != "" && !zero && a.num != b.num:
			mismatch("音轨号不同")
		case a.artist != "" && b.artist != "" && a.artist != b.artist:
			mismatch("艺术家不同")
		}
		out[i] = l
	}
	return out
}

// Assign swaps occupants, including an unpaired slot, instead of reusing a
// source row twice. Both sides of a swap need an explicit review.
func Assign(links []Link, file, track int) {
	if track >= 0 {
		for i, l := range links {
			if i != file && l.Index == track {
				links[i] = Link{links[file].Index, "交换后待核对", false}
				break
			}
		}
	}
	links[file] = Link{track, "手动配对", track >= 0}
}
