//go:build linux || darwin

package organize

import "testing"

func TestDesktopHan(t *testing.T) {
	for _, traditional := range []bool{false, true} {
		from, to := "音樂與風 🎵", "音乐与风 🎵"
		if traditional {
			from, to = to, from
		}
		if got, err := convertHan(from, traditional); err != nil || got != to {
			t.Fatal(got, err)
		}
	}
}
