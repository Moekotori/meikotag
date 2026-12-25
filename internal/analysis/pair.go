package analysis

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// MeasurePair shares startup and keeps samples and filter state separate. The caller must
// discard both results on error and may retry the tracks independently.
func MeasurePair(ctx context.Context, decoder string, paths [2]string, bpm, loud bool) ([2]Result, error) {
	var results [2]Result
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-xerror", "-filter_threads", "1"}
	for _, path := range paths {
		args = append(args, "-threads", "1", "-protocol_whitelist", "file,pipe", "-i", path)
	}
	args = append(args, "-map", "0:a:0", "-map", "1:a:0", "-map_metadata", "-1", "-vn", "-sn", "-dn", "-threads", "1")
	if loud {
		// Peak logging writes each frame in several fragments. Named
		// metadata filters emit complete, attributable values instead.
		filter := func(id string) string {
			// Select after the meter so it sees the whole song. The null
			// muxer only needs the first frame. Allow a resampling tail
			// after 90 s and skip all subsequent downmixing and output.
			output := ",aselect=not(n)"
			if bpm {
				output = `,asetpts=N/SR/TB,aselect=lt(t\,91)`
			}
			return "ebur128@" + id + "=peak=true:metadata=1:framelog=verbose," +
				"ametadata@" + id + "=print:key=lavfi.r128.M,ametadata@" + id + "=print:key=lavfi.r128.S" + output
		}
		args = append(args, "-filter:a:0", filter("mt0"), "-filter:a:1", filter("mt1"))
	} else {
		args = append(args, "-t", "90", "-loglevel", "error")
	}
	if bpm {
		args = append(args, "-c:a", "pcm_s16le", "-ac", "1", "-ar", "8000", "-max_interleave_delta", "100000", "-f", "avi", "pipe:1")
	} else {
		args = append(args, "-f", "null", "-")
	}
	cmd := exec.CommandContext(ctx, decoder, args...)
	configure(cmd)
	var meter pairMeter
	if loud {
		cmd.Stderr = &meter
	}
	var beats [2]pulse
	if bpm {
		out, err := cmd.StdoutPipe()
		if err != nil {
			return results, err
		}
		if err = cmd.Start(); err != nil {
			return results, err
		}
		if err = readPairPCM(out, &beats); err != nil {
			cancel()
			out.Close()
			cmd.Wait()
			return results, err
		}
		if err = cmd.Wait(); err != nil {
			return results, err
		}
	} else if err := cmd.Run(); err != nil {
		return results, err
	}
	if ctx.Err() != nil {
		return results, ctx.Err()
	}
	if loud && !meter.complete() {
		return results, errors.New("FFmpeg 未返回两组独立的响度摘要")
	}
	for i := range results {
		r := &results[i]
		if loud {
			r.Loudness = meter.meters[i].result()
		}
		if bpm {
			r.BPM, r.Confidence, r.OffsetMS = beats[i].estimate()
		}
	}
	return results, nil
}
