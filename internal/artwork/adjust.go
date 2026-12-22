package artwork

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

// Adjustments with zero values keep the original bytes. The caller validates
// input and output against the container's cover limits.
type Adjustments struct {
	Longest, Quality int
	Format           string
	Square           bool
}

type limitedImage struct {
	bytes.Buffer
	ctx   context.Context
	limit int
}

func (w *limitedImage) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > w.limit-w.Len() {
		return 0, errors.New("处理后图片过大，请缩小最长边或降低品质")
	}
	return w.Buffer.Write(p)
}

func Adjust(ctx context.Context, data []byte, o Adjustments, limit int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > limit {
		return nil, errors.New("图片大小超出限制")
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 20000 || cfg.Height > 20000 || cfg.Width*cfg.Height > 45_000_000 {
		return nil, errors.New("无法读取封面或尺寸超限")
	}
	if o.Longest < 0 || o.Longest > 4096 {
		return nil, errors.New("最长边请填写 1–4096 像素，或保留原尺寸")
	}
	w, h := cfg.Width, cfg.Height
	if o.Square {
		w = min(w, h)
		h = w
	}
	if edge := max(w, h); o.Longest > 0 && edge > o.Longest {
		w = max(1, (w*o.Longest+edge/2)/edge)
		h = max(1, (h*o.Longest+edge/2)/edge)
	}
	format := o.Format
	if format == "" {
		if w == cfg.Width && h == cfg.Height {
			return data, nil
		}
		format = kind
	}
	if format != "jpeg" && format != "png" {
		return nil, errors.New("调整 GIF 或 WebP 时请选择 JPEG 或 PNG 输出")
	}
	if w*h > 16_777_216 {
		return nil, errors.New("转换后的像素过多，请设置最长边")
	}
	if o.Quality == 0 {
		o.Quality = 90
	}
	if o.Quality < 1 || o.Quality > 100 {
		return nil, errors.New("JPEG 品质范围为 1–100")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	box := src.Bounds()
	if o.Square {
		side := min(box.Dx(), box.Dy())
		box.Min = box.Min.Add(image.Pt((box.Dx()-side)/2, (box.Dy()-side)/2))
		box.Max = box.Min.Add(image.Pt(side, side))
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	white := format == "jpeg" && kind != "jpeg"
	resize := box.Dx() != w || box.Dy() != h
	// x/image's kernel scratch is 32 bytes per output column per input
	// row. Switch to scanlines before that buffer would exceed 32 MiB.
	if resize && w*box.Dy() > 1<<20 {
		if err = scaleArea(ctx, dst, src, box, white); err != nil {
			return nil, err
		}
	} else {
		op := draw.Src
		if white {
			draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
			op = draw.Over
		}
		if resize {
			draw.CatmullRom.Scale(dst, dst.Bounds(), src, box, op, nil)
		} else {
			draw.Draw(dst, dst.Bounds(), src, box.Min, op)
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if kind == "jpeg" {
		dst = upright(dst, jpegRotation(data))
	}
	writer := &limitedImage{ctx: ctx, limit: limit}
	if format == "jpeg" {
		err = jpeg.Encode(writer, dst, &jpeg.Options{Quality: o.Quality})
	} else {
		err = png.Encode(writer, dst)
	}
	if err != nil {
		return nil, err
	}
	return writer.Bytes(), ctx.Err()
}

// Read only the primary EXIF orientation. Do not copy camera metadata or
// nested thumbnails into the re-encoded cover.
func jpegRotation(data []byte) int {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	for b := data[2:]; len(b) >= 4 && b[0] == 0xff; {
		if b[1] == 0xff {
			b = b[1:]
			continue
		}
		if b[1] == 0xda || b[1] == 0xd9 {
			break
		}
		n := int(binary.BigEndian.Uint16(b[2:])) + 2
		if n > len(b) || n < 4 {
			break
		}
		if b[1] == 0xe1 && n >= 18 && string(b[4:10]) == "Exif\x00\x00" {
			t := b[10:n]
			var order binary.ByteOrder
			switch string(t[:4]) {
			case "II*\x00":
				order = binary.LittleEndian
			case "MM\x00*":
				order = binary.BigEndian
			default:
				return 1
			}
			i := int(order.Uint32(t[4:]))
			if i < 8 || i > len(t)-2 {
				return 1
			}
			count := int(order.Uint16(t[i:]))
			for j := i + 2; count > 0 && j+12 <= len(t); j += 12 {
				if order.Uint16(t[j:]) == 0x112 && order.Uint16(t[j+2:]) == 3 && order.Uint32(t[j+4:]) == 1 {
					v := int(order.Uint16(t[j+8:]))
					if v >= 1 && v <= 8 {
						return v
					}
				}
				count--
			}
		}
		b = b[n:]
	}
	return 1
}

func upright(dst *image.RGBA, orientation int) *image.RGBA {
	if orientation <= 1 || orientation > 8 {
		return dst
	}
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	ow, oh := w, h
	if orientation >= 5 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range h {
		for x := range w {
			tx, ty := x, y
			if orientation >= 5 {
				tx, ty = y, x
			}
			switch orientation {
			case 2, 3, 6, 7:
				tx = ow - 1 - tx
			}
			switch orientation {
			case 3, 4, 7, 8:
				ty = oh - 1 - ty
			}
			out.SetRGBA(tx, ty, dst.RGBAAt(x, y))
		}
	}
	return out
}
