package media

import (
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

func isMP4(format string) bool {
	switch format {
	case "MP4", "M4A", "M4B", "M4P", "ALAC", "MP4A", "M4R", "3GA", "3GP", "3G2":
		return true
	}
	return false
}

// MP4's freeform item names cannot contain a colon. Use readable aliases
// for the standard lanes, and escape any other non-Latin descriptor.
func diskName(key string) string {
	switch key {
	case "LYRICS:TRANSLATION", "LYRICS:ROMANIZATION", "LYRICS:WORD", "LYRICS:KANA", "LYRICS:ECHO", "LYRICS:SOURCE":
		return strings.Replace(key, ":", "_", 1)
	}
	if strings.Contains(key, ":") || strings.HasPrefix(key, "MEIKOTAG-KEY-") || len(key) != utf8.RuneCountInString(key) {
		return "MEIKOTAG-KEY-" + strings.ToUpper(hex.EncodeToString([]byte(key)))
	}
	return key
}
func logicalName(k string) string {
	switch k {
	case "LYRICS_TRANSLATION", "LYRICS_ROMANIZATION", "LYRICS_WORD", "LYRICS_KANA", "LYRICS_ECHO", "LYRICS_SOURCE":
		return strings.Replace(k, "_", ":", 1)
	}
	if hexKey, ok := strings.CutPrefix(k, "MEIKOTAG-KEY-"); ok {
		if raw, e := hex.DecodeString(hexKey); e == nil && utf8.Valid(raw) && len(raw) > 0 && diskName(string(raw)) == k {
			return string(raw)
		}
	}
	return k
}

// TagLib exposes the native Apple movement atoms under these names.
// Older MeikoTag and Picard-style freeform fields share their logical
// names. Merge both when reading and replace only explicitly edited atoms.
var mp4Movements = [...]struct{ logical, native string }{
	{"MOVEMENT", "MOVEMENTNAME"}, {"MOVEMENTTOTAL", "MOVEMENTCOUNT"}, {"SHOWMOVEMENT", "SHOWWORKMOVEMENT"},
}

func mp4Fields(in Tags, toDisk bool) Tags {
	out := make(Tags, len(in))
	for k, v := range in {
		name := logicalName(k)
		if toDisk {
			name = diskName(k)
		}
		out[name] = v
	}
	for _, pair := range mp4Movements {
		if toDisk {
			if v, ok := in[pair.logical]; ok {
				out[pair.native], out[pair.logical] = v, nil
			}
		} else if v, ok := in[pair.native]; ok {
			delete(out, pair.native)
			delete(out, pair.logical)
			for _, values := range [][]string{v, in[pair.logical]} {
				for _, value := range values {
					out.addDistinct(pair.logical, value)
				}
			}
		}
	}
	return out
}
