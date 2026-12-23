// Package preview provides a small on-demand bridge for local files the
// native decoders do not support. It never runs during indexing or startup.
package preview

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const rate = 48000
const channels = 2

// Retain the process failure for diagnostics without exposing platform
// exit codes to people trying to audition the track.
type playbackError struct {
	message string
	cause   error
}

func (e *playbackError) Error() string { return e.message }
func (e *playbackError) Unwrap() error { return e.cause }

type Decoder struct {
	ctx              context.Context
	executable, path string
	frames, position int64
	cmd              *exec.Cmd
	out              io.ReadCloser
	buf              []byte
	eof              bool
}

func executable() (string, error) {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		beside := filepath.Join(filepath.Dir(exe), name)
		if fi, e := os.Stat(beside); e == nil && fi.Mode().IsRegular() {
			return beside, nil
		}
	}
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return "", errors.New("请将 FFmpeg 放在 MeikoTag 同目录，或加入系统 PATH")
	}
	return path, nil
}

func Open(ctx context.Context, path string, millis int64) (*Decoder, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return nil, errors.New("仅支持本地音频路径")
	}
	if info, e := os.Stat(path); e != nil || !info.Mode().IsRegular() {
		return nil, errors.New("本地音频不可用")
	}
	exe, e := executable()
	if e != nil {
		return nil, e
	}
	frames := int64(-1)
	if millis > 0 && millis < math.MaxInt64/rate {
		frames = millis * rate / 1000
	}
	return &Decoder{ctx: ctx, executable: exe, path: path, frames: frames}, nil
}

func (d *Decoder) SampleRate() int { return rate }
func (d *Decoder) Channels() int   { return channels }
func (d *Decoder) Len() int64      { return d.frames }

// Seeking invalidates the current pipe. Delay starting the next process
// until the audio worker requests samples, so rapid seeks coalesce.
func (d *Decoder) SetPosition(frame int64) error {
	if err := d.ctx.Err(); err != nil {
		return err
	}
	frame = max(0, frame)
	if d.frames >= 0 {
		frame = min(frame, d.frames)
	}
	if frame == d.position && !d.eof {
		return nil
	}
	d.stop()
	d.position = frame
	d.eof = false
	return nil
}

func (d *Decoder) start() error {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "1", "-protocol_whitelist", "file,pipe"}
	if d.position > 0 {
		args = append(args, "-ss", strconv.FormatFloat(float64(d.position)/rate, 'f', 6, 64))
	}
	args = append(args, "-i", d.path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "2", "-ar", "48000", "-f", "f32le", "pipe:1")
	cmd := exec.CommandContext(d.ctx, d.executable, args...)
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		out.Close()
		if d.ctx.Err() != nil {
			return d.ctx.Err()
		}
		return &playbackError{"无法启动 FFmpeg，请检查安装位置和运行权限", err}
	}
	d.out, d.cmd = out, cmd
	return nil
}

func (d *Decoder) Read(samples []float32) (int, error) {
	if err := d.ctx.Err(); err != nil {
		return 0, err
	}
	if d.eof {
		return 0, io.EOF
	}
	need := min(len(samples)/channels, 4096) * channels * 4
	if need == 0 {
		return 0, nil
	}
	if d.cmd == nil {
		if err := d.start(); err != nil {
			return 0, err
		}
	}
	if cap(d.buf) < need {
		d.buf = make([]byte, need)
	}
	got, err := io.ReadFull(d.out, d.buf[:need])
	n := got / (4 * channels) * channels
	for i := range n {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(d.buf[4*i:]))
	}
	d.position += int64(n / channels)
	if err != nil {
		d.eof = true
		wait := d.cmd.Wait()
		d.cmd = nil
		d.out = nil
		if d.ctx.Err() != nil {
			return n, d.ctx.Err()
		}
		if wait != nil {
			return n, &playbackError{"无法解码音频，请检查文件是否完整，或尝试转换为 WAV 或 FLAC", wait}
		}
		if err == io.ErrUnexpectedEOF {
			err = io.EOF
		}
	}
	return n, err
}

func (d *Decoder) stop() {
	if d.cmd != nil {
		d.out.Close()
		d.cmd.Process.Kill()
		d.cmd.Wait()
		d.out = nil
		d.cmd = nil
	}
}
func (d *Decoder) Close() error { d.stop(); d.eof = true; return nil }
