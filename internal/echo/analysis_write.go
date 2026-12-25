package echo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"

	"meikotag/internal/analysis"
)

func writeOne(ctx context.Context, tx *sql.Tx, q string, args ...any) error {
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("曲目已变更，未写入")
	}
	return nil
}

func sparse(bins *[1001]uint32) [][2]uint32 {
	pairs := make([][2]uint32, 0)
	for i, count := range bins {
		if count > 0 {
			pairs = append(pairs, [2]uint32{uint32(i), count})
		}
	}
	return pairs
}

func encodeHistogram(l *analysis.Loudness) (string, error) {
	data, err := json.Marshal(struct {
		Loudness [][2]uint32 `json:"loudness"`
		LRA      float64     `json:"lra"`
		Range    [][2]uint32 `json:"range"`
	}{sparse(&l.Momentary), l.Range, sparse(&l.Short)})
	return string(data), err
}

func saveMeasurement(ctx context.Context, tx *sql.Tx, id string, fi os.FileInfo, r analysis.Result, histogram string, bpm, loud bool) error {
	if bpm {
		if err := writeOne(ctx, tx, "UPDATE tracks SET bpm=? WHERE id=? AND coalesce(bpm,0)<=0", r.BPM, id); err != nil {
			return err
		}
	}
	if !loud {
		return nil
	}
	l := r.Loudness
	if err := writeOne(ctx, tx, "INSERT INTO local_track_loudness(track_id,integrated_lufs,peak) VALUES(?,?,?)", id, l.Integrated, l.Peak); err != nil {
		return err
	}
	return writeOne(ctx, tx, "INSERT INTO local_track_loudness_cache(track_id,file_bytes,modified_seconds,modified_nanos,histogram) VALUES(?,?,?,?,?)", id, fi.Size(), fi.ModTime().Unix(), fi.ModTime().Nanosecond(), histogram)
}
