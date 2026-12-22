package library

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// A bounded ordered subquery lets SQLite pass one string across the
// driver boundary instead of allocating a boxed integer per result.
const maxPackedIDs = 65536

func readSorted(ctx context.Context, tx *sql.Tx, query string, args []any, capacity int) (Order, error) {
	var ids sql.NullString
	err := tx.QueryRowContext(ctx, "SELECT group_concat(id) FROM ("+query+")", args...).Scan(&ids)
	if err != nil || !ids.Valid {
		return Order{}, err
	}
	o := Order{compact: make([]uint32, 0, capacity)}
	for value := range strings.SplitSeq(ids.String, ",") {
		if o.size%1024 == 0 && ctx.Err() != nil {
			return Order{}, ctx.Err()
		}
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || o.size >= maxPackedIDs {
			return Order{}, fmt.Errorf("曲库索引与统计不一致")
		}
		o.add(id)
	}
	return o, ctx.Err()
}

// FTS has no cheap hit count. Fetch ordered, bounded batches in one
// snapshot. A narrow search only allocates for actual hits. Once a bitmap
// is cheaper than growing the vector, mark subsequent hits directly.
func readMatches(ctx context.Context, tx *sql.Tx, source, col string, args []any, lo, hi int64, desc bool) (Order, error) {
	const chunk = 8192
	query := "SELECT group_concat(hit) FROM (SELECT " + col + " AS hit FROM " + source + " AND " + col + ">=? ORDER BY " + col + " LIMIT " + strconv.Itoa(chunk) + ")"
	promoteAt := max(membershipMin, int((hi-lo)/16)+1)
	o := Order{byID: true, desc: desc}
	next := lo
	for {
		var batch sql.NullString
		if err := tx.QueryRowContext(ctx, query, append(args, next)...).Scan(&batch); err != nil {
			return Order{}, err
		}
		if !batch.Valid {
			break
		}
		n := 1 + strings.Count(batch.String, ",")
		if o.members == nil {
			if o.size+n >= promoteAt {
				m := newMembership(lo, hi)
				for i := range o.size {
					m.mark(o.At(i))
				}
				o.members, o.compact, o.wide = m, nil, nil
			} else if o.wide != nil {
				o.wide = slices.Grow(o.wide, n)
			} else {
				o.compact = slices.Grow(o.compact, n)
			}
		}
		for field := range strings.SplitSeq(batch.String, ",") {
			id, err := strconv.ParseInt(field, 10, 64)
			if err != nil || id < next || id > hi {
				return Order{}, fmt.Errorf("曲库索引范围异常")
			}
			if o.members != nil {
				o.members.mark(id)
				o.size++
			} else {
				o.add(id)
			}
			next = id + 1
		}
		if n < chunk || next <= 0 || next > hi {
			break
		}
	}
	if m := o.members; m != nil {
		if m.finish() != o.size {
			return Order{}, fmt.Errorf("曲库索引与统计不一致")
		}
	} else if desc {
		slices.Reverse(o.compact)
		slices.Reverse(o.wide)
	}
	return o, ctx.Err()
}
