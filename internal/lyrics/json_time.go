package lyrics

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Some lyric services write timestamp numbers as quoted decimal strings.
func jsonTimestamp(v json.RawMessage) (float64, bool) {
	if len(v) == 0 {
		return 0, false
	}
	var n json.Number
	if json.Unmarshal(v, &n) != nil {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil && f >= 0 && f < 1e12
}

// Walk only recognized paths. InputOffset lets us replace a single value
// without reserializing unrelated strings, metadata, or number spellings.
type jsonShift struct {
	raw, kind string
	delta     int64
	out       strings.Builder
	last      int
}

func shiftJSON(kind, raw string, delta int64) (string, error) {
	if len(raw) > MaxBytes || !json.Valid([]byte(raw)) {
		return raw, errors.New("请先修复 JSON 格式或缩小至 4 MiB 内")
	}
	j := jsonShift{kind: kind, raw: raw, delta: delta}
	if err := j.walk([]byte(raw), 0, "root"); err != nil {
		return raw, err
	}
	if j.last == 0 {
		return raw, errors.New("未找到可调整的 JSON 歌词时间")
	}
	j.out.WriteString(raw[j.last:])
	if j.out.Len() > MaxBytes {
		return raw, errors.New("调整后的歌词超过 4 MiB")
	}
	return j.out.String(), nil
}

func (j *jsonShift) walk(raw []byte, base int, path string) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	open, e := d.Token()
	if e != nil {
		return e
	}
	if open != json.Delim('{') && open != json.Delim('[') {
		return nil
	}
	for d.More() {
		key := ""
		if open == json.Delim('{') {
			k, e := d.Token()
			if e != nil {
				return e
			}
			key, _ = k.(string)
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return err
		}
		end := base + int(d.InputOffset())
		start := end - len(v)
		if next := j.child(path, key); next != "" {
			if err := j.walk(v, start, next); err != nil {
				return err
			}
			continue
		}
		value, err := j.change(path, key, v)
		if err != nil {
			return err
		}
		if value != "" {
			j.out.WriteString(j.raw[j.last:start])
			j.out.WriteString(value)
			j.last = end
		}
	}
	return nil
}
func (j *jsonShift) child(path, key string) string {
	switch j.kind {
	case "Lyrics JSON":
		switch {
		case path == "root" && key == "lyrics":
			return "lyrics"
		case (path == "root" || path == "lyrics") && key == "lines":
			return "lines"
		case path == "lines" && key == "":
			return "line"
		case path == "line" && key == "words":
			return "words"
		case path == "words" && key == "":
			return "word"
		}
	case "JSON3", "BCC":
		if path == "root" && ((j.kind == "JSON3" && key == "events") || (j.kind == "BCC" && key == "body")) {
			return "items"
		}
		if path == "items" && key == "" {
			return "item"
		}
	case bundleJSON:
		if path == "root" && bundleKey(key) {
			return "track"
		}
	}
	return ""
}
func (j *jsonShift) change(path, key string, v json.RawMessage) (string, error) {
	if j.kind == bundleJSON {
		if path == "track" && key == "lyric" || path == "root" && key == "syncedLyrics" {
			var src string
			if json.Unmarshal(v, &src) == nil && simpleTimed(src) {
				shifted, err := Shift(src, j.delta)
				if err != nil {
					return "", err
				}
				return string(encoded(shifted)), nil
			}
		}
		return "", nil
	}
	var seconds bool
	switch {
	case path == "item" && j.kind == "BCC" && (key == "from" || key == "to"):
		seconds = true
	case path == "item" && j.kind == "JSON3" && key == "tStartMs":
	case path == "line" || path == "word":
		switch key {
		case "startMs", "timeMs", "startTimeMs", "start_ms", "time_ms", "endMs", "endTimeMs", "end_ms":
		default:
			return "", nil
		}
	default:
		return "", nil
	}
	n, ok := jsonTimestamp(v)
	if !ok || n == 0 && strings.HasPrefix(key, "end") {
		return "", nil
	}
	if seconds {
		n *= 1000
	}
	ms := max(0, int64(n+.5)+j.delta)
	s := strconv.FormatInt(ms, 10)
	if seconds {
		s = strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64)
	}
	if v[0] == '"' {
		s = "\"" + s + "\""
	}
	return s, nil
}
