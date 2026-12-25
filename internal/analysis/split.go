package analysis

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// RenderSplit decodes the selected file once. Short relative output names
// keep command lines bounded even for a 99-track CD. No metadata or file
// references from the CUE sheet reach FFmpeg.
func RenderSplit(ctx context.Context, decoder, source, stage string, starts []int64, names []string, bits int) error {
	if e := localInput(source); e != nil {
		return e
	}
	if len(starts) == 0 || len(starts) > 100 || len(starts) != len(names) || bits > 24 {
		return errors.New("分轨需要 1 至 100 段、至多 24 位音频")
	}
	var graph strings.Builder
	fmt.Fprintf(&graph, "[0:a:0]asplit=%d", len(starts))
	for i := range starts {
		fmt.Fprintf(&graph, "[p%d]", i)
	}
	for i, at := range starts {
		if at < 0 || i > 0 && at <= starts[i-1] || !filepath.IsLocal(names[i]) || filepath.Base(names[i]) != names[i] || names[i] != fmt.Sprintf("%03d.flac", i) {
			return errors.New("分轨输出或起点无效")
		}
		fmt.Fprintf(&graph, ";[p%d]atrim=start_sample=%d", i, at)
		if i+1 < len(starts) {
			fmt.Fprintf(&graph, ":end_sample=%d", starts[i+1])
		}
		fmt.Fprintf(&graph, ",asetpts=PTS-STARTPTS[o%d]", i)
	}
	args := []string{"-hide_banner", "-nostdin", "-n", "-loglevel", "error", "-xerror", "-threads", "1", "-protocol_whitelist", "file,pipe", "-i", source, "-filter_complex_threads", "1", "-filter_complex", graph.String()}
	for i, name := range names {
		args = append(args, "-map", fmt.Sprintf("[o%d]", i), "-map_metadata", "-1", "-map_chapters", "-1", "-c:a", "flac", "-threads", "1")
		if bits > 16 || bits == 0 {
			args = append(args, "-sample_fmt", "s32", "-bits_per_raw_sample", "24")
		} else {
			args = append(args, "-sample_fmt", "s16")
		}
		args = append(args, name)
	}
	cmd := exec.CommandContext(ctx, decoder, args...)
	cmd.Dir = stage
	configure(cmd)
	var msg fingerprintOutput
	cmd.Stderr = &msg
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("分轨解码失败 · %w · %.300s", err, strings.TrimSpace(msg.String()))
	}
	return nil
}
