package match

import "fmt"

// The same inclusive minimum is used by the UI, saved jobs and every source.
// Older or invalid configurations must not silently opt into a low threshold.
const DefaultThreshold = 96

const inferredLimit = 89

func Threshold(value int) int {
	if value < 1 || value > 100 {
		return DefaultThreshold
	}
	return value
}

// Only skip an unattended lookup when no remote result can pass compare.
// Manual searches still run so the user can correct the query and choose.
func (q Query) ReviewBeforeSearch(minimum int) string {
	if q.IDs.recordingAmbiguous {
		return "已有录音标识冲突，请先核对扩展标签"
	}
	if canonical(q.Title) == "" {
		return "缺少曲名"
	}
	if canonical(q.Artist) == "" {
		return "缺少艺术家"
	}
	if q.Millis <= 0 {
		if q.FromName || !isrcPattern.MatchString(canonical(q.ISRC)) || Threshold(minimum) > inferredLimit {
			return "缺少可核对的时长"
		}
	}
	if q.FromName && Threshold(minimum) > inferredLimit {
		return fmt.Sprintf("文件名推断最高 %d%%，低于设定的 %d%%", inferredLimit, Threshold(minimum))
	}
	return ""
}

// A score cannot make a conflicting recording safe. A different release
// may supply lyrics for a verified recording, never its metadata or art.
func (e Evidence) Conflict(lyricsOnly bool) string {
	if e.Warning != "" {
		return e.Warning
	}
	if !lyricsOnly && e.releaseIssue != "" {
		return e.releaseIssue
	}
	if e.unverifiedRelease && !lyricsOnly {
		return "无法核对已有发行或曲目标识，请手选"
	}
	if e.otherRelease && !lyricsOnly {
		return "专辑不同"
	}
	return ""
}

// Accepts is the allocation-free check for candidate lists and fallbacks.
func (e Evidence) Accepts(minimum int, lyricsOnly bool) bool {
	return e.Total >= Threshold(minimum) && e.Conflict(lyricsOnly) == ""
}

// ReviewReason reports a recording or release conflict first. Lowering the
// score threshold cannot resolve it.
func (e Evidence) ReviewReason(minimum int, lyricsOnly bool) string {
	if reason := e.Conflict(lyricsOnly); reason != "" {
		return reason
	}
	if minimum = Threshold(minimum); e.Total < minimum {
		return fmt.Sprintf("匹配度 %d%%，低于设定的 %d%%", e.Total, minimum)
	}
	return ""
}

// Identical pressings returned by multiple catalogs do not block automation.
// A close but genuinely different result does, even above the user's threshold.
func Automatic(list []Candidate, threshold int, lyricsOnly bool) (Candidate, string) {
	if len(list) == 0 {
		return Candidate{}, "没有候选"
	}
	a := list[0]
	if reason := a.Score.ReviewReason(threshold, lyricsOnly); reason != "" {
		return Candidate{}, reason
	}
	// A lead result without an ISRC must not hide two different ISRCs
	// among its close competitors. Check the full duration spread, too.
	isrc := a.ISRC
	ids := a.Edition()
	pins := a.Score.confirmed
	if lyricsOnly {
		pins &= recordingField
	}
	shortest, longest := a.Millis, a.Millis
	for _, b := range list[1:] {
		if a.Score.Total-b.Score.Total >= 4 {
			break
		}
		if pins&b.Score.rejected != 0 {
			continue
		}
		shortest, longest = min(shortest, b.Millis), max(longest, b.Millis)
		if longest-shortest > 2500 || !ids.include(b.Edition(), lyricsOnly) || !samePressing(a, b, lyricsOnly) ||
			isrc != "" && b.ISRC != "" && !sameText(isrc, b.ISRC) {
			return Candidate{}, "多个相近版本"
		}
		if isrc == "" {
			isrc = b.ISRC
		}
	}
	return a, ""
}

func samePressing(a, b Candidate, lyricsOnly bool) bool {
	if !lyricsOnly && b.Score.releaseIssue != "" {
		return false
	}
	if a.Score.Version != b.Score.Version {
		return false
	}
	if !lyricsOnly && !sameText(a.Album, b.Album) {
		// A provider omitting the album is not evidence against a known,
		// exact local release. Two named releases still require a decision.
		if b.Album != "" || a.Score.Album != 100 {
			return false
		}
	}
	return sameCredits(a.Query, b.Query)
}

func sameText(a, b string) bool {
	return a == b || canonical(a) == canonical(b)
}
