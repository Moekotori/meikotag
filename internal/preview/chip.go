package preview

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"time"

	"meikotag/internal/decoderpath"
)

const chipRate = 44100
const chipLimit = 30*60*chipRate*4 + 4096

var errRender = errors.New("这份音源无法合成试听，请检查音源版本和配套库")

// Chip reads a growing, seekable PCM cache while ZXTune renders on demand.
// The WAV size is zero until the child finalises its header. Never expose
// the trailing LIST tags as samples. Only the first song is auditioned.
type Chip struct {
	ctx        context.Context
	dir        string
	cancel     context.CancelFunc
	done       chan struct{}
	err        error // published by closing done
	file       *os.File
	length     atomic.Int64
	pos, ready int64
	complete   bool
	buf        []byte
}

type Stage func(context.Context, string) (string, error)

func OpenChip(ctx context.Context, millis int64, stage Stage) (*Chip, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	exe := decoderpath.ZXTune()
	if exe == "" {
		return nil, errors.New("请将 ZXTune 的 zxtune123 放在程序同目录或 zxtune 子目录")
	}
	dir, e := os.MkdirTemp("", "meikotag-audition-")
	if e != nil {
		return nil, e
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	name, e := stage(ctx, dir)
	if e != nil {
		return nil, e
	}
	if !filepath.IsLocal(name) || name != filepath.Base(name) {
		return nil, errRender
	}
	if e = os.WriteFile(filepath.Join(dir, "preview.conf"), nil, 0600); e != nil {
		return nil, e
	}
	task, cancel := context.WithTimeout(ctx, 90*time.Second)
	d := &Chip{ctx: ctx, dir: dir, cancel: cancel, done: make(chan struct{})}
	d.length.Store(-1)
	if millis > 0 && millis <= 30*60*1000 {
		d.length.Store(millis * chipRate / 1000)
	}
	cmd := exec.CommandContext(task, exe, "--config", "preview.conf", "--wav", "filename=render.wav", "--frequency", "44100", "--silent", "--file", name)
	cmd.Dir = dir
	hideWindow(cmd)
	if e = cmd.Start(); e != nil {
		cancel()
		return nil, e
	}
	keep = true
	path := filepath.Join(dir, "render.wav")
	go d.render(cmd, path)
	if e = d.await(path, 4); e != nil {
		d.Close()
		return nil, e
	}
	return d, nil
}

func (d *Chip) render(cmd *exec.Cmd, path string) {
	defer close(d.done)
	defer d.cancel()
	exit := make(chan error, 1)
	go func() { exit <- cmd.Wait() }()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case e := <-exit:
			if e != nil {
				d.err = &playbackError{errRender.Error(), e}
			}
			return
		case <-tick.C:
			if file, e := os.Stat(path); e == nil && file.Size() > chipLimit {
				d.cancel()
				<-exit
				d.err = errors.New("试听缓存超过 30 分钟上限")
				return
			}
		}
	}
}

func (d *Chip) await(path string, need int64) error {
	if d.complete || need <= d.ready {
		return nil
	}
	t := time.NewTicker(12 * time.Millisecond)
	defer t.Stop()
	for {
		if e := d.ctx.Err(); e != nil {
			return e
		}
		final := false
		select {
		case <-d.done:
			if d.err != nil {
				return d.err
			}
			final = true
		default:
		}
		first := d.file == nil
		if first {
			d.file, _ = os.Open(path)
		}
		if d.file != nil {
			info, e := d.file.Stat()
			if e != nil {
				return e
			}
			if info.Size() > chipLimit {
				return errRender
			}
			if info.Size() >= 44 {
				if first || final || d.ready == 0 {
					var h [44]byte
					if _, e = d.file.ReadAt(h[:], 0); e != nil {
						return e
					}
					le := binary.LittleEndian
					if string(h[:4]) != "RIFF" || string(h[8:16]) != "WAVEfmt " || le.Uint32(h[16:]) != 16 || le.Uint16(h[20:]) != 1 || le.Uint16(h[22:]) != 2 ||
						le.Uint32(h[24:]) != chipRate || le.Uint16(h[32:]) != 4 || le.Uint16(h[34:]) != 16 || string(h[36:40]) != "data" {
						return errRender
					}
					if final {
						n := int64(le.Uint32(h[40:]))
						if n < 4 || n%4 != 0 || n > info.Size()-44 {
							return errRender
						}
						d.ready, d.complete = n, true
						d.length.Store(n / 4)
						return nil
					}
				}
				// Hold the tail until the final RIFF length is available.
				d.ready = max(0, (info.Size()-44-4096)&^3)
				if d.ready >= need {
					return nil
				}
			}
		}
		if final {
			return errRender
		}
		select {
		case <-t.C:
		case <-d.ctx.Done():
			return d.ctx.Err()
		case <-d.done:
		}
	}
}

func (d *Chip) SampleRate() int { return chipRate }
func (d *Chip) Channels() int   { return 2 }
func (d *Chip) Len() int64      { return d.length.Load() }
func (d *Chip) SetPosition(frames int64) error {
	if e := d.ctx.Err(); e != nil {
		return e
	}
	if frames < 0 || frames > chipLimit/4 || d.complete && frames > d.Len() {
		return io.EOF
	}
	d.pos = frames
	return nil
}
func (d *Chip) Read(dst []float32) (int, error) {
	if e := d.ctx.Err(); e != nil {
		return 0, e
	}
	frames := int64(min(len(dst)/2, 4096))
	if frames == 0 {
		return 0, nil
	}
	if e := d.await("", (d.pos+frames)*4); e != nil {
		return 0, e
	}
	frames = min(frames, d.ready/4-d.pos)
	if frames <= 0 {
		return 0, io.EOF
	}
	n := int(frames) * 2
	if cap(d.buf) < n*2 {
		d.buf = make([]byte, n*2)
	}
	if _, e := d.file.ReadAt(d.buf[:n*2], 44+d.pos*4); e != nil {
		return 0, e
	}
	for i := range n {
		dst[i] = float32(int16(binary.LittleEndian.Uint16(d.buf[i*2:]))) / 32768
	}
	d.pos += frames
	return n, nil
}
func (d *Chip) Close() error {
	d.cancel()
	<-d.done
	if d.file != nil {
		d.file.Close()
	}
	return os.RemoveAll(d.dir)
}
