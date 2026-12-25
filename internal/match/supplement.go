package match

import (
	"cmp"
	"strings"
)

const supplementConflict = "备用来源的录音或发行版本冲突，请手选"

// Deferred results did not take part in Automatic. Check all eligible
// alternatives before trying the first one, even when the primary catalog
// supplied no recording ID. Release-only differences are irrelevant to lyrics.
type supplements struct {
	tags, readyLyrics *Candidate
	lyrics, covers    [3]*Candidate
}

type supplementNeeds struct {
	tags, lyrics, cover bool
}

func chooseSupplements(base Candidate, list []Candidate, threshold int, need supplementNeeds) (supplements, bool) {
	var choices supplements
	if need == (supplementNeeds{}) {
		return choices, true
	}
	ids := base.Edition()
	isrc, album := base.ISRC, base.Album
	shortest, longest := base.Millis, base.Millis
	nLyrics, nCovers := 0, 0
	for i := range list {
		x := &list[i]
		if x.Source == base.Source && x.ID == base.ID {
			continue
		}
		inline := need.lyrics && strings.TrimSpace(x.Lyrics) != ""
		words := need.lyrics && (inline || x.Source == NetEase || x.Source == QQ) && canSupplement(base, *x, threshold, true)
		art := need.cover && (x.ArtURL != "" || x.Source == NetEase)
		fields := need.tags && x.Source != LRCLib && len(x.Tags) > 0
		edition := (art || fields) && fallbackRecording(base, *x, threshold)
		if !words && !edition {
			continue
		}
		shortest, longest = min(shortest, x.Millis), max(longest, x.Millis)
		if longest-shortest > 2500 || !ids.include(x.Edition(), !edition) ||
			isrc != "" && x.ISRC != "" && !sameText(isrc, x.ISRC) {
			return supplements{}, false
		}
		isrc = cmp.Or(isrc, x.ISRC)
		// LRCLIB returns the lyrics in the search response. Keep them
		// even past the request limit, after higher-ranked lookups.
		if words && choices.readyLyrics == nil {
			if inline && x.Source == LRCLib {
				choices.readyLyrics = x
			} else if nLyrics < len(choices.lyrics) {
				choices.lyrics[nLyrics] = x
				nLyrics++
			}
		}
		if edition {
			if album != "" && x.Album != "" && !sameText(album, x.Album) {
				return supplements{}, false
			}
			album = cmp.Or(album, x.Album)
			if fields && choices.tags == nil {
				choices.tags = x
			}
			if art && nCovers < len(choices.covers) {
				choices.covers[nCovers] = x
				nCovers++
			}
		}
	}
	return choices, true
}
