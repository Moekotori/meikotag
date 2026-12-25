package match

import (
	"strconv"
	"strings"
)

type searchRelease struct {
	ID, Title, Date, Status, Country string
	Group                            struct{ ID string } `json:"release-group"`
	Credit                           []credit            `json:"artist-credit"`
	Media                            []searchMedium
}

func (r searchRelease) pinned(ids EditionIDs) int {
	if r.ID == "" || differentID(ids.Release, r.ID) {
		return 0
	}
	if ids.Track != "" {
		for _, disc := range r.Media {
			for _, track := range disc.tracks() {
				if strings.EqualFold(ids.Track, track.ID) {
					return 300
				}
			}
		}
	}
	if ids.Release != "" {
		return 200
	}
	return 0
}

type searchTrack struct{ Number, ID string }
type searchMedium struct {
	Position      int
	Track, Tracks []searchTrack
}

func (m searchMedium) tracks() []searchTrack {
	if len(m.Track) > 0 {
		return m.Track
	}
	return m.Tracks
}

type searchPosition struct {
	disc  int
	track searchTrack
}

// Search replies may contain several appearances of one recording on
// the same disc or different discs. A known track ID resolves this tie.
func positions(media []searchMedium, pin string) []searchPosition {
	var result []searchPosition
	for _, disc := range media {
		for _, v := range disc.tracks() {
			entry := searchPosition{disc.Position, v}
			if pin != "" && strings.EqualFold(v.ID, pin) {
				return []searchPosition{entry}
			}
			if len(result) < 36 {
				result = append(result, entry)
			}
		}
	}
	if len(result) == 0 {
		var disc int
		if len(media) == 1 {
			disc = media[0].Position
		}
		return []searchPosition{{disc: disc}}
	}
	return result
}
func (v searchPosition) apply(base Candidate, unique bool) Candidate {
	x := base
	if !unique {
		x.Tags = base.Tags.Copy()
		id := v.track.ID
		if id == "" {
			id = strconv.Itoa(v.disc) + "-" + v.track.Number
		}
		x.ID += "/" + id
		x.ambiguousPosition = true
	}
	numeric(x.Tags, "DISCNUMBER", v.disc)
	set(x.Tags, "TRACKNUMBER", v.track.Number)
	set(x.Tags, "MUSICBRAINZ_RELEASETRACKID", v.track.ID)
	x.IDs = EditionOf(x.Tags)
	return x
}
