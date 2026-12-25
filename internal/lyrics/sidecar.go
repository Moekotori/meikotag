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
	multipleEcho := false
	for _, f := range group {
		if f == path {
			continue
		}
		name, _, _ := inputName(f)
		switch Companion(f) {
		case Word:
			if word != "" {
				return ""
			}
			word = f
		case Main:
			if strings.HasSuffix(strings.ToLower(name), ".echo-lyrics.json") {
				multipleEcho = echo != ""
				echo = f
			}
		}
	}
	if word != "" {
		return word
	}
	if multipleEcho {
		return ""
	}
	return echo
}

// Keep the lookup priority separate from file-dialog order. Automatic
// pairing only accepts specific JSON, XML and YAML names.
var sidecarRank = func() map[string]int {
	order := strings.Fields("lrc ttml vtt yrc qrc krc srt ass ssa trc lrcx snc txt echo-lyrics.json spl lys lyl lqe ksc awlrc elrc eslrc lrc8 lrcutf8 lrc1 lrc2 lrcv2 lrcn ttml2 itt dfxp webvtt sbv smi sami mpl2 bcc json3 srv1 srv2 srv3 ytt lyrics.json lyrics.xml lyricsfile.yaml lyricsfile.yml lyrics lyric lyr tlrc rlrc ja.lrc zh.lrc en.lrc romaji.lrc trans.lrc sub lab")
	ranks := make(map[string]int, len(order))
	for i, suffix := range order {
		ranks[suffix] = i + 1
	}
	return ranks
}()

func sidecarSuffix(suffix string) bool {
	if sidecarRank[suffix] != 0 {
		return true
	}
	marker, ext, ok := strings.Cut(suffix, ".")
	return ok && (laneMarker(marker) != "" || languageMarker(marker)) &&
		ext != "tlrc" && ext != "rlrc" && !strings.HasSuffix(ext, ".lrc") && sidecarRank[ext] != 0
}

// SidecarBases lists possible stems or complete audio names without deciding
// ownership. For example, "a.en.lrc" can belong to "a.flac" or "a.en.mp3".
// The rename planner must detect that ambiguity before moving anything.
func SidecarBases(name string) []string {
	// Renaming an attachment does not require being able to edit the
	// container. Keep the full suffix on disk, and match the inner name.
	name, ext, _ := inputName(name)
	if !textExtension[ext] {
		return nil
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
		if sidecarSuffix(suffix) {
			bases = append(bases, name[:at])
		}
		end = at
	}
	return bases
}

// Prefer unqualified text, then the full audio name, then additional
// lanes and compressed files. Classify each directory entry just once:
// the ".it" in song.it.lrc can be a file extension or a language.
func sidecarMatches(path string, found map[string]string) []string {
	if len(found) == 0 {
		return nil
	}
	prefix := extension(path) + "."
	type candidate struct {
		name string
		rank int
	}
	var matches []candidate
	for suffix, name := range found {
		rest, full := strings.CutPrefix(strings.ToLower(suffix), prefix)
		rank := sidecarRank[rest]
		if rank == 0 {
			inner, _, _ := inputName(rest)
			if !sidecarSuffix(inner) {
				continue
			}
			rank = 2*len(sidecarRank) + 1
		} else if full {
			rank += len(sidecarRank)
		}
		matches = append(matches, candidate{name, rank})
	}
	if len(matches) == 0 {
		return nil
	}
	slices.SortFunc(matches, func(a, b candidate) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return strings.Compare(a.name, b.name)
	})
	dir := filepath.Dir(path)
	paths := make([]string, len(matches))
	for i, m := range matches {
		paths[i] = filepath.Join(dir, m.name)
	}
	return paths
}
