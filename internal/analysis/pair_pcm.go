package analysis

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// The inputs never share a downmix. FFmpeg's streaming AVI muxer labels
// each PCM chunk with its output stream number, even at different lengths.
// Accept only the small, audio-only pipe we requested, never user AVI files.
func readPairPCM(src io.Reader, beats *[2]pulse) error {
	invalid := errors.New("FFmpeg 未返回两条独立的节拍音轨")
	r := bufio.NewReaderSize(src, 32<<10)
	var h [12]byte
	if _, err := io.ReadFull(r, h[:]); err != nil || string(h[:4]) != "RIFF" || string(h[8:]) != "AVI " {
		return invalid
	}
	for left := 64 << 10; ; {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return invalid
		}
		if string(h[:4]) == "LIST" && string(h[8:]) == "movi" {
			break
		}
		n := int(binary.LittleEndian.Uint32(h[4:8]))
		if n < 4 || n > left {
			return invalid
		}
		left -= 8 + n + n%2
		if _, err := r.Discard(n + n%2 - 4); err != nil {
			return invalid
		}
	}
	var seen [2]bool
	for {
		_, err := io.ReadFull(r, h[:8])
		if err == io.EOF && seen[0] && seen[1] {
			return nil
		}
		if err != nil || h[0] != '0' || h[1] < '0' || h[1] > '1' || string(h[2:4]) != "wb" {
			return invalid
		}
		i := h[1] - '0'
		n := binary.LittleEndian.Uint32(h[4:8])
		if n > 1<<20 || n%2 != 0 {
			return invalid
		}
		for n > 0 {
			size := min(n, uint32(r.Size()))
			block, err := r.Peek(int(size))
			if err != nil {
				return invalid
			}
			beats[i].Write(block)
			seen[i] = true
			r.Discard(int(size))
			n -= size
		}
	}
}
