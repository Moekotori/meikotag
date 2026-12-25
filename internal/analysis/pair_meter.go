package analysis

import (
	"math"
	"strconv"
	"strings"
)

// Named filters identify each 100 ms frame. FFmpeg prints a single
// multi-line summary per filter, with the name only on the first line.
type pairMeter struct {
	lines   meterLines
	meters  [2]meterLog
	values  [2]int
	summary *meterLog
	invalid bool
}

func (p *pairMeter) Write(b []byte) (int, error) {
	return p.lines.write(b, p.parse)
}

func (p *pairMeter) parse(line string) {
	if p.invalid || line == "" {
		return
	}
	var m *meterLog
	switch {
	case strings.HasPrefix(line, "[ametadata@mt0 @ "):
		p.frame(0, line)
		return
	case strings.HasPrefix(line, "[ametadata@mt1 @ "):
		p.frame(1, line)
		return
	case strings.HasPrefix(line, "[ebur128@mt0 @ "):
		m = &p.meters[0]
	case strings.HasPrefix(line, "[ebur128@mt1 @ "):
		m = &p.meters[1]
	}
	if m != nil {
		if p.summary != nil || m.summary || !strings.HasSuffix(line, "Summary:") {
			p.invalid = true
			return
		}
		m.summary = true
		p.summary = m
		return
	}
	if m = p.summary; m != nil {
		// An interrupted or ambiguous summary must never reach the catalog.
		if strings.HasPrefix(line, "[") || m.integrated && strings.HasPrefix(line, "I:") || m.lra && strings.HasPrefix(line, "LRA:") {
			p.invalid = true
			return
		}
		m.parse(line)
		if strings.HasPrefix(line, "Peak:") {
			p.summary = nil
		}
	}
}

// Each 100 ms frame has an M and an S value, in that order. Check both
// sequence numbers to reject a lost block rather than caching a partial run.
func (p *pairMeter) frame(i int, line string) {
	m := &p.meters[i]
	_, text, ok := strings.Cut(line, "] ")
	if !ok || p.summary != nil || m.summary {
		p.invalid = true
		return
	}
	n := p.values[i]
	if s, ok := strings.CutPrefix(text, "frame:"); ok {
		index, _, _ := strings.Cut(s, " ")
		v, err := strconv.Atoi(index)
		p.invalid = err != nil || v != n/2
		return
	}
	key, bins, start := "lavfi.r128.M=", &m.data.Momentary, 3
	if n%2 != 0 {
		key, bins, start = "lavfi.r128.S=", &m.data.Short, 29
	}
	v, ok := number(text, key)
	if !ok || !strings.HasPrefix(text, key) {
		p.invalid = true
		return
	}
	p.values[i]++
	if bin := int(math.Round((v + 70) * 10)); n/2 >= start && bin > 0 && bin < len(bins) {
		bins[bin]++
		if n%2 == 0 {
			m.blocks = true
		}
	}
}

func (p *pairMeter) complete() bool {
	for i, n := range p.values {
		m := &p.meters[i]
		if n == 0 || n%2 != 0 || !m.summary || !m.integrated || !m.lra || m.blocks && !m.peak {
			return false
		}
	}
	return !p.invalid && p.summary == nil
}
