package lyrics

import (
	"slices"
	"strings"
	"testing"
)

func TestLineStartsMatchFullParse(t *testing.T) {
	for _, raw := range []string{
		"[ti:测试]\r\n[00:00.123][00:09.84]一行\n[00:04.12]二行\n[00:09.840]译文",
		"[offset:+500]\n[00:00.050]start\n[02:35.500]end",
		"[offset:-300]\n[09:58.12]late",
		"[00:01.23]a [01:32.45]b",
		"[0:01:2]a\n[12:15]b\n[12:95.15]bad",
		"[00:01.12]<00:01.150>逐<00:02.200>字",
		"[120,230](120,230,0)字",
		"1\n00:00:01,030 --> 00:00:02,340\nText",
		"无时间轴\n纯文本",
	} {
		var want []int64
		for _, line := range Parse(raw) {
			if line.Start >= 0 {
				want = append(want, line.Start)
			}
		}
		slices.Sort(want)
		want = slices.Compact(want)
		if got := LineStarts(raw); !slices.Equal(got, want) {
			t.Errorf("%q got %v, want %v", raw, got, want)
		}
	}
}

func BenchmarkLineStarts(b *testing.B) {
	text := strings.Repeat("[00:00.10]海岸线\n[00:10.200]云层\n", 60)
	b.Run("full", func(b *testing.B) {
		for b.Loop() {
			Parse(text)
		}
	})
	b.Run("overview", func(b *testing.B) {
		for b.Loop() {
			LineStarts(text)
		}
	})
}
