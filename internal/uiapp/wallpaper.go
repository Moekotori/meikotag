package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

var fits = []string{"填充", "适应", "拉伸", "平铺", "居中"}

type wallpaperOptions struct {
	Path                                        string
	Enabled                                     bool
	Fit                                         string
	Scale, Opacity, Blur, Brightness, UIOpacity int
	Unified, Protect                            bool
}

func defaultWall() wallpaperOptions {
	v := wallpaperOptions{Enabled: true, Fit: fits[0], Opacity: 100}
	wallEffects[0].apply(&v)
	return v
}

type wallpaper struct {
	surface *ui.Memo[wallSurface]
	options *ui.Signal[wallpaperOptions]
	image   *ui.Signal[*ui.Bitmap]
	loading *ui.Signal[bool]
	cancel  context.CancelFunc
	slot    chan struct{}
}

func newWallpaper(raw string) *wallpaper {
	v := defaultWall()
	// The old Panel slider only affected side panels. Upgrade the old
	// defaults together and keep explicitly tuned percentages.
	stored := struct {
		*wallpaperOptions
		Panel *int
	}{wallpaperOptions: &v}
	if json.Unmarshal([]byte(raw), &stored) != nil {
		v = defaultWall()
	} else if stored.Panel != nil {
		if *stored.Panel == 38 && v.Opacity == 25 {
			v.Opacity = 100
			if v.Brightness == 100 {
				v.Brightness = wallEffects[0].brightness
			}
		} else {
			v.UIOpacity = *stored.Panel
			v.Unified = false
		}
	}
	if !slices.Contains(fits, v.Fit) {
		v.Fit = fits[0]
	}
	v.Scale = max(25, min(200, v.Scale))
	v.Opacity = max(0, min(100, v.Opacity))
	v.Blur = max(0, min(32, v.Blur))
	v.Brightness = max(0, min(150, v.Brightness))
	v.UIOpacity = max(0, min(100, v.UIOpacity))
	if v.Path == "" || !filepath.IsAbs(v.Path) {
		v.Path = ""
		v.Enabled = true
	}
	return &wallpaper{options: ui.NewSignal(v), image: ui.NewSignal[*ui.Bitmap](nil), loading: ui.NewSignal(false), slot: make(chan struct{}, 1)}
}

func (w *wallpaper) encode() string {
	raw, _ := json.Marshal(w.options.Peek())
	return string(raw)
}

func (a *App) restoreWallpaper() {
	if v := a.appearance.wall.options.Peek(); v.Enabled && v.Path != "" {
		a.loadWallpaper(v.Path)
	}
}

func (w *wallpaper) stop() {
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	w.loading.Set(false)
}

func (a *App) removeWallpaper() {
	w := a.appearance.wall
	w.stop()
	w.image.Set(nil)
	w.options.Set(defaultWall())
	a.savePrefs()
}

// Keep the previous selection until a new file has decoded successfully.
// A replacement and a pending startup restore share one decode slot.
func (a *App) loadWallpaper(path string) {
	w := a.appearance.wall
	w.stop()
	ctx, cancel := context.WithCancel(a.ctx)
	w.cancel = cancel
	w.loading.Set(true)
	go func() {
		select {
		case w.slot <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-w.slot }()
		if ctx.Err() != nil {
			return
		}
		bitmap := readWallpaper(ctx, path)
		if ctx.Err() != nil {
			return
		}
		a.c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			w.stop()
			if bitmap == nil {
				a.notice(errors.New("无法加载背景，请检查文件是否存在，并选择不超过 20 MiB 的 JPG、PNG、WebP 或 GIF 图片"))
				return
			}
			w.image.Set(bitmap)
			v := w.options.Peek()
			if v.Path != path || !v.Enabled {
				v.Path, v.Enabled = path, true
				w.options.Set(v)
				a.savePrefs()
			}
		})
	}()
}

// Allocate once, bound the read to the observed file size, and reject a
// length change. decodeFor validates the bytes with media.CoverInfo.
func readWallpaper(ctx context.Context, path string) *ui.Bitmap {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > media.MaxCover || ctx.Err() != nil {
		return nil
	}
	data := make([]byte, info.Size()+1)
	n, err := io.ReadFull(f, data)
	if err != io.ErrUnexpectedEOF || n != len(data)-1 {
		return nil
	}
	return decodeFor(ctx, data[:n], 2560)
}
