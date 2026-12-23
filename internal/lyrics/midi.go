package lyrics

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"meikotag/internal/charset"
)

// A MIDI document is imported as a timed lyric sheet. Never pass an SMF
// through the text editor or use its extension as an output format.
var errMIDI = errors.New("MIDI 文件的轨道或事件不完整")

type midiReader []byte

func (r *midiReader) take(n int) ([]byte, bool) {
	if n < 0 || n > len(*r) {
		return nil, false
	}
	v := (*r)[:n]
	*r = (*r)[n:]
	return v, true
}
func (r *midiReader) variable() (int, bool) {
	v := 0
	for i := 0; i < 4 && len(*r) > 0; i++ {
		b := (*r)[0]
		*r = (*r)[1:]
		v = v<<7 | int(b&127)
		if b < 128 {
			return v, true
		}
	}
	return 0, false
}
func (r *midiReader) chunk() (string, []byte, bool) {
	h, ok := r.take(8)
	if !ok {
		return "", nil, false
	}
	b, ok := r.take(int(binary.BigEndian.Uint32(h[4:])))
	return string(h[:4]), b, ok
}

type midiTempo struct{ tick, micros int64 }
type midiText struct {
	tick int64
	data []byte
}
type midiTrack struct {
	items []midiText
	end   int64
	lyric bool
}

func readMIDITrack(r midiReader, tempos *[]midiTempo) (midiTrack, error) {
	var track midiTrack
	var text []midiText
	var tick int64
	var running byte
	var karaoke bool
	for len(r) > 0 {
		delta, ok := r.variable()
		if !ok || len(r) == 0 {
			return track, errMIDI
		}
		tick += int64(delta)
		status := r[0]
		if status < 128 {
			if running == 0 {
				return track, errMIDI
			}
			status = running
		} else {
			r = r[1:]
		}
		if status < 0xf0 {
			running = status
			n := 2
			if status>>4 == 0xc || status>>4 == 0xd {
				n = 1
			}
			if b, ok := r.take(n); !ok || b[0] >= 128 || b[n-1] >= 128 {
				return track, errMIDI
			}
			continue
		}
		running = 0
		var meta byte
		switch status {
		case 0xff:
			if len(r) == 0 {
				return track, errMIDI
			}
			meta, r = r[0], r[1:]
		case 0xf0, 0xf7:
		default:
			return track, errMIDI
		}
		n, ok := r.variable()
		if !ok {
			return track, errMIDI
		}
		v, ok := r.take(n)
		if !ok {
			return track, errMIDI
		}
		switch meta {
		case 0x2f:
			if n != 0 {
				return track, errMIDI
			}
			if len(track.items) > 0 {
				track.lyric = true
			} else if karaoke {
				track.items = text
			}
			track.end = tick
			return track, nil
		case 0x51:
			if n != 3 || len(*tempos) >= 65536 {
				return track, errMIDI
			}
			m := int64(v[0])<<16 | int64(v[1])<<8 | int64(v[2])
			if m == 0 {
				return track, errMIDI
			}
			*tempos = append(*tempos, midiTempo{tick, m})
		case 0x03:
			name := strings.ToLower(strings.TrimSpace(string(v)))
			karaoke = karaoke || name == "words" || name == "lyrics" || name == "karaoke"
		case 0x01, 0x05:
			if len(v) == 0 {
				continue
			}
			if len(track.items)+len(text) >= 65536 || len(v) > 65536 {
				return track, errors.New("MIDI 歌词事件过多或过长")
			}
			if meta == 0x05 {
				track.items = append(track.items, midiText{tick, v})
			} else if v[0] == '@' {
				karaoke = karaoke || bytes.HasPrefix(v, []byte("@KMIDI")) || bytes.HasPrefix(v, []byte("@L"))
			} else {
				karaoke = karaoke || v[0] == '/' || v[0] == '\\'
				text = append(text, midiText{tick, v})
			}
		}
	}
	return track, errMIDI
}

// Convert increasing ticks using a shared tempo map from all synchronous
// tracks. Keep the division remainder until the timestamp is rounded.
func midiClock(division uint16, tempos []midiTempo) (func(int64) int64, error) {
	if division == 0 {
		return nil, errMIDI
	}
	if division&0x8000 != 0 {
		fps, sub := -int64(int8(division>>8)), int64(division&255)
		if sub == 0 {
			return nil, errMIDI
		}
		switch fps {
		case 24, 25, 30:
			return func(t int64) int64 { return (t*1000 + fps*sub/2) / (fps * sub) }, nil
		case 29:
			return func(t int64) int64 { return int64(float64(t)*1001/float64(sub*30) + .5) }, nil
		}
		return nil, errMIDI
	}
	slices.SortStableFunc(tempos, func(a, b midiTempo) int { return cmp.Compare(a.tick, b.tick) })
	var prev, units int64
	period := int64(500000)
	base := int64(division) * 1000
	advance := func(t int64) {
		if t-prev > (6_000_000_000*base-units)/period {
			units = 6_000_000_000 * base
		} else {
			units += (t - prev) * period
		}
		prev = t
	}
	return func(t int64) int64 {
		for len(tempos) > 0 && tempos[0].tick <= t {
			advance(tempos[0].tick)
			period = tempos[0].micros
			tempos = tempos[1:]
		}
		advance(t)
		return (units + base/2) / base
	}, nil
}

