package library

import (
	"context"
	"errors"
	"slices"
)

// IndexedIDs takes ownership of a filter result. Keep membership tests
// logarithmic even for sparse rowids. Dense results use a rank bitmap.
func IndexedIDs(ids []int64) Order {
	if len(ids) == 0 {
		return Order{}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	lo, hi := ids[0], ids[len(ids)-1]
	if hi-lo == int64(len(ids)-1) {
		return IDRange(lo, len(ids), false)
	}
	if fitsMembership(lo, hi, len(ids)) {
		m := newMembership(lo, hi)
		for _, id := range ids {
			m.mark(id)
		}
		return Order{members: m, size: m.finish(), byID: true}
	}
	o := Order{byID: true, compact: make([]uint32, 0, len(ids))}
	for _, id := range ids {
		o.add(id)
	}
	return o
}

// Restrict preserves the original ranking while applying a second selection.
func (o Order) Restrict(ctx context.Context, allowed Order) (Order, error) {
	if err := ctx.Err(); err != nil {
		return Order{}, err
	}
	if allowed.Len() == 0 || o.Len() == 0 {
		return Order{}, nil
	}
	if o.step == 1 && allowed.byID && !allowed.desc && allowed.At(0) >= o.first && allowed.At(allowed.Len()-1) < o.first+int64(o.Len()) {
		return allowed, nil
	}
	out := Order{compact: make([]uint32, 0, min(allowed.Len(), o.Len())), byID: o.byID || o.step != 0, desc: o.desc || o.step < 0}
	for i := 0; i < o.Len(); i++ {
		if i%1024 == 0 && ctx.Err() != nil {
			return Order{}, ctx.Err()
		}
		if id := o.At(i); allowed.Index(id) >= 0 {
			out.add(id)
		}
	}
	return out, nil
}

// A report may be replaced between opening the dialog and requesting the
// selection. Read both the run identifier and all matching IDs together.
func (s *Store) ReportSelection(ctx context.Context, started int64, state int) (Order, error) {
	where, args := reportFilter(state)
	if where == "" {
		return Order{}, errors.New("无效的报告分组")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT track_id FROM job_items"+where+" AND track_id IS NOT NULL AND (SELECT started FROM last_job WHERE single=1)=? ORDER BY track_id", append(args, started)...)
	if err != nil {
		return Order{}, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return Order{}, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return Order{}, err
	}
	if len(ids) == 0 {
		return Order{}, errors.New("报告已更新或曲目已移出曲库，请重新打开报告")
	}
	return IndexedIDs(ids), nil
}
