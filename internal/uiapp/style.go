package uiapp

import (
	"embed"
	"fmt"
	"strconv"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/icons/*.svg assets/sleeve.webp assets/logo.png assets/fonts/*.ttf
var assets embed.FS

const Name = "MeikoTag"
const Version = "0.1.0"

var icons = make(map[string]*ui.SVG)

func glyph(name string) *ui.SVG {
	if g := icons[name]; g != nil {
		return g
	}
	raw, e := assets.ReadFile("assets/icons/" + name + ".svg")
	if e != nil {
		panic(e)
	}
	g := ui.MustParseSVG(raw)
	icons[name] = g
	return g
}
func icon(name string, size float32) ui.Element {
	return ui.Icon(glyph(name)).Style(s.Width(size), s.Height(size), s.NoShrink(true))
}

func pair(a, b string) s.Color { return s.LightDark(s.Hex(a), s.Hex(b)) }

var (
	white         = s.Hex("#ffffff")
	paper         = pair("#ffffff", "#101012")
	mist          = pair("#f8f9fc", "#121317")
	hover         = pair("#eff0f5", "#25272e")
	muted         = pair("#656b7b", "#a5a9b6")
	ink           = pair("#1c1e29", "#f4f4f5")
	body          = pair("#373a46", "#dadce4")
	line          = pair("#e7e9f0", "#2b2d34")
	edge          = pair("#dfe2eb", "#373a43")
	blue          = pair("#4953c5", "#a9b3ff")
	cobalt        = s.Hex("#555fd5")
	tint          = pair("#eeeffc", "#282b43")
	soft          = pair("#f5f6fa", "#1b1c22")
	figures       = s.Of(s.FontFeatures("tnum"), s.SingleLine(true))
	searchSurface = s.Of(s.Height(34), s.Padding(0, 10), s.Gap(7), s.Radius(7), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Background(soft),
		s.Hover(s.BorderColor(edge)), s.FocusWithin(s.Background(paper), s.BorderColor(blue)), wash)
	green      = pair("#128568", "#55d8b0")
	amber      = pair("#c77813", "#ffbc64")
	danger     = pair("#c24051", "#ff8b98")
	grow       = s.Of(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
	root       = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(paper), s.TextColor(ink), s.FontSize(14))
	caption    = s.Of(s.FontSize(12.5), s.TextColor(muted), s.SingleLine(true))
	label      = s.Of(s.FontSize(14), s.TextColor(body), s.FontWeight(s.Regular), s.SingleLine(true))
	title      = s.Of(s.FontSize(21), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(ink))
	subhead    = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true), s.TextColor(ink))
	rule       = s.Of(s.Background(line), s.Height(1), s.NoShrink(true))
	border     = s.Of(s.BorderWidth(1), s.BorderColor(line))
	rowline    = s.Of(s.BorderWidth(0, 0, 1, 0), s.BorderColor(line))
	before     = s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(line))
	button     = s.Of(s.Height(36), s.MinHeight(0), s.Gap(7), s.Padding(0, 13), s.Radius(6), s.BorderWidth(1), s.BorderColor(edge), s.Background(paper), s.TextColor(body), s.FontSize(13), s.FontWeight(s.Medium), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(hover)), s.Pressed(s.Scale(.98), s.Background(tint)), move)
	ghost      = s.Of(button, s.BorderWidth(0), s.Background(s.Transparent), s.Padding(0, 9), s.Hover(s.Background(hover), s.TextColor(blue)))
	primary    = s.Of(button, s.Background(cobalt), s.BorderWidth(0), s.TextColor(white), s.FontWeight(s.Semibold), s.Hover(s.Background(s.Hex("#535bca")), s.TextColor(white)), s.Pressed(s.Background(s.Hex("#484fb8"))), s.Disabled(s.Opacity(.48), s.Background(cobalt), s.TextColor(white)))
	gentle     = s.Of(button, s.BorderWidth(0), s.TextColor(blue), s.Background(tint), s.Hover(s.Background(pair("#e6e6f4", "#343441"))))
	fieldStyle = s.Of(s.MinWidth(0), s.Height(36), s.FontSize(15), s.FontWeight(s.Regular), s.Padding(8, 11), s.Background(paper), s.BorderWidth(1), s.BorderColor(edge), s.Radius(6), s.TextColor(ink), s.Hover(s.BorderColor(muted)), s.Focused(s.BorderColor(blue), s.Background(paper)), wash)
	smallStyle = s.Of(s.Padding(0, 9), s.Height(30), s.FontSize(12), s.Gap(5), s.Radius(5))
)

var registerType = sync.OnceFunc(func() {
	for _, weight := range []string{"400", "500", "600", "700"} {
		b, err := assets.ReadFile("assets/fonts/outfit-" + weight + ".ttf")
		if err == nil {
			_ = ui.RegisterFont(b, "Outfit")
		}
	}
})

func setupTheme(c *ui.Context, pref string) {
	registerType()
	light, dark := *ui.LightTheme(), *ui.DarkTheme()
	for _, t := range []*ui.Theme{&light, &dark} {
		t.Font = "Outfit, MiSans VF, MiSans, Noto Sans SC, Microsoft YaHei UI, PingFang SC, Noto Sans CJK SC, Segoe UI"
		t.Radius = 6
		t.FontSize = 14
		t.Accent = cobalt
		t.FocusRingWidth = 1
		t.FocusRingOffset = 1
		t.ScrollbarWidth = 8
		t.AccentText = white
	}
	light.Text = s.Hex("#1c1e29")
	light.TextMuted = s.Hex("#686d7b")
	light.Background = white
	light.Surface = white
	dark.Text = s.Hex("#f4f4f5")
	dark.Surface = s.Hex("#16171c")
	dark.Background = s.Hex("#121317")
	switch pref {
	case "dark":
		c.SetTheme(&dark)
	case "system":
		c.SetThemes(&light, &dark)
	default:
		c.SetTheme(&light)
	}
	c.SetMenuPresentation(ui.PopoverMenus)
}
func action(name, text string, style s.Attr, fn func()) ui.Element {
	b := ui.Button("").Style(style).Label(text)
	if fn != nil {
		b.OnClick(fn)
	}
	return b.Children(func() {
		if name != "" {
			icon(name, 16)
		}
		if text != "" {
			ui.Text(text).Style(s.NoWrap(true))
		}
	})
}
func tool(name, tip string, fn func()) ui.Element {
	b := ui.Button("").Style(ghost, s.Width(32), s.Height(32), s.Padding(0)).Label(tip).Tooltip(tip)
	if fn != nil {
		b.OnClick(fn)
	}
	return b.Children(func() { icon(name, 17) })
}
func tag(text string, fg, bg s.Color) {
	ui.Box().Style(s.Background(bg), s.Radius(5), s.Padding(3, 7), s.NoShrink(true)).Children(func() { ui.Text(text).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(fg), s.NoWrap(true)) })
}
func dot(col s.Color, size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.Background(col), s.Radius(size))
}
func vline(h float32) ui.Element {
	return ui.Box().Style(s.Width(1), s.Height(h), s.Background(line), s.NoShrink(true))
}
func timeCode(ms int64) string {
	if ms <= 0 {
		return "0:00"
	}
	if ms >= 3600000 {
		return fmt.Sprintf("%d:%02d:%02d", ms/3600000, ms/60000%60, ms/1000%60)
	}
	return fmt.Sprintf("%d:%02d", ms/60000, ms/1000%60)
}
func count(n int) string {
	t := strconv.Itoa(n)
	for i := len(t) - 3; i > 0; i -= 3 {
		t = t[:i] + "," + t[i:]
	}
	return t
}
func first(s, alt string) string {
	if strings.TrimSpace(s) == "" {
		return alt
	}
	return s
}
func bytesLabel(n int64) string {
	if n > 1<<30 {
		return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
}

func Logo() []byte { b, _ := assets.ReadFile("assets/logo.png"); return b }

func albumImage(b *ui.Bitmap, size float32, radius float32) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(radius), s.Overflow(s.Clip), s.Background(pair("#eeeef3", "#202024")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if b != nil {
			ui.Image(b).Fit(ui.Cover).Style(s.Width(size), s.Height(size))
		} else {
			icon("music-2", min(28, size*.4)).Style(s.TextColor(muted))
		}
	})
}
