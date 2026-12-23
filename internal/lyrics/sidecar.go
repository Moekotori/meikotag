package lyrics

import (
	"path/filepath"
	"slices"
	"strings"
)

// Suffix returns a name that the sidecar scanner can map back to this lane.
func Suffix(key, kind string) string {
	ext := Extension(kind)
	switch key {
	case Trans:
		if ext == "lrc" {
			return ".tlrc"
		}
		return ".trans." + ext
	case Roman:
		if ext == "lrc" {
			return ".rlrc"
		}
		return ".romaji." + ext
	case Word:
		return ".word." + ext
	case Kana:
		return ".kana." + ext
	}
	return "." + ext
}

// Stem removes a single lyrics extension, including a multi-part extension.
func Stem(path string) string {
	if name, kind, ok := inputType(path); ok && kind != "" && kind != "miz" {
		path = name
	}
	for _, suffix := range []string{".echo-lyrics.json", ".lyrics.json", ".lyricsfile.yml", ".lyricsfile.yaml", ".lyrics.xml", filepath.Ext(path)} {
		if strings.HasSuffix(strings.ToLower(path), strings.ToLower(suffix)) {
			return path[:len(path)-len(suffix)]
		}
	}
	return path
}

// An exported ECHO document and its split tracks can express a shared word
// boundary once or twice. A true version conflict must still stop the import.
func SameTrack(key, a, b string) bool {
	if a == b {
		return true
	}
	if key != Word {
		return false
	}
	left, lh, err := readRows(a)
	if err != nil {
		return false
	}
	right, rh, err := readRows(b)
	return err == nil && len(left) > 0 && slices.Equal(lh, rh) && slices.EqualFunc(left, right, func(x, y Cue) bool {
		return x.Text == y.Text && x.Start == y.Start && x.End == y.End && len(x.Words) > 0 && slices.Equal(x.Words, y.Words)
	})
}

// Unqualified language codes are ambiguous by themselves. Only interpret
// them as companions when an unqualified original is also present.
func laneMarker(marker string) string {
	switch marker {
	case "t", "trans", "translation", "translated", "译文", "翻译", "翻譯", "中译":
		return Trans
	case "r", "rom", "roman", "romaji", "romanization", "romanisation", "pinyin", "py", "罗马音", "羅馬音", "拼音":
		return Roman
	case "kana", "假名", "かな":
		return Kana
	case "word", "words", "逐字":
		return Word
	}
	return ""
}
func languageMarker(marker string) bool {
	switch marker {
	case "zh", "zh-cn", "zh-hans", "zh-hant", "zh-tw", "cn", "cht", "chs", "en", "eng", "ja", "jp", "jpn", "ko", "kr", "fr", "de", "it", "es", "ru", "pt", "中文", "英文", "日文", "韩文":
		return true
	}
	return false
}

func companionMarker(path string) string {
	return strings.TrimPrefix(filepath.Ext(Stem(strings.ToLower(filepath.Base(path)))), ".")
}
func Companion(path string) string {
	name, _, _ := inputType(path)
	switch strings.ToLower(filepath.Ext(name)) {
	case ".tlrc":
		return Trans
	case ".rlrc":
		return Roman
	}
	if lane := laneMarker(companionMarker(path)); lane != "" {
		return lane
	}
	return Main
}
func CompanionIn(path string, group []string) string {
	if role := Companion(path); role != Main {
		return role
	}
	if !languageMarker(companionMarker(path)) {
		return Main
	}
	for _, p := range group {
		if Companion(p) == Main && !languageMarker(companionMarker(p)) {
			return Trans
		}
	}
	return Main
}

// Pair a preview only with a unique sidecar from the same song. A manually
// picked external file must never inherit another song's word timing.
func PreviewWordFile(path string, group []string) string {
	if path == "" || !slices.Contains(group, path) || CompanionIn(path, group) != Main {
		return ""
	}
	var word, echo string
	for _, f := range group {
		if f == path {
			continue
		}
		switch {
		case Companion(f) == Word:
			if word != "" {
				return ""
			}
			word = f
		case strings.HasSuffix(strings.ToLower(f), ".echo-lyrics.json") && Companion(f) == Main:
			echo = f
		}
	}
	if word != "" {
		return word
	}
	return echo
}

func pairedSuffix(suffix string) bool {
	marker, ext, ok := strings.Cut(suffix, ".")
	return ok && (laneMarker(marker) != "" || languageMarker(marker)) &&
		ext != "tlrc" && ext != "rlrc" && !strings.HasSuffix(ext, ".lrc") && slices.Contains(sidecarExtensions, ext)
}

// SidecarBases lists possible stems or complete audio names without deciding
// ownership. For example, "a.en.lrc" can belong to "a.flac" or "a.en.mp3".
// The rename planner must detect that ambiguity before moving anything.
func SidecarBases(name string) []string {
	if plain, kind, ok := inputType(name); ok && kind != "" && kind != "miz" {
		name = plain
	}
	var bases []string
	end := len(name)
	// At most a language/role and a two-part extension.
	for range 3 {
		at := strings.LastIndexByte(name[:end], '.')
		if at <= 0 {
			break
		}
		suffix := strings.ToLower(name[at+1:])
		if slices.Contains(sidecarExtensions, suffix) || pairedSuffix(suffix) {
			bases = append(bases, name[:at])
		}
		end = at
	}
	return bases
}

// Reuse the single directory enumeration for both "song.lrc" and
// "song.flac.lrc". Explicit paired lanes follow the primary candidates.
func sidecarMatches(path string, found map[string]string) []string {
	var paths, paired []string
	for _, prefix := range []string{"", strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".") + "."} {
		if prefix == "." {
			continue
		}
		for _, ext := range sidecarExtensions {
			if name := found[prefix+ext]; name != "" {
				paths = append(paths, filepath.Join(filepath.Dir(path), name))
			}
		}
		for suffix, name := range found {
			rest, ok := strings.CutPrefix(suffix, prefix)
			if !ok || slices.Contains(sidecarExtensions, rest) {
				continue
			}
			// Compressed variants are uncommon. Check candidates already
			// returned by the directory enumeration instead of probing disk.
			if inner, kind := stripCompression(rest); kind != "" {
				if !slices.Contains(sidecarExtensions, inner) && !pairedSuffix(inner) {
					continue
				}
			} else if !pairedSuffix(rest) {
				continue
			}
			paired = append(paired, filepath.Join(filepath.Dir(path), name))
		}
	}
	slices.Sort(paired)
	return append(paths, paired...)
}
