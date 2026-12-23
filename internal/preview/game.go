package preview

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"meikotag/internal/decoderpath"
)

type waveSource uint8

const (
	gameAudio waveSource = iota
	frogAudio
	dictationAudio
	laAudio
	consoleAudio
)

// WavePipe receives PCM from a private helper process, preserving the
// original sample rate, precision and channel count.
type WavePipe struct {
	source      waveSource
	program     *consoleProgram
	width       int
	ctx         context.Context
	exe, path   string
	rate, ch    int
	frames, pos int64
	cmd         *exec.Cmd
	out         io.ReadCloser
	buf         []byte
}

func OpenGame(ctx context.Context, path string) (*WavePipe, error) {
	return openWave(ctx, path, gameAudio)
}
func OpenFrog(ctx context.Context, path string) (*WavePipe, error) {
	return openWave(ctx, path, frogAudio)
}
func OpenLA(ctx context.Context, path string) (*WavePipe, error) {
	return openWave(ctx, path, laAudio)
}

func OpenDictation(ctx context.Context, path string) (*WavePipe, error) {
	return openWave(ctx, path, dictationAudio)
}

func openWave(ctx context.Context, path string, source waveSource) (*WavePipe, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return nil, errors.New("仅支持本地音频路径")
	}
	if info, e := os.Stat(path); e != nil || !info.Mode().IsRegular() {
		return nil, errors.New("本地音频不可用")
	}
	var exe string
	switch source {
	case laAudio:
		exe = decoderpath.LosslessAudio()
		if exe == "" {
			return nil, errors.New("请将 LA 的 la.exe 和 la-core.dll 放在 la 子目录")
		}
	case dictationAudio:
		exe = decoderpath.Dictation()
		if exe == "" {
			return nil, errors.New("请将 meiko-dss 放在程序同目录或 dss 子目录")
		}
	case frogAudio:
		exe = decoderpath.OptimFROG()
		if exe == "" {
			return nil, errors.New("请将 OptimFROG 的 ofr 放在程序同目录或 optimfrog 子目录")
		}
	default:
		exe = decoderpath.VGMStream()
		if exe == "" {
			return nil, errors.New("未找到 vgmstream-cli")
		}
	}
	d := &WavePipe{ctx: ctx, exe: exe, path: path, source: source}
	if e := d.start(); e != nil {
		return nil, e
	}
	return d, nil
}

