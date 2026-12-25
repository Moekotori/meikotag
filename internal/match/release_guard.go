package match

import (
	"strings"

	"meikotag/internal/media"
)

// EditionIDs distinguishes a recording from a particular place on a release.
// IDs from different catalogues have independent namespaces.
type EditionIDs struct {
	Recording, Release, Track, Group, Discogs string
	Ambiguous                                 bool
}

func (a Album) Edition() EditionIDs {
	switch a.Source {
	case MusicBrainz:
		return EditionIDs{Release: a.ID}
	case Discogs:
		return EditionIDs{Discogs: a.ID}
	}
	return EditionIDs{}
}

func EditionOf(t media.Tags) EditionIDs {
	return EditionIDs{Recording: t.First("MUSICBRAINZ_TRACKID"), Release: t.First("MUSICBRAINZ_ALBUMID"),
		Track: t.First("MUSICBRAINZ_RELEASETRACKID"), Group: t.First("MUSICBRAINZ_RELEASEGROUPID"),
		Discogs: t.First("DISCOGS_RELEASE_ID"), Ambiguous: t.HasIDConflict() || len(t["DISCOGS_RELEASE_ID"]) > 1}
}

// Prefer a known local ISRC only if the recording actually carries it.
// Several unrelated codes are candidates, never a priority-ordered list.
func uniqueISRC(list []string, local string) string {
	var first, key string
	different := false
	want := canonical(local)
	for _, v := range list {
		v = strings.TrimSpace(v)
		cur := canonical(v)
		if cur == "" {
			continue
		}
		if cur == want && want != "" {
			return local
		}
		if key == "" {
			key, first = cur, v
		} else if key != cur {
			different = true
		}
	}
	if different {
		return ""
	}
	return first
}

func differentID(a, b string) bool { return a != "" && b != "" && !strings.EqualFold(a, b) }

func (a EditionIDs) Conflict(b EditionIDs, lyricsOnly bool) string {
	if differentID(a.Recording, b.Recording) {
		return "录音 ID 不同"
	}
	if lyricsOnly {
		return ""
	}
	if a.Ambiguous || b.Ambiguous {
		return "已有标识冲突，请先核对扩展标签"
	}
	if differentID(a.Release, b.Release) || differentID(a.Discogs, b.Discogs) || differentID(a.Group, b.Group) {
		return "发行版本 ID 不同"
	}
	if differentID(a.Track, b.Track) {
		return "发行曲目 ID 不同"
	}
	return ""
}

func (c Candidate) Edition() EditionIDs {
	if c.IDs != (EditionIDs{}) {
		return c.IDs
	}
	return EditionOf(c.Tags)
}

func (s scorer) assess(v Candidate) Evidence {
	e := s.compare(v.Query)
	id := v.Edition()
	if why := s.q.IDs.Conflict(id, true); why != "" {
		e.Warning = why
	}
	e.releaseIssue = s.q.IDs.Conflict(id, false)
	if e.releaseIssue == "" && v.ambiguousRelease {
		e.releaseIssue = "同一录音有多个发行版本，请手选"
	}
	if e.releaseIssue == "" && v.ambiguousPosition {
		e.releaseIssue = "同一录音有多个轨位，请手选"
	}
	// An ID-less catalogue cannot verify a local edition, even at 100%.
	// Keep it available for manual review and for recording-level lyrics.
	local := s.q.IDs
	if local.Track != "" {
		e.explicitRelease = strings.EqualFold(local.Track, id.Track)
	} else {
		e.explicitRelease = local.Release != "" && strings.EqualFold(local.Release, id.Release) ||
			local.Discogs != "" && strings.EqualFold(local.Discogs, id.Discogs)
	}
	// A release group can contain many pressings. Even an exact group
	// match cannot replace a missing release or release-track ID.
	e.unverifiedRelease = !e.explicitRelease && (local.Group != "" || local.Release != "" || local.Discogs != "" || local.Track != "") || local.Group != "" && id.Group == ""
	e.explicitRelease = e.explicitRelease && e.releaseIssue == ""
	return e
}
