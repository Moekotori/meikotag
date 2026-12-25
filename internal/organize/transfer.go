package organize

import (
	"errors"
	"slices"
	"strings"

	"meikotag/internal/match"
	"meikotag/internal/media"
)

type TransferOptions struct {
	Text, Personal, Lyrics, Sidecars, Cover, Overwrite bool
}

func (o TransferOptions) accepts(k string) bool {
	k = FieldKey(k)
	if media.IsLyrics(k) {
		return o.Lyrics
	}
	// Measured and container-specific values must belong to the new audio.
	if validField(k, false) != nil || strings.HasPrefix(k, "REPLAYGAIN") || strings.HasPrefix(k, "R128_") || strings.HasPrefix(k, "ACOUSTID") || strings.HasPrefix(k, "DISCOGS_") || strings.HasPrefix(k, "MUSICBRAINZ") || strings.HasPrefix(k, "BWF") || strings.HasPrefix(k, "DSD") || strings.HasPrefix(k, "ITUN") {
		return false
	}
	if strings.HasPrefix(k, "PERFORMER:") {
		return o.Text
	}
	switch k {
	case "ENCODER", "ENCODEDBY", "ENCODING", "ENCODERSETTINGS", "LENGTH", "DURATION", "BITRATE", "SAMPLERATE", "ISRC", "BPM", "INITIALKEY", "CUESHEET", "CDTOC", "WAVEFORMATEX", "MD5", "MD5SUM", "SOUNDCHECK":
		return false
	case "ARTISTS", "ALBUMARTISTS", "RELEASECOUNTRY", "RELEASETYPE", "RELEASESTATUS", "MEDIA", "DISCSUBTITLE", "ORIGINALALBUM", "ORIGINALARTIST", "ORIGINALYEAR", "EDITION", "VERSION", "WORK", "MOVEMENT", "MOVEMENTNUMBER", "MOVEMENTTOTAL", "SHOWMOVEMENT", "TITLE", "ARTIST", "ALBUM", "ALBUMARTIST", "TRACKNUMBER", "TRACKTOTAL", "DISCNUMBER", "DISCTOTAL", "DATE", "YEAR", "COMPOSER", "CONDUCTOR", "PERFORMER", "LYRICIST", "ARRANGER", "LABEL", "PUBLISHER", "CATALOGNUMBER", "BARCODE", "COPYRIGHT", "ORIGINALDATE", "COMPILATION":
		return o.Text
	}
	return o.Personal
}

// An existing draft (including an explicit removal) always takes precedence.
// Do not mix synchronized lyrics with an existing, unrelated lyric bundle.
func (o TransferOptions) Propose(src, dst media.Record, pending media.Patch) (media.Patch, error) {
	p := media.Patch{Tags: media.Tags{}}
	if why := match.EditionOf(dst.Tags).Conflict(match.EditionOf(src.Tags), false); why != "" {
		return p, errors.New(why + "，已停止迁移")
	}
	keepLyrics := !o.Overwrite && dst.Tags.HasOriginal()
	for k := range pending.Tags {
		if media.IsLyrics(k) {
			keepLyrics = true
			break
		}
	}
	for k, vs := range src.Tags {
		if _, locked := pending.Tags[k]; locked || len(vs) == 0 || !o.accepts(k) || slices.Equal(vs, dst.Tags[k]) {
			continue
		}
		if src.Tags.ConflictingValue(k) || dst.Tags.ConflictingValue(k) {
			continue
		}
		if media.IsLyrics(k) && keepLyrics {
			continue
		}
		if len(dst.Tags[k]) != 0 && !o.Overwrite {
			continue
		}
		if strings.TrimSpace(vs[0]) == "" {
			continue
		}
		p.Tags[k] = vs
	}
	if o.Cover && len(src.Cover) > 0 && !pending.ChangeCover && (o.Overwrite || !dst.HasCover) && !dst.SameCover(src.Cover) {
		p.ChangeCover = true
		p.Cover = src.Cover
	}
	return p, p.Validate()
}