func (d *WavePipe) start() error {
	if e := d.ctx.Err(); e != nil {
		return e
	}
	var args []string
	switch d.source {
	case consoleAudio:
		// Program data is passed on stdin.
	case laAudio:
		args = []string{"-cinout"}
	case dictationAudio:
		args = []string{d.path, strconv.FormatInt(d.pos, 10)}
	case frogAudio:
		args = []string{"--decode", "--silent", "--writefreshheader", d.path, "--output", "-"}
	default:
		args = []string{"-i", "-D", "2", "-p"}
		if d.pos > 0 {
			args = append(args, "-k", strconv.FormatInt(d.pos, 10))
		}
		args = append(args, d.path)
	}
	cmd := exec.CommandContext(d.ctx, d.exe, args...)
	hideWindow(cmd)
	if d.source == consoleAudio {
		cmd.Stdin = d.program.input(d.pos)
		cmd.Dir = filepath.Dir(d.exe)
	}
	if d.source == laAudio {
		// LA reads stdin so the old Win32 decoder also accepts Unicode paths.
		f, e := os.Open(d.path)
		if e != nil {
			return e
		}
		defer f.Close()
		cmd.Stdin = f
		cmd.Dir = filepath.Dir(d.exe)
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		out.Close()
		return e
	}
	d.out, d.cmd = out, cmd
	if d.source == consoleAudio {
		// An invalid program may never yield its first audio block.
		timer := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
		defer timer.Stop()
	}
	var h [44]byte
	_, e = io.ReadFull(out, h[:])
	le := binary.LittleEndian
	ch, rate := int(le.Uint16(h[22:])), int(le.Uint32(h[24:]))
	width := int(le.Uint16(h[34:])) / 8
	// LA restores the original INFO, ID3 and other chunks before PCM.
	if d.source == laAudio && e == nil && string(h[8:16]) == "WAVEfmt " && le.Uint32(h[16:]) == 16 {
		left := int64(64 << 20)
		for i := 0; i < 4096 && string(h[36:40]) != "data"; i++ {
			size := int64(le.Uint32(h[40:]))
			size += size % 2
			if size+8 > left {
				break
			}
			left -= size + 8
			if _, e = io.CopyN(io.Discard, out, size); e != nil {
				break
			}
			if _, e = io.ReadFull(out, h[36:]); e != nil {
				break
			}
		}
	}
	n := int64(le.Uint32(h[40:]))
	if e != nil || string(h[:4]) != "RIFF" || string(h[8:16]) != "WAVEfmt " || le.Uint32(h[16:]) != 16 || le.Uint16(h[20:]) != 1 ||
		ch < 1 || ch > 2 || rate < 1 || rate > 768000 || width < 1 || width > 4 || le.Uint16(h[32:]) != uint16(ch*width) || le.Uint16(h[34:])%8 != 0 ||
		string(h[36:40]) != "data" || n == 0 || n%int64(width*ch) != 0 {
		d.stop()
		if e = d.ctx.Err(); e != nil {
			return e
		}
		if d.source == consoleAudio {
			return errRender
		}
		if d.source == dictationAudio {
			return errors.New("无法解码这份 DSS 或 DS2 录音，请检查录音模式和文件完整性")
		}
		if d.source == laAudio {
			return errors.New("LA 无法还原此音频的 WAV 数据")
		}
		if d.source == frogAudio {
			return errors.New("OptimFROG 无法读取此音频或 PCM 位深")
		}
		return errors.New("vgmstream 无法读取这段游戏音频")
	}
	total := n / int64(width*ch)
	if d.rate == 0 {
		d.ch, d.rate, d.frames, d.width = ch, rate, total, width
	}
	if (d.source == frogAudio || d.source == laAudio) && d.pos > 0 {
		// ofr and LA emit a fresh WAV from the beginning on each invocation.
		// Discard only on an actual seek and keep cancellation responsive.
		if total != d.frames {
			d.stop()
			return errors.New("音频长度发生变化")
		}
		if _, e = io.CopyN(io.Discard, out, d.pos*int64(ch*width)); e != nil {
			d.stop()
			return e
		}
		total -= d.pos
	}
	if ch != d.ch || rate != d.rate || width != d.width || total != d.frames-d.pos {
		d.stop()
		return errors.New("跳转时音频参数发生变化")
	}
	return nil
}

func (d *WavePipe) SampleRate() int { return d.rate }
func (d *WavePipe) Channels() int   { return d.ch }
func (d *WavePipe) Len() int64      { return d.frames }
func (d *WavePipe) SetPosition(frame int64) error {
	if err := d.ctx.Err(); err != nil {
		return err
	}
	if frame < 0 || frame > d.frames {
		return io.EOF
	}
	if d.pos != frame {
		d.stop()
		d.pos = frame
	}
	return nil
}
func (d *WavePipe) Read(dst []float32) (int, error) {
	if err := d.ctx.Err(); err != nil {
		return 0, err
	}
	if d.pos >= d.frames {
		return 0, io.EOF
	}
	frames := min(int64(len(dst)/d.ch), d.frames-d.pos, 4096)
	if frames == 0 {
		return 0, nil
	}
	if d.cmd == nil {
		if e := d.start(); e != nil {
			return 0, e
		}
	}
	n := int(frames) * d.ch
	size := n * d.width
	if cap(d.buf) < size {
		d.buf = make([]byte, size)
	}
	if _, e := io.ReadFull(d.out, d.buf[:size]); e != nil {
		d.stop()
		if err := d.ctx.Err(); err != nil {
			return 0, err
		}
		return 0, &playbackError{"音频未完整解码", e}
	}
	b := d.buf[:size]
	for i := range n {
		switch d.width {
		case 1:
			dst[i] = float32(int(b[0])-128) / 128
		case 2:
			dst[i] = float32(int16(binary.LittleEndian.Uint16(b))) / 32768
		case 3:
			dst[i] = float32(int32(b[2])<<24|int32(b[1])<<16|int32(b[0])<<8) / 2147483648
		case 4:
			dst[i] = float32(int32(binary.LittleEndian.Uint32(b))) / 2147483648
		}
		b = b[d.width:]
	}
	d.pos += frames
	return n, nil
}
func (d *WavePipe) stop() {
	if d.cmd == nil {
		return
	}
	d.out.Close()
	d.cmd.Process.Kill()
	d.cmd.Wait()
	d.cmd = nil
	d.out = nil
}
func (d *WavePipe) Close() error { d.stop(); d.pos = d.frames; return nil }
