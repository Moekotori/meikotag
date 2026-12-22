package lyrics

import (
	"slices"
	"strings"
)

// LineStarts returns sorted, distinct seek points. Common LRC timestamps
// can be read without building the text of every line. Subtitles, karaoke
// formats and uncommon layouts share the regular parser.
func LineStarts(text string) []int64 {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	kind := Detect(text)
	switch kind {
	case "纯文本", "空白":
		return nil
	case "LRC":
		if v, ok := lrcStarts(text); ok {
			slices.Sort(v)
			return slices.Compact(v)
		}
	}
	var times []int64
	for _, line := range parseDetected(text, kind) {
		if line.Start >= 0 {
			times = append(times, line.Start)
		}
	}
	slices.Sort(times)
	return slices.Compact(times)
}

// Common LRC has one or more [mm:ss.xx] or [mm:ss.xxx] prefixes per line.
// Check the exact layout before taking this path. Anything ambiguous is
// left to the full parser, including timestamps inside the text.
func lrcStarts(text string) ([]int64, bool) {
	var offset int64
	if m := lineOffset.FindStringSubmatch(text); m != nil {
		offset = number(m[1])
	}
	times := make([]int64, 0, min(512, strings.Count(text, "\n")+1))
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || lrcMeta.MatchString(line) {
			continue
		}
		for strings.HasPrefix(line, "[") {
			token, rest, ok := strings.Cut(line[1:], "]")
			if !ok || (len(token) != 8 && len(token) != 9) || token[2] != ':' || token[5] != '.' || token[3] > '5' {
				return nil, false
			}
			for i := range len(token) {
				if i != 2 && i != 5 && (token[i] < '0' || token[i] > '9') {
					return nil, false
				}
			}
			ms := stampParts(token[:2], token[3:5], token[6:])
			times = append(times, max(0, ms-offset))
			line = rest
		}
		if strings.ContainsAny(line, "[<") {
			return nil, false
		}
	}
	return times, true
}
