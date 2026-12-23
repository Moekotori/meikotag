// Package analysis measures local audio without opening an output device.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

type Result struct {
	BPM, Confidence, OffsetMS float64
	Loudness                  *Loudness
}

func Decoder() (string, error) {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	candidates := []string{os.Getenv("ECHO_GPUI_FFMPEG"), filepath.Join(os.Getenv("ECHO_GPUI_SCAN_RUNTIME"), "tools", name), filepath.Join(dir, "echo-scan-runtime", "tools", name), filepath.Join(dir, name)}
	for _, p := range candidates {
		if filepath.IsAbs(p) {
			if fi, e := os.Stat(p); e == nil && fi.Mode().IsRegular() {
				return p, nil
			}
		}
	}
	if p := steamDecoder(); p != "" {
		return p, nil
	}
	if p, e := exec.LookPath(name); e == nil && filepath.IsAbs(p) {
		return p, nil
	}
	return "", errors.New("分析需要 FFmpeg，请将它放在 MeikoTag 同目录，或将 ECHO_GPUI_FFMPEG 指向 ECHO 的 ffmpeg.exe")
}

// Measure runs the full-resolution EBU meter before downmixing. When both
// results are needed we drain the pipe to EOF but retain only 90s of onsets.
func Measure(ctx context.Context, decoder, path string, bpm, loud bool) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-xerror", "-threads", "1", "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:a:0", "-map_metadata", "-1", "-vn", "-sn", "-dn", "-filter_threads", "1"}
	if loud {
		args = append(args, "-af", "ebur128=peak=true")
	} else {
		args = append(args, "-t", "90", "-loglevel", "error")
	}
	if bpm {
		args = append(args, "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	} else {
		args = append(args, "-f", "null", "-")
	}
	cmd := exec.CommandContext(ctx, decoder, args...)
	configure(cmd)
	var meter meterLog
	var beats pulse
	if loud {
		cmd.Stderr = &meter
	}
	if bpm {
		cmd.Stdout = &beats
	}
	err := cmd.Run()
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		return Result{}, fmt.Errorf("FFmpeg 解码失败 · %w", err)
	}
	var r Result
	if loud {
		r.Loudness = meter.result()
	}
	if bpm {
		r.BPM, r.Confidence, r.OffsetMS = beats.estimate()
	}
	if loud && !meter.summary && r.BPM == 0 {
		return Result{}, errors.New("FFmpeg 未返回响度摘要")
	}
	return r, nil
}
