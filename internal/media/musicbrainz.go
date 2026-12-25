package media

import (
	"errors"
	"strings"
)

// MusicBrainz uses a UFID for recordings and readable TXXX descriptions
// for releases. Vorbis-style names from older MeikoTag files remain aliases.
const mbOwner = "http://musicbrainz.org" + "\x00"

func id3CustomKey(desc string) string {
	upper := strings.ToUpper(desc)
	switch upper {
	case "MUSICBRAINZ ALBUM TYPE":
		return "RELEASETYPE"
	case "MUSICBRAINZ ALBUM STATUS":
		return "RELEASESTATUS"
	case "MUSICBRAINZ ALBUM RELEASE COUNTRY":
		return "RELEASECOUNTRY"
	case "ACOUSTID ID":
		return "ACOUSTID_ID"
	case "TOTALTRACKS", "TOTALDISCS":
		return totalName(upper)
	case "MUSICBRAINZ TRACK ID":
		return "MUSICBRAINZ_TRACKID"
	case "MUSICBRAINZ ALBUM ID":
		return "MUSICBRAINZ_ALBUMID"
	case "MUSICBRAINZ ARTIST ID":
		return "MUSICBRAINZ_ARTISTID"
	case "MUSICBRAINZ ALBUM ARTIST ID":
		return "MUSICBRAINZ_ALBUMARTISTID"
	case "MUSICBRAINZ RELEASE TRACK ID":
		return "MUSICBRAINZ_RELEASETRACKID"
	case "MUSICBRAINZ RELEASE GROUP ID":
		return "MUSICBRAINZ_RELEASEGROUPID"
	case "MUSICBRAINZ WORK ID":
		return "MUSICBRAINZ_WORKID"
	case "MUSICBRAINZ DISC ID":
		return "MUSICBRAINZ_DISCID"
	case "MUSICBRAINZ ORIGINAL ALBUM ID":
		return "MUSICBRAINZ_ORIGINALALBUMID"
	}
	return upper
}
func id3CustomName(key string) string {
	switch key {
	case "RELEASETYPE":
		return "MusicBrainz Album Type"
	case "RELEASESTATUS":
		return "MusicBrainz Album Status"
	case "RELEASECOUNTRY":
		return "MusicBrainz Album Release Country"
	case "ACOUSTID_ID":
		return "Acoustid Id"
	case "MUSICBRAINZ_ALBUMID":
		return "MusicBrainz Album Id"
	case "MUSICBRAINZ_ARTISTID":
		return "MusicBrainz Artist Id"
	case "MUSICBRAINZ_ALBUMARTISTID":
		return "MusicBrainz Album Artist Id"
	case "MUSICBRAINZ_RELEASETRACKID":
		return "MusicBrainz Release Track Id"
	case "MUSICBRAINZ_RELEASEGROUPID":
		return "MusicBrainz Release Group Id"
	case "MUSICBRAINZ_WORKID":
		return "MusicBrainz Work Id"
	case "MUSICBRAINZ_DISCID":
		return "MusicBrainz Disc Id"
	case "MUSICBRAINZ_ORIGINALALBUMID":
		return "MusicBrainz Original Album Id"
	}
	return key
}

func singleIdentifier(k string) bool {
	switch k {
	case "MUSICBRAINZ_TRACKID", "MUSICBRAINZ_ALBUMID", "MUSICBRAINZ_RELEASETRACKID", "MUSICBRAINZ_RELEASEGROUPID", "DISCOGS_RELEASE_ID":
		return true
	}
	return false
}

// Leave the raw frames alone on unrelated edits. Equivalent legacy and
// standard frames count as one value, conflicting values stay visible.
func (t Tags) addID3Values(k string, values ...string) {
	if k == "ORIGINALDATE" || k == "RELEASESTATUS" || k == "RELEASETYPE" || k == "RELEASECOUNTRY" || k == "COMPILATION" || k == "TRACKTOTAL" || k == "DISCTOTAL" {
		for _, v := range values {
			t.addDistinct(k, v)
		}
		return
	}
	if !singleIdentifier(k) {
		t[k] = append(t[k], values...)
		return
	}
	for _, v := range values {
		if len(t[k]) == 0 || !strings.EqualFold(t[k][0], v) {
			t[k] = append(t[k], v)
		}
	}
}

func (t Tags) ConflictingID(k string) bool {
	if !singleIdentifier(k) || len(t[k]) < 2 {
		return false
	}
	for _, id := range t[k][1:] {
		if !strings.EqualFold(id, t[k][0]) {
			return true
		}
	}
	return false
}
func (t Tags) HasIDConflict() bool {
	return t.ConflictingID("MUSICBRAINZ_TRACKID") || t.ConflictingID("MUSICBRAINZ_ALBUMID") || t.ConflictingID("MUSICBRAINZ_RELEASETRACKID") || t.ConflictingID("MUSICBRAINZ_RELEASEGROUPID") || t.ConflictingID("DISCOGS_RELEASE_ID")
}

func validateRecordingID(id string) error {
	bad := errors.New("MusicBrainz 录音 ID 应为 36 位 UUID，请检查后再保存")
	if len(id) != 36 {
		return bad
	}
	for i, c := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return bad
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return bad
		}
	}
	return nil
}
