package charset

import (
	"bytes"
	"strings"

	"meikotag/internal/lazyregexp"
)

var (
	xmlCharset  = lazyregexp.New("(?i)\\sencoding\\s*=\\s*[\"']([a-z0-9._-]+)[\"']")
	metaCharset = lazyregexp.New("(?i)<meta\\s[^>]*?\\bcharset\\s*=\\s*[\"']?([a-z0-9._-]+)")
)

// Only accept declarations in a document header, never arbitrary references
// to codecs in the lyrics, comments, or file names.
func declaration(b []byte) string {
	head := bytes.TrimLeft(b[:min(4096, len(b))], " \t\r\n")
	if len(head) < 5 {
		return ""
	}
	if head[0] == '#' {
		line, rest, _ := bytes.Cut(head, []byte("\n"))
		if bytes.EqualFold(bytes.TrimSpace(line), []byte("#EXTM3U")) {
			line, _, _ = bytes.Cut(rest, []byte("\n"))
		}
		if k, v, ok := bytes.Cut(line, []byte(":")); ok && bytes.EqualFold(k, []byte("#EXTENC")) {
			return string(bytes.TrimSpace(v))
		}
	}
	if head[0] != '<' {
		return ""
	}
	if bytes.EqualFold(head[:5], []byte("<?xml")) {
		if v, _, ok := bytes.Cut(head, []byte("?>")); ok {
			if m := xmlCharset.FindStringSubmatch(string(v)); m != nil {
				return m[1]
			}
		}
	}
	if bytes.EqualFold(head[:5], []byte("<sami")) || bytes.EqualFold(head[:5], []byte("<html")) {
		if m := metaCharset.FindStringSubmatch(string(head)); m != nil {
			return m[1]
		}
	}
	return ""
}

// UTF8Header changes only an actual declaration in an exported UTF-8 copy.
func UTF8Header(text string) string {
	prefix := strings.TrimLeft(text, "\ufeff \t\r\n")
	if len(prefix) < 5 {
		return text
	}
	var m []int
	switch {
	case strings.EqualFold(prefix[:5], "<?xml"):
		if end := strings.Index(prefix, "?>"); end >= 0 {
			m = xmlCharset.FindStringSubmatchIndex(prefix[:end])
		}
	case strings.EqualFold(prefix[:5], "<sami"), strings.EqualFold(prefix[:5], "<html"):
		m = metaCharset.FindStringSubmatchIndex(prefix[:min(4096, len(prefix))])
	}
	if m == nil || strings.EqualFold(prefix[m[2]:m[3]], "utf-8") {
		return text
	}
	return text[:len(text)-len(prefix)+m[2]] + "UTF-8" + prefix[m[3]:]
}
