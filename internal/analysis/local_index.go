package analysis

import (
	"cmp"
	"slices"
)

// Each posting represents a track, not every point in its fingerprint.
// A dense (often silent) bucket is capped, as is the final verification
// set. Reference-track searches bypass the index entirely.
type LocalIndex struct {
	postings map[uint32][]int
}

func (x *LocalIndex) CandidatesAndAdd(id int, words []uint32) []int {
	if x.postings == nil {
		x.postings = map[uint32][]int{}
	}
	type hit struct{ id, votes int }
	votes := map[int]int{}
	seen := map[uint32]bool{}
	for i, w := range words {
		// Two different 18-bit neighborhoods, one sample per time block
		// stored, all offsets probed to tolerate encoder delay.
		for _, h := range [2]uint32{w & 0x3ffff, 0x40000 | w>>14} {
			if seen[h] {
				continue
			}
			seen[h] = true
			for _, j := range x.postings[h] {
				if j != id {
					votes[j]++
				}
			}
		}
		if i >= 1023 {
			break
		}
	}
	for i := 0; i < len(words); i += max(2, (len(words)+19)/20) {
		w := words[i]
		for _, h := range [2]uint32{w & 0x3ffff, 0x40000 | w>>14} {
			b := x.postings[h]
			if len(b) < 24 && (len(b) == 0 || b[len(b)-1] != id) {
				x.postings[h] = append(b, id)
			}
		}
	}
	top := make([]hit, 0, min(len(votes), 24))
	for j, n := range votes {
		if n >= 2 {
			top = append(top, hit{j, n})
		}
	}
	slices.SortFunc(top, func(a, b hit) int { return cmp.Or(cmp.Compare(b.votes, a.votes), cmp.Compare(a.id, b.id)) })
	ids := make([]int, min(24, len(top)))
	for i := range ids {
		ids[i] = top[i].id
	}
	return ids
}
