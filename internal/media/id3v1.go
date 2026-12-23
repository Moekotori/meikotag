package media

import (
	"bytes"
	"strconv"
	"strings"

	"meikotag/internal/charset"
)

func v1Fields(b []byte) [5][]byte {
	end := 127
	if b[125] == 0 && b[126] != 0 {
		end = 125
	}
	return [5][]byte{b[3:33], b[33:63], b[63:93], b[93:97], b[97:end]}
}

var v1Names = [...]string{"TITLE", "ARTIST", "ALBUM", "DATE", "COMMENT"}

// Prefer each ID3v2 value independently. The legacy tail often carries the
// only artist, year or track number even when a front tag is present.
func readV1(b []byte, r *Record, full bool) {
	for i, raw := range v1Fields(b) {
		key := v1Names[i]
		if (!full && i >= 3) || r.Tags.First(key) != "" {
			continue
		}
		if value := strings.TrimSpace(legacy(raw)); value != "" {
			r.Tags[key] = []string{value}
		}
	}
	if !full {
		return
	}
	if b[125] == 0 && b[126] != 0 && r.Tags.First("TRACKNUMBER") == "" {
		r.Tags["TRACKNUMBER"] = []string{strconv.Itoa(int(b[126]))}
	}
	if code := int(b[127]); code < len(v1Genre) && r.Tags.First("GENRE") == "" {
		r.Tags["GENRE"] = []string{v1Genre[code]}
	}
}

// The full edited value is written to ID3v2. In an existing v1 slot mirror
// it only when it fits without truncation and survives the original codec.
// Clear a superseded slot when it cannot represent the edit, so a later
// deletion of the front tag cannot resurrect obsolete metadata.
func patchV1(raw []byte, p Tags) []byte {
	out := bytes.Clone(raw)
	for i, dst := range v1Fields(out) {
		values, ok := p[v1Names[i]]
		if !ok {
			continue
		}
		previous := bytes.TrimRight(dst, "\x00 ")
		codec := "Latin-1"
		if f, err := charset.Detect(previous, ""); err == nil && (f.Name != "UTF-8" || bytes.IndexFunc(previous, func(r rune) bool { return r >= 128 }) >= 0) {
			codec = f.Name
		}
		clear(dst)
		if len(values) != 1 || len(values[0]) > 4*len(dst) {
			continue
		}
		next, err := charset.Codec(codec).NewEncoder().Bytes([]byte(values[0]))
		if err == nil && len(next) <= len(dst) && legacy(next) == values[0] {
			copy(dst, next)
		}
	}
	if values, ok := p["TRACKNUMBER"]; ok && raw[125] == 0 && raw[126] != 0 {
		out[126] = 0
		if len(values) == 1 {
			v, err := strconv.ParseUint(values[0], 10, 8)
			if err == nil {
				out[126] = byte(v)
			}
		}
	}
	if values, ok := p["GENRE"]; ok {
		out[127] = 255
		if len(values) == 1 {
			for code, name := range v1Genre {
				if strings.EqualFold(values[0], name) {
					out[127] = byte(code)
					break
				}
			}
		}
	}
	if bytes.Equal(raw, out) {
		return nil
	}
	return out
}

// ID3v1 and Winamp genre numbers 0–191, names matched to the local TagLib
// backend on single-tag files. Keep them available even when a front ID3v2
// block would hide the entire tail from that backend.
var v1Genre = [...]string{
	"Blues", "Classic Rock", "Country", "Dance", "Disco", "Funk",
	"Grunge", "Hip-Hop", "Jazz", "Metal", "New Age", "Oldies",
	"Other", "Pop", "R&B", "Rap", "Reggae", "Rock",
	"Techno", "Industrial", "Alternative", "Ska", "Death Metal", "Pranks",
	"Soundtrack", "Euro-Techno", "Ambient", "Trip-Hop", "Vocal", "Jazz-Funk",
	"Fusion", "Trance", "Classical", "Instrumental", "Acid", "House",
	"Game", "Sound Clip", "Gospel", "Noise", "Alternative Rock", "Bass",
	"Soul", "Punk", "Space", "Meditative", "Instrumental Pop", "Instrumental Rock",
	"Ethnic", "Gothic", "Darkwave", "Techno-Industrial", "Electronic", "Pop-Folk",
	"Eurodance", "Dream", "Southern Rock", "Comedy", "Cult", "Gangsta",
	"Top 40", "Christian Rap", "Pop/Funk", "Jungle", "Native American", "Cabaret",
	"New Wave", "Psychedelic", "Rave", "Showtunes", "Trailer", "Lo-Fi",
	"Tribal", "Acid Punk", "Acid Jazz", "Polka", "Retro", "Musical",
	"Rock & Roll", "Hard Rock", "Folk", "Folk Rock", "National Folk", "Swing",
	"Fast Fusion", "Bebop", "Latin", "Revival", "Celtic", "Bluegrass",
	"Avant-garde", "Gothic Rock", "Progressive Rock", "Psychedelic Rock", "Symphonic Rock", "Slow Rock",
	"Big Band", "Chorus", "Easy Listening", "Acoustic", "Humour", "Speech",
	"Chanson", "Opera", "Chamber Music", "Sonata", "Symphony", "Booty Bass",
	"Primus", "Porn Groove", "Satire", "Slow Jam", "Club", "Tango",
	"Samba", "Folklore", "Ballad", "Power Ballad", "Rhythmic Soul", "Freestyle",
	"Duet", "Punk Rock", "Drum Solo", "A Cappella", "Euro-House", "Dancehall",
	"Goa", "Drum & Bass", "Club-House", "Hardcore Techno", "Terror", "Indie",
	"Britpop", "Worldbeat", "Polsk Punk", "Beat", "Christian Gangsta Rap", "Heavy Metal",
	"Black Metal", "Crossover", "Contemporary Christian", "Christian Rock", "Merengue", "Salsa",
	"Thrash Metal", "Anime", "Jpop", "Synthpop", "Abstract", "Art Rock",
	"Baroque", "Bhangra", "Big Beat", "Breakbeat", "Chillout", "Downtempo",
	"Dub", "EBM", "Eclectic", "Electro", "Electroclash", "Emo",
	"Experimental", "Garage", "Global", "IDM", "Illbient", "Industro-Goth",
	"Jam Band", "Krautrock", "Leftfield", "Lounge", "Math Rock", "New Romantic",
	"Nu-Breakz", "Post-Punk", "Post-Rock", "Psytrance", "Shoegaze", "Space Rock",
	"Trop Rock", "World Music", "Neoclassical", "Audiobook", "Audio Theatre", "Neue Deutsche Welle",
	"Podcast", "Indie Rock", "G-Funk", "Dubstep", "Garage Rock", "Psybient",
}
