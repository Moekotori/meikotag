package uiapp

import (
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// Compose the release number once so the rounded lettering scales as one image.
var versionWordmark = sync.OnceValue(func() *ui.SVG {
	return drawVersion("v" + Version)
})

func drawVersion(label string) *ui.SVG {
	digits := [...]string{
		"M5 2.5C.8 2.5 .6 11.5 5 11.5S9.2 2.5 5 2.5Z",
		"M1.6 4.7L4.1 2.7Q4.8 2.2 4.8 3.2L4.6 11.3",
		"M2 4.6C3.2 1 8.6 2.2 7.6 5.5C7.1 7.2 4.3 8.4 2 11.2Q5 11.6 8 11.1",
		"M2.3 3.6C6.7 .2 10.4 5.8 4.8 6.8C10.7 6.9 7.6 14.1 1.9 10.4",
		"M5 2.5L1.6 8.3H8.5M6.6 5.2V11.4",
		"M7.6 2.6H2.9L2.3 6.6C9.7 3.6 9.6 14.1 2 10.7",
		"M7.2 2.9C3.7 .9 .5 7 2.7 10.2C4.9 13.2 9.4 10.5 7.6 7.4Q5.9 4.9 2.2 7.5",
		"M1.8 2.9Q5 2.3 8.1 2.7Q4.8 7 4.1 11.4",
		"M5 6.8C1 6.1 2 2.5 5 2.5S9 6.1 5 6.8C.5 7.5 1.2 11.5 5 11.5S9.5 7.5 5 6.8Z",
		"M2.8 11.1C6.3 13.1 9.5 7 7.3 3.8C5.1 .8 .6 3.5 2.4 6.6Q4.1 9.1 7.8 6.5",
	}
	var paths strings.Builder
	x := 0
	for _, c := range label {
		width := 10
		var path string
		switch {
		case c == 'v':
			path = "M1.6 5Q2.5 8.1 4.3 10.9Q5 12 5.7 10.8Q7.4 7.8 8.1 4.8"
		case c == '.':
			fmt.Fprintf(&paths, `<circle cx="%d" cy="10.9" r="1.35" fill="currentColor" stroke="none"/>`, x+2)
			x += 4
			continue
		case c >= '0' && c <= '9':
			path = digits[c-'0']
			if c == '1' {
				width = 7
			}
		default:
			return nil
		}
		fmt.Fprintf(&paths, `<path transform="translate(%d 0)" d="%s"/>`, x, path)
		x += width
	}
	return ui.MustParseSVG([]byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="14" viewBox="0 0 %d 14" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round">%s</svg>`, x, x, paths.String())))
}
