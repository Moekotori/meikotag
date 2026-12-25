package library

import (
	"iter"
	"slices"
	"sort"
)

// Order is an immutable snapshot of the track IDs in display order.
// Contiguous IDs need only a starting value and a direction. A large,
// dense selection in ID order uses a bitmap. Other orders use four bytes
// per result, promoting the vector to int64 for unusual SQLite rowids.
type Order struct {
	first, step int64
	size        int
	byID, desc  bool
	compact     []uint32
	wide        []int64
	members     *membership
}

func IDRange(first int64, count int, desc bool) Order {
	if count <= 0 {
		return Order{}
	}
	if desc {
		return Order{first: first + int64(count-1), step: -1, size: count}
	}
	return Order{first: first, step: 1, size: count}
}

// IDs takes ownership of an existing list, e.g. a sorted list of drafts.
func IDs(ids []int64) Order {
	return Order{size: len(ids), wide: ids}
}

func (o Order) Len() int { return o.size }

// Indexed reports whether repeated membership checks avoid a linear scan.
func (o Order) Indexed() bool { return o.step != 0 || o.members != nil || o.byID }

func (o Order) At(i int) int64 {
	if uint(i) >= uint(o.size) {
		panic("track index out of bounds")
	}
	if o.step != 0 {
		return o.first + int64(i)*o.step
	}
	if o.members != nil {
		if o.desc {
			i = o.size - 1 - i
		}
		return o.members.at(i)
	}
	if o.wide != nil {
		return o.wide[i]
	}
	return int64(o.compact[i])
}

func (o Order) Index(id int64) int {
	if o.step != 0 {
		idx := (id - o.first) * o.step
		if uint64(idx) < uint64(o.size) {
			return int(idx)
		}
		return -1
	}
	if o.members != nil {
		i := o.members.index(id)
		if o.desc && i >= 0 {
			return o.size - 1 - i
		}
		return i
	}
	if o.byID {
		i := sort.Search(o.size, func(i int) bool {
			if o.desc {
				return o.At(i) <= id
			}
			return o.At(i) >= id
		})
		if i < o.size && o.At(i) == id {
			return i
		}
		return -1
	}
	if o.wide != nil {
		return slices.Index(o.wide, id)
	}
	if id != int64(uint32(id)) {
		return -1
	}
	return slices.Index(o.compact, uint32(id))
}

// Range iterates a slice of the display order without allocating an ID slice.
func (o Order) Range(lo, hi int) iter.Seq[int64] {
	if lo < 0 || hi > o.size || hi < lo {
		panic("track range out of bounds")
	}
	return func(yield func(int64) bool) {
		if o.members != nil {
			if o.desc {
				o.members.visit(o.size-hi, o.size-lo, true, yield)
			} else {
				o.members.visit(lo, hi, false, yield)
			}
			return
		}
		for i := lo; i < hi; i++ {
			if !yield(o.At(i)) {
				return
			}
		}
	}
}

// Copy returns an independent slice for a page or an explicit batch job.
func (o Order) Copy(lo, hi int) []int64 {
	ids := o.Range(lo, hi)
	if o.wide != nil {
		return slices.Clone(o.wide[lo:hi])
	}
	if o.members != nil {
		return slices.AppendSeq(make([]int64, 0, hi-lo), ids)
	}
	out := make([]int64, hi-lo)
	for i := range out {
		out[i] = o.At(i + lo)
	}
	return out
}

func (o Order) All() []int64 { return o.Copy(0, o.size) }

func (o *Order) add(id int64) {
	if o.wide == nil && id != int64(uint32(id)) {
		o.wide = make([]int64, o.size, max(o.size+1, cap(o.compact)))
		for i, v := range o.compact {
			o.wide[i] = int64(v)
		}
		o.compact = nil
	}
	if o.wide != nil {
		o.wide = append(o.wide, id)
	} else {
		o.compact = append(o.compact, uint32(id))
	}
	o.size++
}
