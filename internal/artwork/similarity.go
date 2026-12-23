package artwork

import "image"

// Signature compares small grids of averaged colours, including alpha.
// It is a hint for the preview, never an identity or a deletion criterion.
type Signature struct {
	grid          [16 * 16 * 4]byte
	width, height int
}

func SignatureOf(src *image.RGBA) Signature {
	if src == nil {
		return Signature{}
	}
	b := src.Bounds()
	sig := Signature{width: b.Dx(), height: b.Dy()}
	if sig.width == 0 || sig.height == 0 {
		return Signature{}
	}
	for y := range 16 {
		y0, y1 := y*b.Dy()/16, (y+1)*b.Dy()/16
		for x := range 16 {
			x0, x1 := x*b.Dx()/16, (x+1)*b.Dx()/16
			var values [4]int
			for j := y0; j < max(y0+1, y1); j++ {
				for i := x0; i < max(x0+1, x1); i++ {
					off := j*src.Stride + i*4
					for k, v := range src.Pix[off : off+4] {
						values[k] += int(v)
					}
				}
			}
			for k, v := range values {
				sig.grid[(y*16+x)*4+k] = byte(v / (max(1, y1-y0) * max(1, x1-x0)))
			}
		}
	}
	return sig
}

func (a Signature) Similar(b Signature) bool {
	x, y := a.width*b.height, b.width*a.height
	if x == 0 || y == 0 || max(x, y)*100 > min(x, y)*108 {
		return false
	}
	sum := 0
	for i, v := range a.grid {
		d := int(v) - int(b.grid[i])
		sum += d * d
	}
	return sum <= len(a.grid)*13*13
}
