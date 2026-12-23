package match

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"meikotag/internal/lazyregexp"
)

// Providers move featured performers between the title and the artist field.
// Only reconcile the credits if the complete ordered performer list agrees.
var guestCredit = lazyregexp.New(`(?i)^(.+?)(?:\s*[（(\[]|\s+)(?:feat(?:uring)?|ft)\.?\s+([^()（）\[\]]+?)[）)\]]?$`)

func creditKey(q Query) (title, artists string, explicit bool) {
	if !hasCredit(q) {
		return canonical(q.Title), canonical(q.Artist), false
	}
	title, artists = q.Title, q.Artist
	if parts := guestCredit.FindStringSubmatch(title); parts != nil {
		title, artists = parts[1], artists+" / "+parts[2]
		explicit = true
	}
	if parts := guestCredit.FindStringSubmatch(artists); parts != nil {
		artists = parts[1] + " / " + parts[2]
		explicit = true
	}
	return canonical(title), canonical(artists), explicit
}

func sameCredits(a, b Query) bool {
	if sameText(a.Title, b.Title) && sameText(a.Artist, b.Artist) {
		return true
	}
	if !hasCredit(a) && !hasCredit(b) {
		return false
	}
	at, aa, _ := creditKey(a)
	bt, ba, _ := creditKey(b)
	return at != "" && aa != "" && at == bt && aa == ba
}

func hasCredit(q Query) bool {
	return strings.ContainsAny(q.Title, "fF") || strings.ContainsAny(q.Artist, "fF")
}

// Track numbers, years and part numbers can be the only difference between
// two recordings with otherwise near-identical names.
func numberConflict(a, b string) bool {
	if a == b {
		return false
	}
	next := func(s string) (string, string) {
		i := strings.IndexFunc(s, unicode.IsDigit)
		if i < 0 {
			return "", ""
		}
		s = s[i:]
		j := strings.IndexFunc(s, func(r rune) bool { return !unicode.IsDigit(r) })
		if j < 0 {
			return s, ""
		}
		return s[:j], s[j:]
	}
	for {
		x, restA := next(a)
		y, restB := next(b)
		if x == "" || y == "" {
			return x != y
		}
		if strings.TrimLeft(x, "0") != strings.TrimLeft(y, "0") {
			return true
		}
		a, b = restA, restB
	}
}

// Prepare the local side once per query. Most results reuse one or more
// fields verbatim. Never store this per-track evidence in the provider cache.
type scorer struct {
	q                          Query
	title, artist, album, isrc string
	titleMask, albumMask       int
}

func prepare(q Query) scorer {
	return scorer{q: q, title: canonical(q.Title), artist: canonical(q.Artist), album: canonical(q.Album), isrc: canonical(q.ISRC), titleMask: editionMask(q.Title), albumMask: editionMask(q.Album)}
}

func normalizedCandidate(local, key, remote string) string {
	if local == remote {
		return key
	}
	return canonical(remote)
}

func (s scorer) smallTitleDifference(e Evidence, remote string) bool {
	if e.Title < 75 || e.Artist != 100 || e.Album != 100 || e.Duration < 96 {
		return false
	}
	// Below 90, a single edit can be identified from normalizedSimilarity
	// without computing a second distance matrix.
	n := max(utf8.RuneCountInString(s.title), utf8.RuneCountInString(remote))
	return n >= 4 && e.Title == 100-100/n
}
