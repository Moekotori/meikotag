package lyrics

import (
	"slices"
	"strings"
)

// PreviewCues keeps word clocks without binding editable source objects or
// retaining an undo snapshot. A separate timing track must match the text.
func PreviewCues(raw, words string) []Cue {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	rows, _, err := readRows(raw)
	if err != nil {
		// The line reader also handles documents outside the editor's limits.
		for _, l := range Parse(raw) {
			rows = append(rows, Cue{Start: l.Start, End: l.End, Text: l.Text})
		}
		return rows
	}
	if words != "" && words != raw && len(rows) > 0 && !slices.ContainsFunc(rows, func(c Cue) bool { return len(c.Words) > 0 }) {
		s := Sheet{Cues: rows, headers: map[string][]string{}}
		byIndex := !slices.ContainsFunc(rows, func(c Cue) bool { return c.Start >= 0 })
		if s.Attach(Word, words, byIndex) == nil {
			return s.Cues
		}
	}
	return rows
}
