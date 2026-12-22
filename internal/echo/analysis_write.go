package echo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"time"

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

func saveGPUI(ctx context.Context, tx *sql.Tx, id string, fi os.FileInfo, r analysis.Result, bpm, loud bool) error {
	if bpm {
		if err := writeOne(ctx, tx, "UPDATE tracks SET bpm=? WHERE id=? AND coalesce(bpm,0)<=0", r.BPM, id); err != nil {
			return err
		}
	}
	if !loud {
		return nil
	}
	l := r.Loudness
	hist, err := json.Marshal(map[string]any{"loudness": sparse(&l.Momentary), "range": sparse(&l.Short), "lra": l.Range})
	if err != nil {
		return err
	}
	if err = writeOne(ctx, tx, "INSERT INTO local_track_loudness(track_id,integrated_lufs,peak) VALUES(?,?,?)", id, l.Integrated, l.Peak); err != nil {
		return err
	}
	return writeOne(ctx, tx, "INSERT INTO local_track_loudness_cache(track_id,file_bytes,modified_seconds,modified_nanos,histogram) VALUES(?,?,?,?,?)", id, fi.Size(), fi.ModTime().Unix(), fi.ModTime().Nanosecond(), string(hist))
}

func saveCommunity(ctx context.Context, tx *sql.Tx, id string, r analysis.Result, bpm, loud bool) error {
	stamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if bpm {
		err := writeOne(ctx, tx, `UPDATE tracks SET bpm=?,bpm_confidence=?,beat_offset_ms=?,analysis_status='complete',
   analysis_version=5,analysis_error=NULL,analysis_updated_at=?,
   field_sources_json=json_set(coalesce(field_sources_json,'{}'),'$.bpm','audio_analysis','$.beatOffsetMs','audio_analysis','$.bpmAnalysisVersion','5'),
   updated_at=? WHERE id=? AND coalesce(bpm,0)<=0`, r.BPM, r.Confidence, r.OffsetMS, stamp, stamp, id)
		if err != nil {
			return err
		}
	}
	if !loud {
		return nil
	}
	l := r.Loudness
	hist, err := json.Marshal(&l.Momentary)
	if err != nil {
		return err
	}
	if err = writeOne(ctx, tx, `INSERT INTO replay_gain_measurements(track_id,integrated_lufs,peak,histogram_json,version,updated_at) VALUES(?,?,?,?,3,?)`, id, l.Integrated, l.Peak, string(hist), stamp); err != nil {
		return err
	}
	return writeOne(ctx, tx, `UPDATE tracks SET replay_gain_track_gain_db=?,replay_gain_track_peak=?,replay_gain_integrated_lufs=?,
  replay_gain_source='analysis',replay_gain_status='complete',replay_gain_version=3,replay_gain_error=NULL,
  replay_gain_updated_at=?,updated_at=? WHERE id=? AND replay_gain_integrated_lufs IS NULL`, -18-l.Integrated, l.Peak, l.Integrated, stamp, stamp, id)
}
