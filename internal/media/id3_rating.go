package media

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"strconv"
)

// POPM counters are variable-length, big-endian and owned by a specific
// player. Only the single rating octet may change on a scalar edit.
func ratingOffset(payload []byte) int {
	pos := bytes.IndexByte(payload, 0) + 1
	if pos == 0 || pos >= len(payload) {
		return -1
	}
	return pos
}
func displayRating(n byte) string { return strconv.FormatFloat(float64(n)/255, 'f', -1, 64) }
func popmDescription(b []byte) string {
	pos := ratingOffset(b)
	if pos < 0 {
		return "评分帧不完整"
	}
	plays := b[pos+1:]
	count := "未记录"
	if len(plays) > 8 {
		count = fmt.Sprintf("0x%x…（%d 字节）", plays[:8], len(plays))
	} else if len(plays) > 0 {
		var n uint64
		for _, x := range plays {
			n = n<<8 | uint64(x)
		}
		count = strconv.FormatUint(n, 10)
	}
	return fmt.Sprintf("%s · %d/255 · 播放 %s", decodeText(0, b[:pos-1]), b[pos], count)
}
func parseRating(values []string) (byte, error) {
	if len(values) == 1 {
		if n, e := strconv.ParseFloat(values[0], 64); e == nil && n >= 0 && n <= 1 {
			return byte(math.Round(n * 255)), nil
		}
	}
	return 0, errors.New("POPM 评分请输入 0 到 1，清除评分可设为 0 以保留账户及播放计数")
}
func normalizeRating(r Record, p Patch) (Patch, error) {
	vs, ok := p.Tags["RATING"]
	if !ok || p.id3Target != 0 || r.popmCount == 0 {
		return p, nil
	}
	if r.popmCount != 1 || len(r.Tags["RATING"]) != 1 {
		return p, errors.New("存在多份或无法识别的 POPM 评分，请在物理标签中核对账户")
	}
	n, err := parseRating(vs)
	if err != nil {
		return p, err
	}
	p.Tags = maps.Clone(p.Tags)
	p.Tags["RATING"] = []string{displayRating(n)}
	return p, nil
}