func importMIDI(data []byte, hint string) (Document, error) {
	if bytes.HasPrefix(data, []byte("RIFF")) {
		var err error
		data, err = unwrapRMID(data)
		if err != nil {
			return Document{}, err
		}
	}
	r := midiReader(data)
	id, h, ok := r.chunk()
	if !ok || id != "MThd" || len(h) < 6 {
		return Document{}, errMIDI
	}
	format, count, division := binary.BigEndian.Uint16(h), int(binary.BigEndian.Uint16(h[2:])), binary.BigEndian.Uint16(h[4:])
	if format > 1 {
		return Document{}, errors.New("仅支持 MIDI 0 和 1 型同步轨道")
	}
	if count < 1 || count > 1024 || format == 0 && count != 1 {
		return Document{}, errMIDI
	}
	var tempos []midiTempo
	var best midiTrack
	for count > 0 {
		id, raw, ok := r.chunk()
		if !ok {
			return Document{}, errMIDI
		}
		if id != "MTrk" {
			continue
		}
		track, err := readMIDITrack(raw, &tempos)
		if err != nil {
			return Document{}, err
		}
		if track.lyric && !best.lyric || track.lyric == best.lyric && len(track.items) > len(best.items) {
			best = track
		}
		count--
	}
	if len(best.items) == 0 {
		return Document{}, errors.New("这份 MIDI 没有歌词或卡拉 OK 文字轨")
	}
	toMS, err := midiClock(division, tempos)
	if err != nil {
		return Document{}, err
	}
	encoding, err := midiEncoding(best.items, hint)
	if err != nil {
		return Document{}, err
	}
	var sheet Sheet
	var row Cue
	finish := func(end int64) {
		if len(row.Words) > 0 && strings.TrimSpace(row.Text) != "" {
			last := &row.Words[len(row.Words)-1]
			if end > last.Start {
				row.End = end
				last.End = end
			}
			sheet.Cues = append(sheet.Cues, row)
		}
		row = Cue{}
	}
	for i, it := range best.items {
		at := toMS(it.tick)
		doc, e := Decode(it.data, encoding)
		if e != nil {
			return Document{}, fmt.Errorf("MIDI 第 %d 个文字事件 · %w", i+1, e)
		}
		s := doc.Text
		if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "\\") {
			finish(at)
			s = s[1:]
		}
		for j, t := range strings.Split(s, "\n") {
			if j > 0 {
				finish(at)
			}
			if t == "" {
				continue
			}
			if len(row.Text)+len(t) > 8000 || len(sheet.Cues) >= 2000 {
				return Document{}, errors.New("MIDI 歌词超过行长或行数上限")
			}
			if n := len(row.Words); n > 0 {
				last := &row.Words[n-1]
				if last.Start == at {
					last.Text += t
					row.Text += t
					continue
				}
				last.End = at
			} else {
				row.Start = at
			}
			row.Text += t
			row.Words = append(row.Words, Beat{Text: t, Start: at})
			if len(row.Words) > 160 {
				return Document{}, errors.New("MIDI 歌词单行超过 160 个逐字标记")
			}
		}
	}
	finish(toMS(best.end))
	if len(sheet.Cues) == 0 {
		return Document{}, errors.New("MIDI 文字轨没有可显示的歌词")
	}
	if _, err = sheet.Validate(EchoJSON); err != nil {
		return Document{}, err
	}
	out, err := sheet.Echo()
	if err != nil {
		return Document{}, err
	}
	return Document{Text: out, Encoding: "MIDI · " + encoding}, nil
}

// Detect the selected track as a whole, not a different language for each
// two-byte syllable. Skip long stretches of plain ASCII before the sample.
func midiEncoding(items []midiText, hint string) (string, error) {
	if hint != "" && hint != "自动" {
		return hint, nil
	}
	for i, it := range items {
		if utf8.Valid(it.data) && !bytes.ContainsAny(it.data, "\x00\x1b") && !bytes.Contains(it.data, []byte("~{")) && !bytes.HasPrefix(it.data, []byte("\xef\xbb\xbf")) {
			continue
		}
		var sample []byte
		for _, event := range items[i:] {
			if len(sample) > 0 && len(sample)+len(event.data) > 4096 {
				break
			}
			sample = append(sample, event.data...)
		}
		f, err := charset.Detect(sample, "")
		return f.Name, err
	}
	return "UTF-8", nil
}
