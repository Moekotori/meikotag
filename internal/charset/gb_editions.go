package charset

import (
	"encoding/binary"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// Explicit editions use reversible GB 18030 mappings. Keep the established
// unversioned web decoder for automatic scoring. These ranges are the
// differences between x/text and GB18030:2022 measured with libiconv 1.18
// over all 23,940 two-byte positions and the 39,420 BMP four-byte positions.
var gbRanges = [...]struct {
	first, last uint32
	start       rune
}{
	{0xa140, 0xa17e, 0xe4c6}, {0xa180, 0xa1a0, 0xe505}, {0xa240, 0xa27e, 0xe526},
	{0xa280, 0xa2a0, 0xe565}, {0xa2ab, 0xa2b0, 0xe766}, {0xa2e4, 0xa2e4, 0xe76d},
	{0xa2ef, 0xa2f0, 0xe76e}, {0xa2fd, 0xa2fe, 0xe770}, {0xa340, 0xa37e, 0xe586},
	{0xa380, 0xa3a0, 0xe5c5}, {0xa440, 0xa47e, 0xe5e6}, {0xa480, 0xa4a0, 0xe625},
	{0xa4f4, 0xa4fe, 0xe772}, {0xa540, 0xa57e, 0xe646}, {0xa580, 0xa5a0, 0xe685},
	{0xa5f7, 0xa5fe, 0xe77d}, {0xa640, 0xa67e, 0xe6a6}, {0xa680, 0xa6a0, 0xe6e5},
	{0xa6b9, 0xa6c0, 0xe785}, {0xa6d9, 0xa6d9, 0xfe10}, {0xa6da, 0xa6da, 0xfe12},
	{0xa6db, 0xa6db, 0xfe11}, {0xa6dc, 0xa6df, 0xfe13}, {0xa6ec, 0xa6ed, 0xfe17},
	{0xa6f3, 0xa6f3, 0xfe19}, {0xa6f6, 0xa6fe, 0xe797}, {0xa740, 0xa77e, 0xe706},
	{0xa780, 0xa7a0, 0xe745}, {0xa7c2, 0xa7d0, 0xe7a0}, {0xa7f2, 0xa7fe, 0xe7af},
	{0xa896, 0xa8a0, 0xe7bc}, {0xa8bc, 0xa8bc, 0x1e3f}, {0xa8c1, 0xa8c4, 0xe7c9},
	{0xa8ea, 0xa8fe, 0xe7cd}, {0xa958, 0xa958, 0xe7e2}, {0xa95b, 0xa95b, 0xe7e3},
	{0xa95d, 0xa95f, 0xe7e4}, {0xa997, 0xa9a3, 0xe7f4}, {0xa9f0, 0xa9fe, 0xe801},
	{0xaaa1, 0xaafe, 0xe000}, {0xaba1, 0xabfe, 0xe05e}, {0xaca1, 0xacfe, 0xe0bc},
	{0xada1, 0xadfe, 0xe11a}, {0xaea1, 0xaefe, 0xe178}, {0xafa1, 0xaffe, 0xe1d6},
	{0xd7fa, 0xd7fe, 0xe810}, {0xf8a1, 0xf8fe, 0xe234}, {0xf9a1, 0xf9fe, 0xe292},
	{0xfaa1, 0xfafe, 0xe2f0}, {0xfba1, 0xfbfe, 0xe34e}, {0xfca1, 0xfcfe, 0xe3ac},
	{0xfda1, 0xfdfe, 0xe40a}, {0xfe51, 0xfe53, 0xe816}, {0xfe59, 0xfe59, 0x9fb4},
	{0xfe61, 0xfe61, 0x9fb5}, {0xfe66, 0xfe67, 0x9fb6}, {0xfe6c, 0xfe6c, 0xe831},
	{0xfe6d, 0xfe6d, 0x9fb8}, {0xfe76, 0xfe76, 0xe83b}, {0xfe7e, 0xfe7e, 0x9fb9},
	{0xfe90, 0xfe90, 0x9fba}, {0xfe91, 0xfe91, 0xe855}, {0xfea0, 0xfea0, 0x9fbb},
	{0xfea1, 0xfefe, 0xe468}, {0x8135f437, 0x8135f437, 0xe7c7}, {0x82359037, 0x82359037, 0xe81e},
	{0x82359038, 0x82359038, 0xe826}, {0x82359039, 0x82359039, 0xe82b}, {0x82359130, 0x82359130, 0xe82c},
	{0x82359131, 0x82359131, 0xe832}, {0x82359132, 0x82359132, 0xe843}, {0x82359133, 0x82359133, 0xe854},
	{0x82359134, 0x82359134, 0xe864}, {0x84318236, 0x84318236, 0xe78d}, {0x84318237, 0x84318237, 0xe78f},
	{0x84318238, 0x84318238, 0xe78e}, {0x84318239, 0x84318239, 0xe790}, {0x84318330, 0x84318335, 0xe791},
}

func gbEdition(year int) recordCodec {
	build := sync.OnceValues(func() (map[uint32]rune, map[rune]uint32) {
		chars := make(map[uint32]rune, 2100)
		for _, span := range gbRanges {
			for code := span.first; code <= span.last; code++ {
				chars[code] = span.start + rune(code-span.first)
			}
		}
		if year < 2022 {
			// Restore the private-use positions. The base decoder already
			// maps their four-byte counterparts to punctuation and Han.
			for _, pair := range [...][2]uint32{
				{0xa6d9, 0x84318236}, {0xa6da, 0x84318238}, {0xa6db, 0x84318237},
				{0xa6dc, 0x84318239}, {0xa6dd, 0x84318330}, {0xa6de, 0x84318331},
				{0xa6df, 0x84318332}, {0xa6ec, 0x84318333}, {0xa6ed, 0x84318334}, {0xa6f3, 0x84318335},
				{0xfe59, 0x82359037}, {0xfe61, 0x82359038}, {0xfe66, 0x82359039}, {0xfe67, 0x82359130},
				{0xfe6d, 0x82359131}, {0xfe7e, 0x82359132}, {0xfe90, 0x82359133}, {0xfea0, 0x82359134},
			} {
				chars[pair[0]] = chars[pair[1]]
				delete(chars, pair[1])
			}
		}
		if year == 2000 {
			chars[0xa8bc] = 0xe7c7
			delete(chars, 0x8135f437)
		}
		codes := make(map[rune]uint32, len(chars))
		for n, r := range chars {
			codes[r] = n
		}
		return chars, codes
	})
	decode := func(src []byte) ([]byte, error) {
		chars, _ := build()
		d := simplifiedchinese.GB18030.NewDecoder()
		dst := make([]byte, 0, len(src))
		start := 0
		for i := 0; i < len(src); {
			if src[i] < 128 {
				i++
				continue
			}
			n, code := gbUnit(src[i:])
			if n == 0 {
				return nil, ErrInvalid
			}
			if r, ok := chars[code]; ok {
				if i > start {
					var e error
					dst, _, e = transform.Append(d, dst, src[start:i])
					if e != nil {
						return nil, e
					}
				}
				dst = utf8.AppendRune(dst, r)
				start = i + n
			}
			i += n
		}
		dst, _, err := transform.Append(d, dst, src[start:])
		return dst, err
	}
	encode := func(src []byte) ([]byte, error) {
		_, codes := build()
		e := simplifiedchinese.GB18030.NewEncoder()
		dst := make([]byte, 0, len(src))
		start := 0
		for i := 0; i < len(src); {
			r, n := utf8.DecodeRune(src[i:])
			if r == utf8.RuneError && n == 1 {
				return nil, ErrInvalid
			}
			if code, ok := codes[r]; ok {
				if i > start {
					var err error
					dst, _, err = transform.Append(e, dst, src[start:i])
					if err != nil {
						return nil, err
					}
				}
				if code <= 65535 {
					dst = binary.BigEndian.AppendUint16(dst, uint16(code))
				} else {
					dst = binary.BigEndian.AppendUint32(dst, code)
				}
				start = i + n
			}
			i += n
		}
		dst, _, err := transform.Append(e, dst, src[start:])
		return dst, err
	}
	return recordCodec{decode, encode}
}

func gbUnit(b []byte) (int, uint32) {
	if len(b) < 2 || b[0] < 0x81 || b[0] > 0xfe {
		return 0, 0
	}
	if b[1] >= 0x40 && b[1] <= 0xfe && b[1] != 0x7f {
		return 2, uint32(binary.BigEndian.Uint16(b))
	}
	if len(b) < 4 || b[1] < '0' || b[1] > '9' || b[2] < 0x81 || b[2] > 0xfe || b[3] < '0' || b[3] > '9' {
		return 0, 0
	}
	pos := ((int(b[0]-0x81)*10+int(b[1]-'0'))*126+int(b[2]-0x81))*10 + int(b[3]-'0')
	if pos >= 39420 && pos < 189000 || pos > 1237575 {
		return 0, 0
	}
	return 4, binary.BigEndian.Uint32(b)
}
