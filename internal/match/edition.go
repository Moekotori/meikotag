package match

import (
	"strings"

	"meikotag/internal/lazyregexp"
)

type edition struct {
	label   string
	pattern *lazyregexp.Pattern
}

var accompaniment = lazyregexp.New(`(?i)\b(instrumental|karaoke|off[\s-]*vocal|inst\.?)\b|伴奏|纯音乐|カラオケ`)

var editions = [...]edition{
	{"现场版", lazyregexp.New(`(?i)\b(live|concert)\b|现场|現場|ライ[ヴブ]`)},
	{"混音版", lazyregexp.New(`(?i)\b(remix|rmx|mix)\b|混音|リミックス`)},
	{"伴奏", accompaniment},
	{"不插电", lazyregexp.New(`(?i)\b(acoustic|unplugged)\b|不插电|不插電`)},
	{"翻唱", lazyregexp.New(`(?i)\b(cover|tribute)\b|翻唱|カバー`)},
	{"重制版", lazyregexp.New(`(?i)\b(remaster(?:ed)?|re-recorded)\b|重制|重製`)},
	{"加速版", lazyregexp.New(`(?i)\b(sped[\s-]*up|nightcore|speed[\s-]*up)\b|加速`)},
	{"降速版", lazyregexp.New(`(?i)\bslowed\b|降速|慢速`)},
	{"剪辑版", lazyregexp.New(`(?i)\b(radio edit|short|tv size|edit)\b|剪辑|截取`)},
	{"加长版", lazyregexp.New(`(?i)\bextended\b|加长|加長`)},
	{"小样", lazyregexp.New(`(?i)\bdemo\b|小样`)},
}

func Instrumental(title string) bool {
	return accompaniment.MatchString(strings.ReplaceAll(title, "_", " "))
}

var versionTail = func() *lazyregexp.Pattern {
	var names []string
	for _, v := range editions {
		names = append(names, v.pattern.String())
	}
	marker := "(?:" + strings.Join(names, "|") + ")"
	// A credit before "Remix" is common. After the marker accept only
	// version qualifiers, dates and explicit venue or artist credits.
	const qualifier = `(?:\.?版?| (?i:ver\.?|version|(?:19|20)\d\d|(?:at|in|from|by|@) [^()（）【】\[\]]+))`
	bracketed := `[（(【\[][^()（）【】\[\]]{0,40}` + marker + qualifier + `[）)】\]]`
	dashed := `[–—-]\s*(?:\d{4} )?` + marker + qualifier
	bare := `[ .]+` + marker + `\.?版?`
	return lazyregexp.New("(?:" + bracketed + "|" + dashed + "|" + bare + `)\s*$`)
}()

// VersionBase is only a candidate key. Compare the original titles before
// trusting a pair. A version word in the middle of a title is not a suffix.
func VersionBase(title string) string {
	if cut := versionTail.FindStringIndex(strings.ReplaceAll(title, "_", " ")); cut != nil {
		base := strings.TrimRight(title[:cut[0]], " ._–—-")
		if base != "" {
			return base
		}
	}
	return title
}

func editionMask(text string) int {
	if text == "" {
		return 0
	}
	text = strings.ReplaceAll(text, "_", " ")
	var mask int
	for i, v := range editions {
		if v.pattern.MatchString(text) {
			mask |= 1 << i
		}
	}
	return mask
}

func editionLabel(mask int) string {
	if mask == 0 {
		return ""
	}
	var labels []string
	for i, v := range editions {
		if mask&(1<<i) != 0 {
			labels = append(labels, v.label)
		}
	}
	return strings.Join(labels, " / ")
}

func variant(a, b string) bool {
	return a != b && editionMask(a) != editionMask(b)
}

// VersionConflict is shared with the album matcher.
func VersionConflict(a, b string) bool { return variant(a, b) }
