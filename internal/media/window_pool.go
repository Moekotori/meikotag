package media

import "io"

// Six scan workers and two thumbnail readers can reuse their header
// buffers. Never wait for a slot or keep more than 64 KiB of idle buffers.
// ReadAt copies into caller-owned memory, so no record aliases this cache.
var freeWindows = make(chan *window, 8)

func borrowWindow(f io.ReaderAt) *window {
	select {
	case w := <-freeWindows:
		w.f = f
		return w
	default:
		return &window{f: f, b: make([]byte, 0, 8192)}
	}
}

func (w *window) release() {
	w.f = nil
	w.b = w.b[:0]
	w.offset = 0
	select {
	case freeWindows <- w:
	default:
	}
}
