package analysis

import (
	"encoding/binary"
	"math"
)

// 10 ms windows of mono 8 kHz PCM. Track positive changes in energy
// and first differences so bass hits and high-frequency attacks both vote.
type pulse struct {
	block             [160]byte
	used              int
	prev, level, high float64
	onset             []float64
}

func (p *pulse) Write(b []byte) (int, error) {
	const maxOnsets = 9000
	n := len(b)
	if p.onset == nil && n > 0 {
		p.onset = make([]float64, 0, maxOnsets)
	}
	for len(b) > 0 && len(p.onset) < maxOnsets {
		k := copy(p.block[p.used:], b)
		b = b[k:]
		p.used += k
		if p.used < len(p.block) {
			break
		}
		p.used = 0
		var level, high float64
		for i := 0; i < len(p.block); i += 2 {
			x := float64(int16(binary.LittleEndian.Uint16(p.block[i:])))
			delta := x - p.prev
			p.prev = x
			level += x * x
			high += delta * delta
		}
		level, high = math.Sqrt(level), math.Sqrt(high)
		flux := max(0, level-p.level*1.04) + max(0, high-p.high*1.04)
		p.level, p.high = level, high
		p.onset = append(p.onset, math.Sqrt(flux))
	}
	return n, nil
}

func (p *pulse) estimate() (float64, float64, float64) {
	x := p.onset
	if len(x) < 1000 {
		return 0, 0, 0
	}
	var average float64
	for _, v := range x {
		average += v
	}
	average /= float64(len(x))
	// Smooth small timing deviations while suppressing the continuous floor.
	var energy float64
	for i := range x {
		x[i] = max(0, x[i]-average*1.35)
		energy += x[i] * x[i]
	}
	if energy < 1e4 {
		return 0, 0, 0
	}
	prev := 0.
	for i := 0; i < len(x)-1; i++ {
		v := x[i]
		x[i] = (prev + 2*v + x[i+1]) / 4
		prev = v
	}
	// Normalize each lag over its actual overlap. Reward the fundamental
	// over half-time and isolated subdivisions by checking four successive beats.
	var corr [405]float64
	// Grow the overlap by one sample per lag. Reuse both sums of
	// squares rather than recalculating them for every dot product.
	var aa, bb float64
	for i, v := range x[:len(x)-len(corr)] {
		aa += v * v
		bb += x[i+len(corr)] * x[i+len(corr)]
	}
	for k := len(corr) - 1; k > 0; k-- {
		v := x[len(x)-k-1]
		aa += v * v
		bb += x[k] * x[k]
		if aa*bb > 0 {
			corr[k] = overlapDot(x, x[k:]) / math.Sqrt(aa*bb)
		}
	}
	at := func(lag float64) float64 {
		i := int(lag)
		return corr[i] + (lag-float64(i))*(corr[i+1]-corr[i])
	}
	best, period := 0., 0.
	var scores [1001]float64
	for j := 250; j <= 1000; j++ {
		lag := float64(j) / 10
		score := 0.5*at(lag) + 0.25*at(2*lag) + 0.15*at(3*lag) + 0.10*at(4*lag)
		scores[j] = score
		if score > best {
			best, period = score, lag
		}
	}
	if best < 0.28 {
		return 0, 0, 0
	}
	// A fractional period can correlate slightly less than its exact
	// integer multiple. Prefer the faster pulse only with similar support.
	for j := 250; j <= int(period*5)+3; j++ {
		ratio := period * 10 / float64(j)
		if math.Abs(ratio-math.Round(ratio)) < .025 && scores[j] >= best*.87 && scores[j] >= scores[j-1] && scores[j] >= scores[j+1] {
			period, best = float64(j)/10, scores[j]
			break
		}
	}
	// Refine against distant peaks to avoid accumulating phase drift.
	total, weight := 0., 0.
	for multiple := 1; multiple <= int(400/period); multiple++ {
		i := int(math.Round(float64(multiple) * period))
		for j, end := i-2, i+2; j <= end; j++ {
			if corr[j] > corr[i] {
				i = j
			}
		}
		if corr[i] < 0.2 {
			continue
		}
		d := 2*corr[i] - corr[i-1] - corr[i+1]
		shift := 0.
		if d > 0 {
			shift = max(-0.5, min(0.5, (corr[i+1]-corr[i-1])/(2*d)))
		}
		w := corr[i] * float64(multiple)
		total += (float64(i) + shift) * w / float64(multiple)
		weight += w
	}
	if weight == 0 {
		return 0, 0, 0
	}
	period = total / weight
	var phase [128]float64
	var sum float64
	for i, v := range x {
		phase[int(math.Round(math.Mod(float64(i)/period, 1)*128))%128] += v
		sum += v
	}
	aligned, offset := 0., 0.
	for i := range phase {
		var score float64
		for j := -10; j <= 10; j++ {
			score += phase[(i+j+128)%128] * (1 - math.Abs(float64(j))/11)
		}
		if score > aligned {
			aligned, offset = score, float64(i)*period*10/128
		}
	}
	bpm := 6000 / period
	confidence := min(1, 0.38+0.6*best+0.25*aligned/sum)
	if confidence < 0.68 || bpm < 59 || bpm > 241 {
		return 0, 0, 0
	}
	return math.Round(bpm*10) / 10, confidence, math.Round(offset)
}

func overlapDot(x, y []float64) float64 {
	x = x[:len(y)]
	var a, b, c, d float64
	for len(y) >= 4 {
		a += x[0] * y[0]
		b += x[1] * y[1]
		c += x[2] * y[2]
		d += x[3] * y[3]
		x, y = x[4:], y[4:]
	}
	for i, v := range y {
		a += x[i] * v
	}
	return a + b + c + d
}
