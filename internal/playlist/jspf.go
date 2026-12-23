package playlist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Walk only playlist.track[].location[] as local URIs. Titles, links,
// extension objects and whitespace outside matched strings are opaque.
func (r *rewrite) jspf(ctx context.Context) error {
	d := json.NewDecoder(bytes.NewReader(r.data))
	d.UseNumber()
	invalid := errors.New("JSPF 歌单结构异常")
	const (
		opaque = iota
		root
		list
		tracks
		track
		locations
		location
	)
	var walk func(int, int) error
	walk = func(level, depth int) error {
		if depth > 128 {
			return invalid
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		at := int(d.InputOffset())
		t, e := d.Token()
		if e != nil {
			return invalid
		}
		if (level == root || level == list || level == track) && t != json.Delim('{') || level == tracks && t != json.Delim('[') {
			return invalid
		}
		if level == location || level == locations && t != json.Delim('[') {
			ref, ok := t.(string)
			if !ok || strings.ContainsAny(ref, "\x00\ufffd") {
				return invalid
			}
			value, ok := r.reference(ref, fileURI)
			if !ok {
				return nil
			}
			end := int(d.InputOffset())
			start := bytes.IndexByte(r.data[at:end], '"')
			if start < 0 {
				return invalid
			}
			var out bytes.Buffer
			enc := json.NewEncoder(&out)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(value); err != nil {
				return err
			}
			return r.replace(at+start, end, strings.TrimSuffix(out.String(), "\n"))
		}
		switch t {
		case json.Delim('{'):
			seen := false
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return invalid
				}
				next := opaque
				switch {
				case level == root && k == "playlist":
					next = list
				case level == list && k == "track":
					next = tracks
				case level == track && k == "location":
					next = locations
				}
				if next != opaque {
					if seen {
						return invalid
					}
					seen = true
				}
				if e = walk(next, depth+1); e != nil {
					return e
				}
			}
			if level == root && !seen {
				return invalid
			}
		case json.Delim('['):
			next := opaque
			switch level {
			case tracks:
				next = track
			case locations:
				next = location
			}
			for d.More() {
				if e := walk(next, depth+1); e != nil {
					return e
				}
			}
		default:
			return nil
		}
		if _, e := d.Token(); e != nil {
			return invalid
		}
		return nil
	}
	if e := walk(root, 0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return invalid
	}
	return nil
}
