package uiapp

import (
	"context"
	"meikotag/internal/artwork"
	"meikotag/internal/media"
)

// No extra decoding for equal bytes. For a potentially mixed album only
// reread the first cover, with the same file stamp, and keep a tiny signature.
func coverComparator(ctx context.Context, r *collectionReport) func(int, []byte) (bool, bool) {
	cached := make(map[int]artwork.Signature)
	return func(first int, other []byte) (bool, bool) {
		if ctx.Err() != nil || first < 0 || first >= len(r.songs) {
			return false, false
		}
		sig, ok := cached[first]
		if !ok {
			t := r.songs[first]
			if st, err := media.FileStamp(t.Path); err != nil || st != t.Stamp {
				return false, false
			}
			data, err := media.ReadCover(t.Path)
			if err != nil || len(data) == 0 {
				return false, false
			}
			if st, err := media.FileStamp(t.Path); err != nil || st != t.Stamp {
				return false, false
			}
			thumb, err := artThumbnail(ctx, data)
			if err != nil {
				return false, false
			}
			sig = artwork.SignatureOf(thumb)
			if len(cached) >= 128 {
				clear(cached)
			}
			cached[first] = sig
		}
		thumb, err := artThumbnail(ctx, other)
		if err != nil {
			return false, false
		}
		return sig.Similar(artwork.SignatureOf(thumb)), true
	}
}
