package uiapp

import (
	"iter"
	"maps"
	"math/bits"
	"slices"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
)

// Selection follows stable SQLite IDs across incremental list refreshes.
// A range spanning a million contiguous tracks takes 245 small blocks and
// invalidates visible checkboxes only once. Ctrl+A does not allocate blocks.
type selectionBlock [64]uint64

type selection struct {
	blocks map[int64]*selectionBlock
	count  *ui.Signal[int]
}

func newSelection() *selection {
	return &selection{blocks: make(map[int64]*selectionBlock), count: ui.NewSignal(0)}
}
func (c *selection) Len() int     { return c.count.Get() }
func (c *selection) PeekLen() int { return c.count.Peek() }
func (c *selection) Clear() {
	clear(c.blocks)
	c.count.Set(0)
}
func (c *selection) PeekHas(id int64) bool {
	b := c.blocks[id>>12]
	return b != nil && b[(id>>6)&63]&(uint64(1)<<(id&63)) != 0
}
func (c *selection) Has(id int64) bool {
	c.count.Get()
	return c.PeekHas(id)
}
func (c *selection) Toggle(id int64) { c.setRange([]int64{id}, !c.PeekHas(id)) }
func (c *selection) setRange(ids []int64, on bool) {
	c.setInterval(library.IDs(ids), 0, len(ids), on)
}
func (c *selection) setInterval(ids library.Order, lo, hi int, on bool) {
	n := c.count.Peek()
	var b *selectionBlock
	var last int64
	first := true
	for id := range ids.Range(lo, hi) {
		page := id >> 12
		if first || page != last {
			first = false
			last = page
			b = c.blocks[page]
			if b == nil && on {
				b = &selectionBlock{}
				c.blocks[page] = b
			}
		}
		if b == nil {
			continue
		}
		slot, mask := (id>>6)&63, uint64(1)<<(id&63)
		if (b[slot]&mask != 0) != on {
			b[slot] ^= mask
			if on {
				n++
			} else {
				n--
			}
		}
	}
	c.count.Set(n)
}
func (c *selection) keys(yield func(int64) bool) {
	for _, page := range slices.Sorted(maps.Keys(c.blocks)) {
		block := c.blocks[page]
		for i, v := range block {
			for v != 0 {
				if !yield((page << 12) + int64(i*64+bits.TrailingZeros64(v))) {
					return
				}
				v &= v - 1
			}
		}
	}
}
func (c *selection) PeekKeys() []int64 {
	return slices.AppendSeq(make([]int64, 0, c.PeekLen()), c.keys)
}

// Only immutable data may cross from MyGo into the I/O workers. Keep
// Ctrl+A as a lazy range and freeze sparse exceptions as small bitmaps.
type trackSet struct {
	n   int
	ids iter.Seq[int64]
}

func sliceSet(ids []int64) trackSet  { return trackSet{len(ids), slices.Values(ids)} }
func (a *App) selectedSet() trackSet { return a.selectionSnapshot(false) }
func (a *App) selectionSnapshot(inDisplayOrder bool) trackSet {
	order, all := a.ids.Peek(), a.selectAll.Peek()
	n := a.checked.PeekLen()
	if n == 0 {
		if all {
			return trackSet{order.Len(), order.Range(0, order.Len())}
		}
		if !a.multi.Peek() && a.active.Peek() != 0 {
			return sliceSet([]int64{a.active.Peek()})
		}
		return sliceSet(nil)
	}
	frozen := selection{blocks: make(map[int64]*selectionBlock, len(a.checked.blocks))}
	for page, b := range a.checked.blocks {
		v := *b
		frozen.blocks[page] = &v
	}
	if !all && (!inDisplayOrder || n == 1) {
		return trackSet{n, frozen.keys}
	}
	if !all {
		return trackSet{n, func(yield func(int64) bool) {
			remaining := n
			for id := range order.Range(0, order.Len()) {
				if frozen.PeekHas(id) {
					remaining--
					if !yield(id) || remaining == 0 {
						return
					}
				}
			}
		}}
	}
	return trackSet{max(0, order.Len()-n), func(yield func(int64) bool) {
		for id := range order.Range(0, order.Len()) {
			if !frozen.PeekHas(id) && !yield(id) {
				return
			}
		}
	}}
}
func (a *App) currentSet() trackSet {
	o := a.ids.Peek()
	return trackSet{o.Len(), o.Range(0, o.Len())}
}
func (c *selection) recordID(id int64) {
	page := id >> 12
	b := c.blocks[page]
	if b == nil {
		b = &selectionBlock{}
		c.blocks[page] = b
	}
	b[(id>>6)&63] |= uint64(1) << (id & 63)
}
