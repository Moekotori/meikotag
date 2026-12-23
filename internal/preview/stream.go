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
	"strconv"
	"strings"

	"meikotag/internal/decoderpath"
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
	demux            string
	accurateSeek     bool
	tried            int
	pending          []float32
}

func executable() (string, error) {
	if p := decoderpath.FFmpeg(false); p != "" {
		return p, nil
	}
	return "", errors.New("请将 FFmpeg 放在 MeikoTag 同目录，或加入系统 PATH")
}

func Open(ctx context.Context, path string, millis int64) (*Decoder, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return nil, errors.New("仅支持本地音频路径")
	}
	if info, e := os.Stat(path); e != nil || !info.Mode().IsRegular() {
		return nil, errors.New("本地音频不可用")
	}
	// The optional audio-only build is deliberately limited to these
	// inputs. Leave normal FFmpeg selection and audio analysis unchanged.
	var exe string
	var precise bool
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ac4", ".dss", ".ds2":
		exe = decoderpath.LibreMPEG()
		precise = true
	}
	if exe == "" {
		var e error
		exe, e = executable()
		if e != nil {
			return nil, e
		}
	}
	frames := int64(-1)
	if millis > 0 && millis < math.MaxInt64/rate {
		frames = millis * rate / 1000
	}
	return &Decoder{ctx: ctx, executable: exe, path: path, frames: frames, accurateSeek: precise}, nil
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
	d.pending = nil
	d.position = frame
	d.eof = false
	return nil
}

func (d *Decoder) start() error {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-threads", "1", "-protocol_whitelist", "file,pipe"}
	if d.demux != "" {
		args = append(args, "-f", d.demux)
	}
	if d.position > 0 && !d.accurateSeek {
		args = append(args, "-ss", strconv.FormatFloat(float64(d.position)/rate, 'f', 6, 64))
	}
	args = append(args, "-i", d.path, "-map", "0:a:0", "-vn", "-sn", "-dn")
	if d.position > 0 && d.accurateSeek {
		// Trim at the output rate, after all fractional-rate resampling.
		// Seeking by timestamp would reset the filter at the edit point.
		args = append(args, "-af", "aformat=f=flt:r=48000:cl=stereo,atrim=start_sample="+strconv.FormatInt(d.position, 10))
	}
	args = append(args, "-ac", "2", "-ar", "48000", "-f", "f32le", "pipe:1")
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

// OpenRecord runs this on its background worker, before showing the
// playing state. Preserve the first samples when the pipe is reused.
func (d *Decoder) Prime() error {
	if len(d.pending) != 0 {
		return nil
	}
	buf := make([]float32, 512)
	n, e := d.readPCM(buf)
	if n == 0 {
		return e
	}
	d.pending = buf[:n]
	d.position -= int64(n / channels)
	return nil
}

func (d *Decoder) Read(samples []float32) (int, error) {
	if err := d.ctx.Err(); err != nil {
		return 0, err
	}
	if len(d.pending) > 0 {
		n := copy(samples[:len(samples)/channels*channels], d.pending)
		d.pending = d.pending[n:]
		d.position += int64(n / channels)
		if len(d.pending) == 0 {
			d.pending = nil
		}
		return n, nil
	}
	return d.readPCM(samples)
}

func (d *Decoder) readPCM(samples []float32) (int, error) {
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
		if got == 0 && d.position == 0 {
			// Only retry the opening probe. Never splice two decoders
			// after samples from the first one have already been played.
			demux := alternates(d.path)
			if d.tried < len(demux) {
				d.demux = demux[d.tried]
				d.tried++
				d.eof = false
				return d.readPCM(samples)
			}
			if wait == nil {
				return 0, errors.New("解码器没有返回音频，请检查文件和编码版本")
			}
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
func (d *Decoder) Close() error { d.stop(); d.pending = nil; d.eof = true; return nil }

func alternates(path string) []string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	switch ext {
	case "mod", "xm", "it", "mptm", "s3m", "mtm", "nst", "wow", "669", "stm", "stx", "far", "ptm", "amf", "ult", "gdm", "imf", "ice", "mtn", "digi", "mdl", "dtm", "dbm", "okt", "emod", "psm", "med", "mmd0", "mmd1", "mmd2", "mmd3":
		return []string{"libopenmpt", "libmodplug"}
	case "nsf", "nsfe", "gbs", "spc", "sap", "hes", "kss", "ay", "gym", "vgm", "vgz":
		return []string{"libgme"}
	case "dtshd", "dtshr", "dtsma":
		return []string{"dtshd", "dts"}
	case "thd", "truehd":
		return []string{"truehd"}
	case "ec3", "eac3":
		return []string{"eac3"}
	case "amr", "awb":
		return []string{"amr"}
	case "at3", "at3p", "atrac", "atrac3", "at9", "xma", "xma2":
		return []string{"wav"}
	case "aac", "adts":
		return []string{"aac"}
	case "latm", "loas":
		return []string{"loas"}
	case "msbc", "sbc":
		return []string{"sbc"}
	case "aa3", "oma", "omg":
		return []string{"oma"}
	case "dss":
		return []string{"dss"}
	case "ds2":
		return []string{"ds2", "dss"}
	case "ac4":
		return []string{"ac4"}
	case "rk", "rka":
		return []string{"rka"}
	case "c2":
		return []string{"codec2"}
	case "ac3", "acm", "dts", "mlp", "gsm", "lc3", "ilbc", "spdif", "bonk", "vqf", "shn", "adx", "mpc", "wv", "ape", "tak", "tta", "hca", "qcp", "xwma", "aea":
		return []string{ext}
	}
	return nil
}
