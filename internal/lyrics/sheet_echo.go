package lyrics

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type rawObject = map[string]json.RawMessage

func encoded(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
func setText(o rawObject, key, text string) {
	if text != "" {
		o[key] = encoded(text)
	} else {
		delete(o, key)
	}
}
func copyObject(o rawObject) rawObject {
	if o == nil {
		return rawObject{}
	}
	return maps.Clone(o)
}

func (s *Sheet) bindEcho(doc string) error {
	var rows []rawObject
	if json.Unmarshal([]byte(doc), &s.root) != nil || json.Unmarshal(s.root["lines"], &rows) != nil || len(rows) != len(s.Cues) {
		return errors.New("ECHO 原稿行数不一致")
	}
	_ = json.Unmarshal(s.root["offsetMs"], &s.offset)
	for i, m := range rows {
		c := &s.Cues[i]
		_ = json.Unmarshal(m["agentName"], &c.AgentName)
		_ = json.Unmarshal(m["songPart"], &c.Part)
		var words []rawObject
		if json.Unmarshal(m["words"], &words) == nil && len(words) == len(c.Words) {
			for j, w := range words {
				c.Words[j].source = &wordSource{w}
			}
		}
		c.source = &cueSource{m, *c}
	}
	return nil
}

func shiftNested(raw json.RawMessage, ms int64) json.RawMessage {
	if ms == 0 || len(raw) == 0 {
		return raw
	}
	var entries []rawObject
	if json.Unmarshal(raw, &entries) != nil || len(entries) == 0 {
		return raw
	}
	for _, item := range entries {
		for _, k := range []string{"timeMs", "time_ms", "startMs", "start_ms", "endMs", "end_ms"} {
			var v *int64
			if json.Unmarshal(item[k], &v) == nil && v != nil && *v >= 0 {
				item[k] = encoded(max(0, *v+ms))
			}
		}
		for _, k := range []string{"words", "romanizationWords"} {
			if v, ok := item[k]; ok {
				item[k] = shiftNested(v, ms)
			}
		}
	}
	return encoded(entries)
}
func (s *Sheet) writeWord(w Beat) rawObject {
	o := rawObject{}
	if w.source != nil {
		o = copyObject(w.source.fields)
	}
	delete(o, "time_ms")
	delete(o, "start_ms")
	o["startMs"] = encoded(max(0, w.Start+s.offset))
	o["text"] = encoded(w.Text)
	if w.End > 0 {
		o["endMs"] = encoded(max(0, w.End+s.offset))
	} else {
		delete(o, "endMs")
	}
	return o
}
func (s *Sheet) writeCue(c Cue) rawObject {
	o := rawObject{}
	old := Cue{Start: -1}
	if c.source != nil {
		o = copyObject(c.source.fields)
		old = c.source.original
	}
	if old.Start != c.Start || c.source == nil {
		delete(o, "time_ms")
		if c.Start >= 0 {
			o["timeMs"] = encoded(max(0, c.Start+s.offset))
		} else {
			o["timeMs"] = encoded(nil)
		}
	}
	if old.End != c.End {
		if c.End > 0 {
			o["endMs"] = encoded(max(0, c.End+s.offset))
		} else {
			delete(o, "endMs")
		}
	}
	if old.Start >= 0 && c.Start >= 0 && old.Start != c.Start {
		for _, k := range []string{"backgroundVocals", "romanizationWords"} {
			if v, ok := o[k]; ok {
				o[k] = shiftNested(v, c.Start-old.Start)
			}
		}
	}
	o["text"] = encoded(c.Text)
	if old.Translation != c.Translation {
		setText(o, "translation", c.Translation)
	}
	if old.Kana != c.Kana {
		setText(o, "kana", c.Kana)
	}
	if old.Roman != c.Roman {
		setText(o, "romanization", c.Roman)
		delete(o, "romanizationWords")
	}
	if old.Agent != c.Agent {
		setText(o, "agentId", c.Agent)
	}
	if old.AgentName != c.AgentName {
		setText(o, "agentName", c.AgentName)
	}
	if old.Part != c.Part {
		setText(o, "songPart", c.Part)
	}
	if old.Backing != c.Backing {
		var voices []rawObject
		_ = json.Unmarshal(o["backgroundVocals"], &voices)
		if c.Backing == "" {
			if len(voices) > 0 {
				voices = voices[1:]
			}
		} else {
			if len(voices) == 0 {
				voices = append(voices, rawObject{})
			}
			if voices[0] == nil {
				voices[0] = rawObject{}
			}
			if len(voices[0]["timeMs"]) == 0 {
				voices[0]["timeMs"] = o["timeMs"]
			}
			voices[0]["text"] = encoded(c.Backing)
			delete(voices[0], "words")
		}
		if len(voices) > 0 {
			o["backgroundVocals"] = encoded(voices)
		} else {
			delete(o, "backgroundVocals")
		}
	}
	if !slices.Equal(old.Words, c.Words) {
		var words []rawObject
		for _, w := range c.Words {
			words = append(words, s.writeWord(w))
		}
		if len(words) == 0 {
			delete(o, "words")
			delete(o, "wordTimingOrigin")
		} else {
			o["words"] = encoded(words)
		}
	}
	return o
}
func (s *Sheet) Echo() (string, error) {
	root := copyObject(s.root)
	if s.root == nil {
		root["schema"] = encoded("echo.lyrics")
		root["version"] = encoded(1)
		root["offsetMs"] = encoded(0)
		if s.Duration > 0 {
			root["durationSeconds"] = encoded(float64(s.Duration) / 1000)
		}
		setText(root, "title", tagValue(s.tags, "TITLE"))
		setText(root, "artist", strings.Join(s.tags["ARTIST"], " / "))
		setText(root, "album", tagValue(s.tags, "ALBUM"))
	}
	if len(s.Cues) > 2000 {
		return "", ErrEchoLimit
	}
	synced := false
	rows := make([]rawObject, 0, len(s.Cues))
	for i, c := range s.Cues {
		if c.Start >= 0 && c.Start+s.offset < 0 {
			return "", fmt.Errorf("第 %d 行早于 ECHO 的原始偏移，请先调整原稿偏移", i+1)
		}
		if c.Start >= 0 {
			synced = true
		}
		rows = append(rows, s.writeCue(c))
	}
	if synced {
		root["kind"] = encoded("synced")
	} else {
		root["kind"] = encoded("plain")
	}
	root["lines"] = encoded(rows)
	b, err := json.Marshal(root)
	if err != nil {
		return "", err
	}
	text := string(b)
	if err = validateEcho(text); err != nil {
		return "", err
	}
	return text, nil
}

// EchoParts retains the timeline and document metadata on every page.
// A single invalid cue is reported, never truncated or silently split.
func (s *Sheet) EchoParts(emit func([]byte) error) error {
	if _, err := s.Validate(EchoJSON); err != nil {
		return err
	}
	for first := 0; first < len(s.Cues); {
		size := min(2000, len(s.Cues)-first)
		for {
			page := *s
			page.Cues = s.Cues[first : first+size]
			text, err := page.Echo()
			if errors.Is(err, ErrEchoLimit) && size > 1 {
				size = (size + 1) / 2
				continue
			}
			if err != nil {
				return fmt.Errorf("第 %d 行开始的分卷 · %w", first+1, err)
			}
			if err = emit([]byte(text)); err != nil {
				return err
			}
			first += size
			break
		}
	}
	return nil
}
