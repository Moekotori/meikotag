//go:build !windows || !cgo

package artwork

import "image"

func JPEG(data []byte, sw, sh, side int) *image.RGBA { return nil }
