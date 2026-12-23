package match

import (
	"fmt"
	"testing"
)

// Same-duration recordings returned by five catalogs. Each recording should
// appear once in the list while retaining all five choices for inspection.
func BenchmarkGroupCandidates(b *testing.B) {
	var list []Candidate
	for _, source := range []string{NetEase, LRCLib, MusicBrainz, ITunes, QQ} {
		for i := range 12 {
			q := Query{Title: fmt.Sprintf("海と風 第%d楽章", i+1), Artist: "Sky", Album: "Wave", Millis: 180000 + int64(i)*30}
			list = append(list, Candidate{Source: source, ID: fmt.Sprint(i + 1), Query: q})
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		g := Group(list)
		if len(g) != 12 || len(g[0]) != 5 {
			b.Fatal("wrong group size")
		}
	}
}
