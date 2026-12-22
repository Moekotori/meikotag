package lyrics

import (
	"bytes"
	"strings"

	"meikotag/internal/lazyregexp"
)

// Without a BOM require a run of printable ASCII code units (typically a
// timestamp or XML declaration) on one byte boundary. A stray NUL in a
// binary file, or a single CJK word, is not enough to guess a byte order.
func looksUTF16(b []byte, zero int) bool {
	if len(b) < 12 || len(b)%2 != 0 {
		return false
	}
	b = b[:min(4096, len(b))]
	if bytes.IndexByte(b, 0) < 0 {
		return false
	}
	run := 0
	for i := 0; i < len(b); i += 2 {
		c := b[i+1-zero]
		if b[i+zero] == 0 && (c >= 32 && c <= 126 || c == '\t' || c == '\r' || c == '\n') {
			run++
			if run >= 6 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

var xmlEncoding = lazyregexp.New(`(?i)\sencoding\s*=\s*["']([a-z][a-z0-9._-]*)["']`)

// Text files are always written in UTF-8. Only change the XML declaration
// in the exported copy, not encoding fields or markup in the editable text.
func UTF8Text(text string) string {
	prefix := strings.TrimLeft(text, "\ufeff \t\r\n")
	if !strings.HasPrefix(prefix, "<?xml ") && !strings.HasPrefix(prefix, "<?xml\n") && !strings.HasPrefix(prefix, "<?xml\t") {
		return text
	}
	end := strings.Index(prefix, "?>")
	if end < 0 {
		return text
	}
	m := xmlEncoding.FindStringSubmatchIndex(prefix[:end])
	if m == nil || strings.EqualFold(prefix[m[2]:m[3]], "utf-8") {
		return text
	}
	return text[:len(text)-len(prefix)+m[2]] + "UTF-8" + prefix[m[3]:]
}
