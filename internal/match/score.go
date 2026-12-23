// Package match keeps fetching, confidence and field application independent.
// Scores are evidence weights, never a probability or an acoustic fingerprint.
package match

import (
	"cmp"
	"math"
	"path/filepath"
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
	Warning, Version, Hint                string
	otherRelease                          bool
	ExactISRC                             bool
}

var trackIndex = lazyregexp.New(`^\s*(?:\d{1,2}[-.])?\d{1,3}[\s._-]+`)
var separators = lazyregexp.New(`\s+[-–—]\s+`)
var isrcPattern = lazyregexp.New(`^[a-z]{2}[a-z0-9]{3}[0-9]{7}$`)

func FromTrack(r media.Record) Query {
	q := Query{Title: r.Title, Artist: r.Artist, Album: r.Album, Millis: r.Millis, ISRC: r.Tags.First("ISRC")}
	if q.Artist == "" && q.Title != "" && r.Path != "" {
		// Only trust the other half of a filename if the tagged title
		// independently identifies which half is the song.
		name := strings.TrimSuffix(filepath.Base(r.Path), filepath.Ext(r.Path))
		if parts := separators.Split(trackIndex.ReplaceAllString(name, ""), 2); len(parts) == 2 {
			switch {
			case sameText(q.Title, parts[1]):
				q.Artist, q.FromName = parts[0], true
			case sameText(q.Title, parts[0]):
				q.Artist, q.FromName = parts[1], true
			}
		}
	}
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
	if s == "" {
		return ""
	}
	s = norm.NFKC.String(s)
	var b strings.Builder
	for i, r := range s {
		keep := unicode.IsLetter(r) || unicode.IsNumber(r)
		lower := unicode.ToLower(r)
		if b.Cap() == 0 {
			if keep && lower == r {
				continue
			}
			b.Grow(min(len(s), 512))
			b.WriteString(s[:i])
		}
		if keep {
			b.WriteRune(lower)
		}
	}
	if b.Cap() == 0 {
		return s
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

func editionMask(text string) int {
	if text == "" {
		return 0
	}
	text = strings.ReplaceAll(text, "_", " ")
	var mask int
	for i, pattern := range variations {
		if pattern.MatchString(text) {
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
	for i, name := range editionNames {
		if mask&(1<<i) != 0 {
			labels = append(labels, name)
		}
	}
	return strings.Join(labels, " / ")
}

func variant(a, b string) bool {
	return a != b && editionMask(a) != editionMask(b)
}

// VersionConflict is shared with the album matcher.
func VersionConflict(a, b string) bool { return variant(a, b) }

// Normalized edit distance, in one working row. Limit input from third-party
// responses so a corrupt tag cannot cause quadratic work on megabytes of text.
func similarity(a, b string) int {
	return normalizedSimilarity(canonical(a), canonical(b))
}

func normalizedSimilarity(a, b string) int {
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
	// Rounding must not turn a changed character in a long title into an
	// exact identity. The equal-string case already returned above.
	return min(99, 100-d[len(y)]*100/max(len(x), len(y)))
}
func Compare(q, c Query) Evidence {
	return prepare(q).compare(c)
}

func (s scorer) compare(c Query) Evidence {
	q := s.q
	title := normalizedCandidate(q.Title, s.title, c.Title)
	artist := normalizedCandidate(q.Artist, s.artist, c.Artist)
	album := normalizedCandidate(q.Album, s.album, c.Album)
	e := Evidence{Duration: -1, Album: normalizedSimilarity(s.album, album)}
	guestMismatch := false
	if (title != s.title || artist != s.artist) && q.Artist != "" && c.Artist != "" && (hasCredit(q) || hasCredit(c)) {
		at, aa, ag := creditKey(q)
		bt, ba, bg := creditKey(c)
		guestMismatch = (ag || bg) && aa != ba
		if at != "" && aa != "" && at == bt && aa == ba {
			e.Title, e.Artist = 100, 100
		}
	}
	if e.Title != 100 {
		e.Title, e.Artist = normalizedSimilarity(s.title, title), normalizedSimilarity(s.artist, artist)
	}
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
	e.ExactISRC = s.isrc != "" && isrcPattern.MatchString(s.isrc) && s.isrc == canonical(c.ISRC)
	capAt := func(n int, reason string) {
		if e.Warning == "" || e.Total > n {
			e.Warning = reason
		}
		e.Total = min(e.Total, n)
	}
	limit := func(n int, hint string) {
		if e.Hint == "" || e.Total > n {
			e.Hint = hint
		}
		e.Total = min(e.Total, n)
	}
	strongRecording := e.Title == 100 && e.Artist == 100 && e.Duration >= 96
	if q.FromName {
		if strongRecording {
			limit(inferredLimit, "部分信息来自文件名")
		} else {
			capAt(inferredLimit, "文件名推断，录音信息不足")
		}
	}
	if e.Duration < 0 {
		if e.ExactISRC && e.Title == 100 && e.Artist == 100 && !q.FromName {
			limit(inferredLimit, "缺少时长，录音编号一致")
		} else {
			capAt(inferredLimit, "缺少时长")
		}
	}
	if e.Album >= 0 && (e.Album < 55 || e.Album != 100 && numberConflict(s.album, album)) {
		if strongRecording && !q.FromName {
			e.otherRelease = true
			limit(88, "专辑不同")
		} else {
			capAt(88, "专辑不同")
		}
	}
	if e.Artist < 0 {
		capAt(79, "缺少艺术家")
	} else if guestMismatch {
		capAt(72, "合作艺术家不同")
	} else if e.Artist < 85 || e.Artist != 100 && numberConflict(s.artist, artist) {
		capAt(78, "艺术家不一致")
	}
	if e.Title < 0 {
		capAt(45, "缺少曲名")
	} else if e.Title != 100 && numberConflict(s.title, title) {
		capAt(60, "曲名中的数字不同")
	} else if e.Title < 90 {
		if s.smallTitleDifference(e, title) {
			limit(e.Title, "曲名拼写略有差异")
		} else {
			capAt(79, "曲名差异较大")
		}
	}
	if e.Duration >= 0 && e.Duration < 85 {
		capAt(74, "时长相差超过 4 秒")
	}
	titleMask, albumMask := s.titleMask, s.albumMask
	if q.Title != c.Title {
		titleMask = editionMask(c.Title)
	}
	if q.Album != c.Album {
		albumMask = editionMask(c.Album)
	}
	e.Version = editionLabel(titleMask | albumMask)
	if s.titleMask != titleMask || (s.titleMask|s.albumMask) != (titleMask|albumMask) ||
		titleMask != 0 && e.Title != 100 || albumMask != 0 && s.albumMask != 0 && e.Album != 100 {
		kind := e.Version
		if kind == "" {
			kind = editionLabel(s.titleMask | s.albumMask)
		}
		capAt(60, "版本待核对 · "+kind)
	}
	if q.ISRC != "" && c.ISRC != "" && !e.ExactISRC {
		capAt(54, "ISRC 不同")
	}
	if e.ExactISRC && e.Warning == "" && e.Hint == "" {
		e.Total = 100
	}
	return e
}
func Rank(q Query, list []Candidate) {
	s := prepare(q)
	for i := range list {
		list[i].Score = s.compare(list[i].Query)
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
		if (a.Score.Album == 100) != (b.Score.Album == 100) {
			if a.Score.Album == 100 {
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
