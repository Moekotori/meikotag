package charset

import (
	"golang.org/x/text/encoding"
	"golang.org/x/text/transform"
)

// Stateful system codecs and shifted Unicode encodings need to see a
// complete record. The caller owns the document limit. Keep state per
// transformer, never on the shared codec or in the catalog.
type conversion func([]byte) ([]byte, error)
type recordCodec struct{ decode, encode conversion }

func (c recordCodec) NewDecoder() *encoding.Decoder {
	return &encoding.Decoder{Transformer: &recordTransform{convert: c.decode}}
}
func (c recordCodec) NewEncoder() *encoding.Encoder {
	return &encoding.Encoder{Transformer: &recordTransform{convert: c.encode}}
}

type recordTransform struct {
	convert        conversion
	input, pending []byte
}

func (t *recordTransform) Reset() { t.input, t.pending = nil, nil }

func (t *recordTransform) Transform(dst, src []byte, atEOF bool) (nDst, nSrc int, err error) {
	if len(t.pending) == 0 {
		if len(src) > (64<<20)-len(t.input) {
			t.Reset()
			return 0, 0, ErrTooLarge
		}
		if !atEOF || len(t.input) > 0 {
			t.input = append(t.input, src...)
			if !atEOF {
				return 0, len(src), nil
			}
			src, nSrc = t.input, len(src)
			t.input = nil
		} else {
			nSrc = len(src)
		}
		if len(src) == 0 {
			return 0, nSrc, nil
		}
		t.pending, err = t.convert(src)
		if err != nil {
			t.pending = nil
			return 0, 0, err
		}
	}
	nDst = copy(dst, t.pending)
	t.pending = t.pending[nDst:]
	if len(t.pending) > 0 {
		return nDst, nSrc, transform.ErrShortDst
	}
	t.pending = nil
	return nDst, nSrc, nil
}
