package analysis

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
)

// TrackFeatures uses the same bounded PCM stream for onset and harmonic
// analysis. Confidence is a ranking heuristic, not a calibrated probability.
type TrackFeatures struct {
	BPM, TempoConfidence float64
	Key                  string
	KeyConfidence        float64
}

func AnalyzeTrack(ctx context.Context, decoder, path string, tempo, key bool) (TrackFeatures, error) {
	if !tempo && !key {
		return TrackFeatures{}, errors.New("请选择 BPM 或调性")
	}
	var analyzer *keyAnalyzer
	if key {
		analyzer = &keyAnalyzer{}
	}
	r, err := decodeMeasure(ctx, decoder, path, tempo, false, analyzer)
	if err != nil {
		return TrackFeatures{}, err
	}
	v := TrackFeatures{BPM: r.BPM, TempoConfidence: r.Confidence}
	if analyzer != nil {
		v.Key, v.KeyConfidence = analyzer.estimate()
	}
	return v, ctx.Err()
}

const fftSize = 4096

type keyAnalyzer struct {
	raw                  [fftSize * 2]byte
	used, frames, voiced int
	spec                 [fftSize]complex128
	hist                 [12]float64
}

func (a *keyAnalyzer) Write(data []byte) (int, error) {
	n := len(data)
	for len(data) > 0 && a.frames < 90*8000/fftSize {
		k := copy(a.raw[a.used:], data)
		data = data[k:]
		a.used += k
		if a.used == len(a.raw) {
			a.analyze()
			a.used = 0
			a.frames++
		}
	}
	return n, nil
}

// Hann window and an in-place radix-2 FFT. At 8 kHz each bin spans
// 1.95 Hz. Interpolate local maxima before folding octaves together.
func (a *keyAnalyzer) analyze() {
	x := a.spec[:]
	j := 0
	for i := range x {
		sample := float64(int16(binary.LittleEndian.Uint16(a.raw[i*2:])))
		x[j] = complex(sample*(.5-.5*math.Cos(2*math.Pi*float64(i)/fftSize)), 0)
		bit := fftSize / 2
		for bit > 0 && j&bit != 0 {
			j -= bit
			bit >>= 1
		}
		j += bit
	}
	for width := 2; width <= fftSize; width *= 2 {
		s, c := math.Sincos(-2 * math.Pi / float64(width))
		rot := complex(c, s)
		for start := 0; start < fftSize; start += width {
			w := complex(1, 0)
			for i := start; i < start+width/2; i++ {
				z := w * x[i+width/2]
				x[i], x[i+width/2] = x[i]+z, x[i]-z
				w *= rot
			}
		}
	}
	const low, high = 30, 1024
	var mag [high + 2]float64
	var peak float64
	for i := low - 1; i <= high+1; i++ {
		mag[i] = math.Hypot(real(x[i]), imag(x[i]))
		peak = max(peak, mag[i])
	}
	if peak < fftSize*3 {
		return
	}
	var chroma [12]float64
	var mass float64
	for i := low; i <= high; i++ {
		l, m, r := mag[i-1], mag[i], mag[i+1]
		if m < peak*.075 || m <= l || m <= r {
			continue
		}
		hz := (float64(i) + .5*(r-l)/(2*m-l-r)) * (8000.0 / fftSize)
		n := 69 + 12*math.Log2(hz/440)
		nearest := math.Round(n)
		w := math.Pow(m/peak, .7) * (1 - 1.5*math.Abs(n-nearest)) / math.Sqrt(1+hz/500)
		chroma[int(nearest)%12] += w
		mass += w
	}
	if mass <= 0 {
		return
	}
	for i, v := range chroma {
		a.hist[i] += v / mass
	}
	a.voiced++
}

// Compare the recording's pitch-class distribution with rotations of
// major and minor tonal profiles. Reject flat spectra and isolated tones.
func (a *keyAnalyzer) estimate() (string, float64) {
	if a.voiced < 8 || a.voiced*6 < a.frames {
		return "", 0
	}
	var peak, energy float64
	for _, v := range a.hist {
		peak = max(peak, v)
		d := v - float64(a.voiced)/12
		energy += d * d
	}
	active := 0
	for _, v := range a.hist {
		if v > peak*.15 {
			active++
		}
	}
	if active < 3 || energy < .0025*float64(a.voiced*a.voiced) {
		return "", 0
	}
	names := [12]string{"C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"}
	profiles := [2][12]float64{{6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88}, {6.33, 2.68, 3.52, 5.38, 2.6, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17}}
	best, second, key := -2., -2., ""
	for mode, profile := range profiles {
		var avg, norm float64
		for _, v := range profile {
			avg += v / 12
		}
		for j, v := range profile {
			profile[j] = v - avg
			norm += profile[j] * profile[j]
		}
		for root := range 12 {
			var score float64
			for i, w := range profile {
				score += w * a.hist[(root+i)%12]
			}
			score /= math.Sqrt(norm * energy)
			if score > best {
				best, second = score, best
				key = names[root]
				if mode == 1 {
					key += "m"
				}
			} else {
				second = max(second, score)
			}
		}
	}
	if best < .42 {
		return "", 0
	}
	confidence := min(1., best*.64+min(.36, (best-second)*2.4))
	if best-second < .055 || a.voiced < 20 {
		confidence = min(.64, confidence)
	}
	return key, confidence
}
