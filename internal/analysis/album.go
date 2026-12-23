package analysis

import (
	"errors"
	"math"
)

// AlbumMeter pools the 400 ms block histograms. Each block contributes its
// energy once, regardless of track order, length or its individual gate.
type AlbumMeter struct {
	blocks [1001]uint64
	peak   float64
}

func (m *AlbumMeter) Add(v *Loudness) error {
	if v == nil || !(v.Integrated > -70 && v.Integrated <= 30 && v.Peak > 0 && v.Peak <= math.Pow(10, 30.0/20)) {
		return errors.New("未获得有效响度，音频可能过短或为静音")
	}
	any := false
	for i, n := range v.Momentary {
		m.blocks[i] += uint64(n)
		any = any || n != 0
	}
	if !any {
		return errors.New("没有可用于响度计算的测量块")
	}
	m.peak = max(m.peak, v.Peak)
	return nil
}

func (m *AlbumMeter) Result() (integrated, peak float64, err error) {
	// Values in the histogram already include the BS.1770 calibration offset
	// and have passed the absolute -70 LUFS gate. A second, relative gate
	// excludes blocks more than 10 LU below the ungated energy average.
	loudness := func(threshold float64) float64 {
		var count uint64
		var sum float64
		for i, n := range m.blocks {
			if n == 0 {
				continue
			}
			lu := float64(i)/10 - 70
			if lu > threshold {
				sum += float64(n) * math.Pow(10, lu/10)
				count += n
			}
		}
		if count == 0 {
			return math.Inf(-1)
		}
		return 10 * math.Log10(sum/float64(count))
	}
	integrated = loudness(loudness(-70) - 10)
	if math.IsInf(integrated, 0) || math.IsNaN(integrated) || m.peak <= 0 {
		return 0, 0, errors.New("整专测量未完成")
	}
	return integrated, m.peak, nil
}
