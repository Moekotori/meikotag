package library

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"math/bits"
	"sort"
	"strconv"
	"strings"
)

// For a large result in ID order, store one bit per possible ID. rank[w]
// counts the set bits before word w, giving constant-time reverse lookup.
// Sparse ID spaces and arbitrary sorts keep using the compact ID vector.
type membership struct {
	base  int64
	words []uint64
	rank  []uint32
}

const membershipMin = 4096

func fitsMembership(lo, hi int64, n int) bool {
	return n >= membershipMin && int64(n) <= math.MaxUint32 && lo >= 0 && hi >= lo && (hi-lo)/16 < int64(n)
}

func newMembership(lo, hi int64) *membership {
	return &membership{base: lo, words: make([]uint64, (hi-lo)/64+1)}
}

func (m *membership) mark(id int64) {
	d := id - m.base
	m.words[d>>6] |= uint64(1) << (d & 63)
}

func (m *membership) finish() int {
	m.rank = make([]uint32, len(m.words)+1)
	for w, v := range m.words {
		m.rank[w+1] = m.rank[w] + uint32(bits.OnesCount64(v))
	}
	return int(m.rank[len(m.words)])
}

func (m *membership) index(id int64) int {
	d := uint64(id) - uint64(m.base)
	w, bit := d>>6, uint64(1)<<(d&63)
	if w >= uint64(len(m.words)) || m.words[w]&bit == 0 {
		return -1
	}
	return int(m.rank[w]) + bits.OnesCount64(m.words[w]&(bit-1))
}

// seek returns a word index and the suffix beginning at the ith set bit.
func (m *membership) seek(i int) (int, uint64) {
	w := sort.Search(len(m.words), func(w int) bool { return int(m.rank[w+1]) > i })
	v := m.words[w]
	for n := i - int(m.rank[w]); n > 0; n-- {
		v &= v - 1
	}
	return w, v
}

func (m *membership) at(i int) int64 {
	w, v := m.seek(i)
	return m.base + int64(w*64+bits.TrailingZeros64(v))
}

// Visit a whole page, selection or batch with one binary search.
func (m *membership) visit(lo, hi int, desc bool, yield func(int64) bool) {
	if lo == hi {
		return
	}
	if desc {
		w, suffix := m.seek(hi - 1)
		v := m.words[w] & (uint64(2)<<bits.TrailingZeros64(suffix) - 1)
		for i := hi; i > lo; i-- {
			for v == 0 {
				w--
				v = m.words[w]
			}
			b := bits.Len64(v) - 1
			if !yield(m.base + int64(w*64+b)) {
				return
			}
			v &^= uint64(1) << b
		}
		return
	}
	w, v := m.seek(lo)
	for i := lo; i < hi; i++ {
		for v == 0 {
			w++
			v = m.words[w]
		}
		if !yield(m.base + int64(w*64+bits.TrailingZeros64(v))) {
			return
		}
		v &= v - 1
	}
}

// readMembership uses keyset paging on the rowid or (batch,track_id)
// index. A bounded group_concat crosses the driver boundary once per page,
// without building an unbounded SQLite string or boxing every row in Go.
// The filtering, counts and keyset reads use one consistent read transaction.
func readMembership(ctx context.Context, tx *sql.Tx, query, col string, lo, hi int64, count int, desc bool) (Order, error) {
	const chunk = 8192
	stmt, err := tx.PrepareContext(ctx, "SELECT group_concat("+col+") FROM ("+query+col+">=? ORDER BY "+col+" LIMIT "+strconv.Itoa(chunk)+")")
	if err != nil {
		return Order{}, err
	}
	defer stmt.Close()
	m := newMembership(lo, hi)
	next := lo
	for processed := 0; processed < count; {
		var batch sql.NullString
		if err := stmt.QueryRowContext(ctx, next).Scan(&batch); err != nil {
			return Order{}, err
		}
		if !batch.Valid {
			return Order{}, fmt.Errorf("曲库索引与统计不一致")
		}
		for field := range strings.SplitSeq(batch.String, ",") {
			id, err := strconv.ParseInt(field, 10, 64)
			if err != nil || id < next || id > hi {
				return Order{}, fmt.Errorf("曲库索引范围异常")
			}
			m.mark(id)
			processed++
			next = id + 1
		}
		if next <= 0 || next > hi {
			break
		}
	}
	if m.finish() != count {
		return Order{}, fmt.Errorf("曲库索引与统计不一致")
	}
	return Order{members: m, size: count, byID: true, desc: desc}, nil
}
