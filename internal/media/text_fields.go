package media

import (
	"io"
	"os"
)

// TextFields is a read-only projection for filters and extra columns. It
// cannot serve as a Save input. In particular it does not contain pictures.
func TextFields(t Summary) (Tags, error) {
	if err := sameFile(t.Path, t.Stamp); err != nil {
		return nil, err
	}
	switch t.Format {
	case "FLAC", "MP3":
		f, err := os.Open(t.Path)
		if err != nil {
			return nil, err
		}
		r := Record{Summary: t, Tags: Tags{}}
		if t.Format == "MP3" {
			err = mp3TextFields(f, &r)
		} else {
			err = flacBlockData(f, &r, true, false, true)
		}
		f.Close()
		if err == nil {
			return r.Tags, sameFile(t.Path, t.Stamp)
		}
	}
	// Unusual tag layouts use the same decoder as the inspector.
	r, err := Read(t.Path)
	if err != nil {
		return nil, err
	}
	if r.Stamp != t.Stamp {
		return nil, ErrChanged
	}
	return r.Tags, nil
}

// Skip large APIC, synchronized lyric and opaque frames by file offset.
// Dispatch the remaining frames to the same ID3 decoder as the editor.
func mp3TextFields(src io.ReaderAt, r *Record) error {
	w := borrowWindow(src)
	defer w.release()
	if r.Size < 128 {
		return errLayout
	}
	tail, e := readAt(w, r.Size-128, 128)
	if e != nil || string(tail[:3]) == "TAG" || string(tail[96:104]) == "APETAGEX" {
		return errLayout
	}
	head, e := readAt(w, 0, 10)
	if e != nil || string(head[:3]) != "ID3" || head[3] < 3 || head[3] > 4 || head[5] != 0 {
		return errLayout
	}
	end := 10 + syncSize(head[6:])
	if end < 10 || end > r.Size || end > maxBlock {
		return errLayout
	}
	data := head
	for pos, steps := int64(10), 0; pos+10 <= end; steps++ {
		if steps > 8192 {
			return errLayout
		}
		h, err := readAt(w, pos, 10)
		if err != nil {
			return err
		}
		if h[0] == 0 {
			break
		}
		n := int64(be.Uint32(h[4:]))
		if head[3] == 4 {
			n = syncSize(h[4:])
		}
		if n < 0 || n > end-pos-10 || h[9] != 0 {
			return errLayout
		}
		key := string(h[:4])
		if key[0] == 'T' || key == "COMM" || key == "UFID" {
			frame, err := readAt(w, pos, n+10)
			if err != nil {
				return err
			}
			data = append(data, frame...)
		}
		pos += n + 10
	}
	if len(data) == 10 {
		return nil
	}
	copy(data[6:], syncBytes(len(data)-10))
	_, err := parseID3(data, r, true)
	return err
}
