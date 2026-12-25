package analysis

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/bits"
	"os/exec"
	"time"

	"meikotag/internal/decoderpath"
)

// LocalFingerprint returns uncompressed Chromaprint words (algorithm 1).
// They never enter the AcoustID request or contain encoded audio.
func LocalFingerprint(ctx context.Context, path string) ([]uint32, error) {
	if e := localInput(path); e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	fpcalc := decoderpath.FPCalc()
	var cmd *exec.Cmd
	if fpcalc != "" {
		cmd = exec.CommandContext(ctx, fpcalc, "-json", "-raw", "-algorithm", "2", "-length", "120", path)
	} else {
		exe, e := Decoder()
		if e != nil {
			return nil, errors.New("离线比对需要 fpcalc 或支持 Chromaprint 的 FFmpeg")
		}
		cmd = exec.CommandContext(ctx, exe, "-hide_banner", "-nostdin", "-loglevel", "error", "-xerror", "-threads", "1", "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-t", "120", "-ac", "2", "-f", "chromaprint", "-algorithm", "1", "-fp_format", "raw", "pipe:1")
	}
	configure(cmd)
	var raw fingerprintOutput
	cmd.Stdout = &raw
	err := cmd.Run()
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if err != nil {
		return nil, errors.New("未能提取指纹，请检查音频和本地 Chromaprint 支持")
	}
	var words []uint32
	if fpcalc != "" {
		var data struct{ Fingerprint []int64 }
		if json.Unmarshal(raw.Bytes(), &data) != nil || len(data.Fingerprint) > 1024 {
			return nil, errors.New("fpcalc 原始指纹无效")
		}
		for _, w := range data.Fingerprint {
			if w < -1<<31 || w > 1<<32-1 {
				return nil, errors.New("指纹超出范围")
			}
			words = append(words, uint32(w))
		}
	} else {
		b := raw.Bytes()
		if len(b)%4 != 0 || len(b) > 4096 {
			return nil, errors.New("FFmpeg 原始指纹无效")
		}
		words = make([]uint32, len(b)/4)
		for i := range words {
			words[i] = binary.NativeEndian.Uint32(b[i*4:])
		}
	}
	if !UsableFingerprint(words) {
		return nil, errors.New("音频太短或变化不足，无法可靠比对")
	}
	return words, nil
}

func UsableFingerprint(v []uint32) bool {
	if len(v) < 36 || len(v) > 1024 {
		return false
	}
	changed, total := 0, 0
	for i, w := range v[1:] {
		d := bits.OnesCount32(w ^ v[i])
		if d > 0 {
			changed++
		}
		total += d
	}
	return changed*4 >= len(v) && total >= len(v)
}

// FingerprintSimilarity aligns small lead-in differences before measuring
// Hamming distance. Require a substantial shared interval and use a coarse
// pass to keep unrelated comparisons inexpensive.
func FingerprintSimilarity(a, b []uint32) float64 {
	n := min(len(a), len(b))
	if n < 36 {
		return 0
	}
	limit := min(64, n/4)
	best := 1.
	for delta := -limit; delta <= limit; delta++ {
		x, y := a[max(0, delta):], b[max(0, -delta):]
		l := min(len(x), len(y))
		h := 0
		for i := 0; i < l; i += 9 {
			h += bits.OnesCount32(x[i] ^ y[i])
		}
		if h > 10*((l+8)/9) {
			continue
		}
		h = 0
		for i, v := range x[:l] {
			h += bits.OnesCount32(v ^ y[i])
		}
		best = min(best, float64(h)/float64(l*32))
	}
	return 1 - best
}
