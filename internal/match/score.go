// Package match keeps fetching, confidence and field application independent.
// Scores are evidence weights, never a probability or an acoustic fingerprint.
package match

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"meikotag/internal/lazyregexp"
	"meikotag/internal/media"
)

type Query struct {
	Title, Artist, Album, ISRC string
	Millis                     int64
	FromName                   bool
}
type Candidate struct {
	NumericID  string
	Source, ID string
	Query
	Tags                                          media.Tags
	ArtURL                                        string
	Lyrics, Translation, Romanization, WordLyrics string
	Score                                         Evidence
	deferred                                      *Query
}
type Evidence struct {
	Total, Title, Artist, Album, Duration int
	DeltaMS                               int64
	Warning, Version                      string
	ExactISRC                             bool
}

var trackIndex = lazyregexp.New(`^\s*(?:\d{1,2}[-.])?\d{1,3}[\s._-]+`)
var separators = lazyregexp.New(`\s+[-–—]\s+`)
var isrcPattern = lazyregexp.New(`^[a-z]{2}[a-z0-9]{3}[0-9]{7}$`)

func FromTrack(r media.Record) Query {
	q := Query{Title: r.Title, Artist: r.Artist, Album: r.Album, Millis: r.Millis, ISRC: r.Tags.First("ISRC")}
	if q.Title == "" {
		q.FromName = true
		name := trackIndex.ReplaceAllString(r.DisplayTitle(), "")
		parts := separators.Split(name, 2)
		q.Title = name
		if len(parts) == 2 {
			if q.Artist == "" {
				q.Artist = parts[0]
			}
			if canonical(q.Artist) == canonical(parts[1]) {
				q.Title = parts[0]
			} else {
				q.Title = parts[1]
			}
		}
	}
	return q
}
func canonical(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKC.String(strings.ToLower(s)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var instrumentalPattern = lazyregexp.New(`(?i)\b(instrumental|karaoke|off[\s-]*vocal|inst\.?)\b|伴奏|纯音乐|カラオケ`)

func Instrumental(title string) bool {
	return instrumentalPattern.MatchString(strings.ReplaceAll(title, "_", " "))
}

var variations = []*lazyregexp.Pattern{
	lazyregexp.New(`(?i)\b(live|concert)\b|现场|現場|ライ[ヴブ]`),
	lazyregexp.New(`(?i)\b(remix|rmx|mix)\b|混音|リミックス`),
	instrumentalPattern,
	lazyregexp.New(`(?i)\b(acoustic|unplugged)\b|不插电|不插電`),
	lazyregexp.New(`(?i)\b(cover|tribute)\b|翻唱|カバー`),
	lazyregexp.New(`(?i)\b(remaster(?:ed)?|re-recorded)\b|重制|重製`),
	lazyregexp.New(`(?i)\b(sped[\s-]*up|nightcore|speed[\s-]*up)\b|加速`),
	lazyregexp.New(`(?i)\bslowed\b|降速|慢速`),
	lazyregexp.New(`(?i)\b(radio edit|short|tv size|edit)\b|剪辑|截取`),
	lazyregexp.New(`(?i)\bextended\b|加长|加長`),
	lazyregexp.New(`(?i)\bdemo\b|小样`),
}

var editionNames = []string{"现场版", "混音版", "伴奏", "不插电", "翻唱", "重制版", "加速版", "降速版", "剪辑版", "加长版", "小样"}

func edition(q Query) (int, string) {
	var mask int
	var labels []string
	text := q.Title + " " + q.Album
	for i, pattern := range variations {
		if pattern.MatchString(text) {
			mask |= 1 << i
			labels = append(labels, editionNames[i])
		}
	}
	return mask, strings.Join(labels, " / ")
}
func variant(a, b string) bool {
	for _, re := range variations {
		if re.MatchString(a) != re.MatchString(b) {
			return true
		}
	}
	return false
}

// VersionConflict is shared with the album matcher.
func VersionConflict(a, b string) bool { return variant(a, b) }

// Normalized edit distance, in one working row. Limit input from third-party
// responses so a corrupt tag cannot cause quadratic work on megabytes of text.
func similarity(a, b string) int {
	a, b = canonical(a), canonical(b)
	if a == "" || b == "" {
		return -1
	}
	if a == b {
		return 100
	}
	x, y := []rune(a), []rune(b)
	if len(x) > 256 || len(y) > 256 {
		return 0
	}
	d := make([]int, len(y)+1)
	for i := range d {
		d[i] = i
	}
	for i, r := range x {
		prev := d[0]
		d[0] = i + 1
		for j, t := range y {
			cost := 1
			if r == t {
				cost = 0
			}
			before := d[j+1]
			d[j+1] = min(d[j]+1, before+1, prev+cost)
			prev = before
		}
	}
	return 100 - d[len(y)]*100/max(len(x), len(y))
}
func Compare(q, c Query) Evidence {
	e := Evidence{Title: similarity(q.Title, c.Title), Artist: similarity(q.Artist, c.Artist), Album: similarity(q.Album, c.Album), Duration: -1}
	if q.Millis > 0 && c.Millis > 0 {
		e.DeltaMS = c.Millis - q.Millis
		diff := math.Abs(float64(e.DeltaMS)) / 1000
		switch {
		case diff <= 1:
			e.Duration = 100
		case diff <= 2:
			e.Duration = 96
		case diff <= 4:
			e.Duration = 85
		case diff <= 7:
			e.Duration = 60
		case diff <= 12:
			e.Duration = 25
		default:
			e.Duration = 0
		}
	}
	sum, weights := 0, 0
	for _, w := range [][2]int{{e.Title, 45}, {e.Artist, 27}, {e.Duration, 20}, {e.Album, 8}} {
		if w[0] >= 0 {
			sum += w[0] * w[1]
			weights += w[1]
		}
	}
	if weights != 0 {
		e.Total = (sum + weights/2) / weights
	}
	localCode, remoteCode := canonical(q.ISRC), canonical(c.ISRC)
	e.ExactISRC = isrcPattern.MatchString(localCode) && localCode == remoteCode
	capAt := func(n int, reason string) {
		if e.Warning == "" || e.Total > n {
			e.Warning = reason
		}
		e.Total = min(e.Total, n)
	}
	if q.FromName {
		capAt(89, "曲名来自文件名")
	}
	if e.Duration < 0 {
		capAt(89, "缺少时长")
	}
	if e.Album >= 0 && e.Album < 55 {
		capAt(88, "专辑不同")
	}
	if e.Artist < 0 {
		capAt(79, "缺少艺术家")
	} else if e.Artist < 85 {
		capAt(78, "艺术家不一致")
	}
	if e.Title < 0 {
		capAt(45, "缺少曲名")
	} else if e.Title < 90 {
		capAt(79, "曲名差异较大")
	}
	if e.Duration >= 0 && e.Duration < 85 {
		capAt(74, "时长相差超过 4 秒")
	}
	local, localEdition := edition(q)
	other, otherEdition := edition(c)
	e.Version = otherEdition
	if local != other || (q.Title != c.Title && variant(q.Title, c.Title)) {
		kind := otherEdition
		if kind == "" {
			kind = localEdition
		}
		capAt(60, "版本待核对 · "+kind)
	}
	if q.ISRC != "" && c.ISRC != "" && !e.ExactISRC {
		capAt(54, "ISRC 不同")
	}
	if e.ExactISRC && e.Warning == "" {
		e.Total = 100
	}
	return e
}
func Rank(q Query, list []Candidate) {
	for i := range list {
		list[i].Score = Compare(q, list[i].Query)
	}
	sortScored(list)
}

func sortScored(list []Candidate) {
	slices.SortStableFunc(list, func(a, b Candidate) int {
		if n := cmp.Compare(b.Score.Total, a.Score.Total); n != 0 {
			return n
		}
		if a.Score.ExactISRC != b.Score.ExactISRC {
			if a.Score.ExactISRC {
				return -1
			}
			return 1
		}
		if d := cmp.Compare(priority(b), priority(a)); d != 0 {
			return d
		}
		return cmp.Compare(a.ID, b.ID)
	})
}
func priority(c Candidate) int {
	switch c.Source {
	case NetEase:
		return 5
	case LRCLib:
		if strings.Contains(c.Lyrics, "[") {
			return 4
		}
		return 1
	case MusicBrainz:
		return 3
	case ITunes:
		return 2
	}
	return 0
}

// Identical pressings returned by multiple catalogs do not block automation.
// A close but genuinely different result does, even above the user's threshold.
func Automatic(list []Candidate, threshold int, lyricsOnly bool) (Candidate, string) {
	if len(list) == 0 {
		return Candidate{}, "没有候选"
	}
	a := list[0]
	if a.Score.Warning != "" {
		return Candidate{}, a.Score.Warning
	}
	if a.Score.Total < max(90, threshold) {
		return Candidate{}, "匹配度低于阈值"
	}
	for _, b := range list[1:] {
		if a.Score.Total-b.Score.Total >= 4 {
			break
		}
		if canonical(a.Title) != canonical(b.Title) || canonical(a.Artist) != canonical(b.Artist) ||
			(!lyricsOnly && canonical(a.Album) != canonical(b.Album)) || math.Abs(float64(a.Millis-b.Millis)) > 2500 ||
			(a.ISRC != "" && b.ISRC != "" && canonical(a.ISRC) != canonical(b.ISRC)) {
			return Candidate{}, "多个相近版本，请手选"
		}
	}
	return a, ""
}
