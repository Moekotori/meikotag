package match

import (
	"cmp"
	"strings"

	"meikotag/internal/media"
)

// EditionIDs distinguishes a recording from a particular place on a release.
// IDs from different catalogues have independent namespaces.
type EditionIDs struct {
	Recording, Release, Track, Group, Discogs string
	Ambiguous, recordingAmbiguous             bool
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
	return EditionIDs{
		Recording:          t.First("MUSICBRAINZ_TRACKID"),
		Release:            t.First("MUSICBRAINZ_ALBUMID"),
		Track:              t.First("MUSICBRAINZ_RELEASETRACKID"),
		Group:              t.First("MUSICBRAINZ_RELEASEGROUPID"),
		Discogs:            t.First("DISCOGS_RELEASE_ID"),
		recordingAmbiguous: t.ConflictingID("MUSICBRAINZ_TRACKID"),
		Ambiguous:          t.HasIDConflict() || len(t["DISCOGS_RELEASE_ID"]) > 1,
	}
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

// Keep evidence from all nearby candidates. The first hit may not name
// a release or recording that two later catalogs disagree about.
func (a *EditionIDs) include(b EditionIDs, lyricsOnly bool) bool {
	if a.Conflict(b, lyricsOnly) != "" {
		return false
	}
	a.Recording = cmp.Or(a.Recording, b.Recording)
	if !lyricsOnly {
		a.Release = cmp.Or(a.Release, b.Release)
		a.Track = cmp.Or(a.Track, b.Track)
		a.Group = cmp.Or(a.Group, b.Group)
		a.Discogs = cmp.Or(a.Discogs, b.Discogs)
	}
	return true
}

func (a EditionIDs) Conflict(b EditionIDs, lyricsOnly bool) string {
	if a.recordingAmbiguous || b.recordingAmbiguous {
		return "已有录音标识冲突，请先核对扩展标签"
	}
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

// Only an explicit local identifier can rule a rival out of a close
// tie. Missing IDs and ambiguous editions are never negative evidence.
type idFields uint8

const (
	recordingField idFields = 1 << iota
	releaseField
	trackField
	groupField
	discogsField
)

func (e *Evidence) checkID(field idFields, local, remote string) {
	if local == "" || remote == "" {
		return
	}
	if strings.EqualFold(local, remote) {
		e.confirmed |= field
	} else {
		e.rejected |= field
	}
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
	if local != (EditionIDs{}) {
		e.checkID(recordingField, local.Recording, id.Recording)
		e.checkID(releaseField, local.Release, id.Release)
		e.checkID(trackField, local.Track, id.Track)
		e.checkID(groupField, local.Group, id.Group)
		e.checkID(discogsField, local.Discogs, id.Discogs)
	}
	if local.Track != "" {
		e.explicitRelease = e.confirmed&trackField != 0
	} else {
		e.explicitRelease = e.confirmed&(releaseField|discogsField) != 0
	}
	// A release group can contain many pressings. Even an exact group
	// match cannot replace a missing release or release-track ID.
	e.unverifiedRelease = !e.explicitRelease && (local.Group != "" || local.Release != "" || local.Discogs != "" || local.Track != "") || local.Group != "" && id.Group == ""
	e.explicitRelease = e.explicitRelease && e.releaseIssue == ""
	return e
}
