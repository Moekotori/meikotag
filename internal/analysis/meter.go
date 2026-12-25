package analysis

import (
	"bytes"
	"math"
	"strconv"
	"strings"
)

type Loudness struct {
	Integrated, Peak, Range float64
	Momentary, Short        [1001]uint32
}

type meterLog struct {
	lines                                  meterLines
	data                                   Loudness
	summary, integrated, peak, lra, blocks bool
}

type meterLines struct {
	line     []byte
	overflow bool
}

func (m *meterLog) Write(p []byte) (int, error) {
	return m.lines.write(p, m.parse)
}

// Bound individual lines even when the input has very large metadata.
func (m *meterLines) write(p []byte, parse func(string)) (int, error) {
	n := len(p)
	for len(p) > 0 {
		part, rest, end := bytes.Cut(p, []byte{'\n'})
		if len(m.line)+len(part) > 4096 {
			m.overflow = true
		}
		if !m.overflow {
			m.line = append(m.line, part...)
		}
		if end {
			if !m.overflow {
				parse(strings.TrimSpace(string(m.line)))
			}
			m.line = m.line[:0]
			m.overflow = false
		}
		p = rest
	}
	return n, nil
}

func number(line, key string) (float64, bool) {
	_, s, ok := strings.Cut(line, key)
	if !ok {
		return 0, false
	}
	s, _, _ = strings.Cut(strings.TrimSpace(s), " ")
	f, e := strconv.ParseFloat(s, 64)
	return f, e == nil && !math.IsInf(f, 0) && !math.IsNaN(f)
}

func (m *meterLog) parse(line string) {
	if strings.HasPrefix(line, "[Parsed_ebur128_") {
		if strings.HasSuffix(line, "Summary:") {
			m.summary = true
			m.integrated, m.peak, m.lra = false, false, false
			return
		}
		t, ok := number(line, " t:")
		if !ok {
			return
		}
		add := func(key string, bins *[1001]uint32) bool {
			f, ok := number(line, key)
			if !ok || f <= -70 || f > 30 {
				return false
			}
			bins[int(math.Round((f+70)*10))]++
			return true
		}
		if t >= 0.399 && add(" M:", &m.data.Momentary) {
			m.blocks = true
		}
		if t >= 2.999 {
			add(" S:", &m.data.Short)
		}
		return
	}
	if !m.summary {
		return
	}
	switch {
	case strings.HasPrefix(line, "I:"):
		m.data.Integrated, m.integrated = number(line, "I:")
	case strings.HasPrefix(line, "LRA:"):
		m.data.Range, m.lra = number(line, "LRA:")
	case strings.HasPrefix(line, "Peak:"):
		db, ok := number(line, "Peak:")
		m.peak = ok && db <= 30
		m.data.Peak = math.Pow(10, db/20)
	}
}

func (m *meterLog) result() *Loudness {
	v := &m.data
	if !m.blocks || !m.integrated || !m.peak || !m.lra || v.Integrated <= -70 || v.Integrated > 30 || v.Peak <= 0 || v.Range < 0 {
		return nil
	}
	return v
}
