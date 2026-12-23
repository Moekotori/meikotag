# Build-only changes against the pinned MyGo version. The module cache stays
# read-only. Reject unreviewed upstream changes instead of partly patching them.
param([Parameter(Mandatory)][string]$OutputDirectory)
$ErrorActionPreference = 'Stop'
& "$PSScriptRoot/with-build-env.ps1" {
$module = go list -m -f '{{.Dir}}' github.com/egoist/mygo
if (!$module) {
    go mod download github.com/egoist/mygo
    if ($LASTEXITCODE) {throw 'Could not download MyGo.'}
    $module = go list -m -f '{{.Dir}}' github.com/egoist/mygo
}
if ($LASTEXITCODE -or !$module) { throw 'Cannot locate MyGo. Run go mod download.' }
$folder = [IO.Directory]::CreateDirectory($OutputDirectory).FullName
$utf8 = [Text.UTF8Encoding]::new($false)
$local = [IO.Directory]::CreateDirectory((Join-Path $folder 'mygo')).FullName
# Use a separate modfile, so standard Go builds still work unmodified.
# Take only the packages used by the Windows binary and keep their source
# files beside the embedded assets. No links into the module cache.
$files = go list -tags sqlite_fts5 -deps -f '{{if .Module}}{{if eq .Module.Path "github.com/egoist/mygo"}}{{.Dir}}|{{join .GoFiles "|"}}|{{join .SFiles "|"}}|{{join .HFiles "|"}}|{{join .EmbedFiles "|"}}{{end}}{{end}}' .
if ($LASTEXITCODE) {throw 'Could not enumerate MyGo sources.'}
foreach ($line in $files + @("$module|go.mod|go.sum|LICENSE")) {
    $dir, $names = $line.Split('|')
    if (!$dir.StartsWith($module, [StringComparison]::OrdinalIgnoreCase)) {throw 'Unexpected Go directory.'}
    foreach ($name in $names) {
        if (!$name) {continue}
        $item = [IO.Path]::Combine($dir, $name)
        $dest = [IO.Path]::Combine($local + $dir.Substring($module.Length), $name)
        [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($dest))
        [IO.File]::WriteAllBytes($dest, [IO.File]::ReadAllBytes($item))
    }
}

function Read-MyGoSource([string]$name, [string]$checksum) {
    $path = Join-Path $module $name
    if ((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -ne $checksum) {
        throw "MyGo changed at $name. Review the native changes in tools/mygo-overlay.ps1."
    }
    [IO.File]::ReadAllText($path).Replace("`r`n","`n")
}
function Write-MyGoSource([string]$name, [string]$source) {
    $path = Join-Path $local $name
    [IO.File]::WriteAllText($path, $source, $utf8)
}

# Re-check every edit even after a deliberate update to an upstream hash.
function Update-MyGoFragment([string]$source, [string]$file, [int]$expected, [string]$before, [string]$after) {
    if (!$before -or $expected -lt 1) { throw "Invalid MyGo replacement for $file." }
    $at = 0
    $found = 0
    while (($at = $source.IndexOf($before, $at, [StringComparison]::Ordinal)) -ge 0) {
        $found++
        $at += $before.Length
    }
    if ($found -ne $expected) {
        throw "MyGo $file expected $expected occurrence(s) of '$before', found $found."
    }
    $source.Replace($before, $after)
}

# A consumed FLAC output slice points at the end of its allocation. Keep
# the base on this decoder only, so each block can reuse the same storage.
$path = 'audio/flac/flac.go'
$source = Read-MyGoSource $path '7868455471E089468E6FE4E87710DDEA00600F3F101137527A448C383F267E1E'
$source = Update-MyGoFragment $source $path 1 'pend  []float32' @'
block []float32 // base of the most recent decoded stereo block
	pend  []float32
'@
$source = Update-MyGoFragment $source $path 1 'd.pend = stereo(d.pend[:0], f, int(drop))' @'
if n := 2 * int(f.BlockSize); cap(d.block) < n {
			d.block = make([]float32, 0, n)
		}
		d.pend = stereo(d.block[:0], f, int(drop))
'@
Write-MyGoSource $path $source

# GDI cannot present to a hidden HWND. Move ownership of the already
# rasterized first frame into the window, instead of an entire extra copy.
# The existing native allocation is contiguous even at high DPI.
$path = 'internal/raster/damage.go'
$source = Read-MyGoSource $path '16B11D23A4F562ADCB97F6DACB40BBAA165C5CD49F233CC4911AC6BC6FE5CDFD'
$source += @'

// TakePixels hands the current pixels over to a surface on the UI thread.
// A subsequent resize or renderer release must never free a held frame.
func (r *Renderer) TakePixels() func() {
	p := r.mem
	r.mem = nil
	r.Image = Image{}
	r.Invalidate()
	return p.free
}
'@
Write-MyGoSource $path $source

$path = 'internal/windows/surface.go'
$source = Read-MyGoSource $path 'AE77D7018A08B24A3FE2781D95C2BCF75D2AD2173CE3EBAB3E5BE7A28223A57D'
$source = Update-MyGoFragment $source $path 1 'type heldFrame struct {' "type heldFrame struct {`n`trelease func()"
$source = Update-MyGoFragment $source $path 1 "s.hiddenPix = nil`n`tdc," "s.hiddenPix = nil`n`tif f.release != nil { defer f.release() }`n`tdc,"
$source = Update-MyGoFragment $source $path 1 "s.hiddenPix = nil`n`treturn platform." "s.releaseHeldFrame()`n`treturn platform."
$source = Update-MyGoFragment $source $path 1 "s.hiddenPix = nil`n`tdc := s.paintDC" "s.releaseHeldFrame()`n`tdc := s.paintDC"
$source = Update-MyGoFragment $source $path 1 "s.dm = nil`n`t`ts.freeComp()" "s.dm = nil`n`t`ts.releaseHeldFrame()`n`t`ts.freeComp()"
$source = Update-MyGoFragment $source $path 1 "f := s.hiddenPix`n`t`tif f == nil" "if s.hiddenPix != nil && s.hiddenPix.release != nil { s.releaseHeldFrame() }`n`t`tf := s.hiddenPix`n`t`tif f == nil"
$source += @'

func (s *surface) releaseHeldFrame() {
	f := s.hiddenPix
	s.hiddenPix = nil
	if f != nil && f.release != nil {
		f.release()
	}
}

func (s *surface) StageRaster() bool {
	return !s.viaComposition() && !s.w.IsVisible()
}

func (s *surface) HoldRaster(pix []byte, stride, width, height int, release func()) {
	s.releaseHeldFrame()
	s.pixels = true
	s.hiddenPix = &heldFrame{pix: pix, stride: stride, width: width, height: height, release: release}
}
'@
Write-MyGoSource $path $source

$path = 'ui/window.go'
$source = Read-MyGoSource $path '37F9071299023EAAB655452DBE3CD6FAB4CFEFD1DB57AE56FB0173215341677F'
$before = 'if d, ok := h.conn.Surface.(platform.DamageSurface); ok {'
$after = @'
if held, ok := h.conn.Surface.(interface {
		StageRaster() bool
		HoldRaster([]byte, int, int, int, func())
	}); ok && held.StageRaster() {
		frame := *m
		held.HoldRaster(frame.Pix, frame.Stride, frame.W, frame.H, h.soft.TakePixels())
	} else if d, ok := h.conn.Surface.(platform.DamageSurface); ok {
'@
$source = Update-MyGoFragment $source $path 1 $before $after

# A static inspector can sit for hours without scrolling. Avoid bringing up
# a D3D device and a driver compiler for it. Only sustained redraws that
# take a significant part of a refresh interval need the asynchronous GPU
# path. Explicit MYGO_GPU values win. Never cap the native display cadence.
$source = Update-MyGoFragment $source $path 1 'gpuWaiting, gpuAsked bool' "gpuWaiting, gpuAsked bool`n`tgpuDeferred, enteredEditor bool`n`tgpuLoad raster.FrameBudget"
$source = Update-MyGoFragment $source $path 1 'func (h *windowHost) setTextInput(t platform.TextInputState) { h.conn.Surface.SetTextInput(t) }' @'
func (h *windowHost) setTextInput(t platform.TextInputState) {
	// Windows already has the presented pixels. Release the redraw cache
	// before the system first initializes its text service. The next frame
	// repaints the full scene, then damage tracking continues as usual.
	if h.gpuDeferred && !h.enteredEditor && t.Active && !t.NoInputMethod && !t.Traits.Secure {
		h.enteredEditor = true
		h.soft.Release()
	}
	h.conn.Surface.SetTextInput(t)
}
'@
$source = Update-MyGoFragment $source $path 1 'prepareGPU(conn.Surface, nil)' @'
if win, ok := conn.Surface.(interface{ StageRaster() bool }); ok && win.StageRaster() && os.Getenv("MYGO_GPU") == "" {
			h.gpuDeferred = true
		} else {
			prepareGPU(conn.Surface, nil)
		}
'@
$source = Update-MyGoFragment $source $path 1 'func (h *windowHost) event(ev platform.SurfaceEvent) bool {' @'
func (h *windowHost) event(ev platform.SurfaceEvent) bool {
	if h.gpuDeferred {
		switch ev.Kind {
		case platform.PointerDown, platform.PointerScroll, platform.KeyPressed, platform.FileDrop:
			h.gpuLoad.Input(time.Now())
		}
	}
'@
$source = Update-MyGoFragment $source $path 1 "h.conn.Surface.PresentPixels(m.Pix, m.Stride, m.W, m.H)`n`t}`n`th.refreshPresented()" @'
h.conn.Surface.PresentPixels(m.Pix, m.Stride, m.W, m.H)
	}
	if h.gpuDeferred && h.gpuLoad.NeedGPU(h.lastPresent, time.Since(h.lastPresent), h.conn.Surface.RefreshRate()) {
		h.gpuDeferred = false
		prepareGPU(h.conn.Surface, nil)
	}
	h.refreshPresented()
'@
$source = Update-MyGoFragment $source $path 1 'case h.waitGPU():' 'case h.gpuDeferred || h.waitGPU():'
Write-MyGoSource $path $source

# The framework virtualizes rows but its standard data source requires
# an eager slice. Bind the indexed order directly, including keyboard
# activation and accessibility labels outside the current viewport.
$path = 'ui/list.go'
$source = Read-MyGoSource $path 'BEDDFDC6F6CE5E9880A48A066E3E6E38952319B8D5733701F0A5713CAD881F78'
$source = Update-MyGoFragment $source $path 3 'fn(l.items[i])' 'fn(l.v.at(i))'
$source += "`n" + [IO.File]::ReadAllText((Join-Path $PSScriptRoot 'mygo/indexed_list.go.txt'))
Write-MyGoSource $path $source

# Selection can jump across a million tracks on a filter change. Use
# the inverse of the indexed snapshot instead of doing a linear series
# of virtual calls on the UI thread. Other lists keep their usual lookup.
$path = 'ui/virtual.go'
$source = Read-MyGoSource $path '47663E688D9D4BEDCFF3873BAB970AC2C89110F0BBF951F0C706FD85A4A6F247'
foreach ($type in 'type choice[K comparable] struct {','type virtual[T any, K comparable] struct {') {
    $source = Update-MyGoFragment $source $path 1 $type "$type`n`tlookup func(K) int"
}
$source = Update-MyGoFragment $source $path 1 'return findKey(v.n,' @'
if all && v.lookup != nil {
		index := v.lookup(k)
		return index, index >= 0
	}
	return findKey(v.n,
'@
$source = Update-MyGoFragment $source $path 1 "return ch.at, false`n`t}" @'
return ch.at, false
	}
	if ch.lookup != nil {
		i := ch.lookup(k)
		ch.ok = i >= 0 && i < n
		if ch.ok {
			ch.at, ch.atKey = i, k
		}
		ch.miss = !ch.ok && ch.gen != nil
		if ch.miss {
			ch.missed, ch.missGen = k, ch.gen()
		}
		return ch.at, ch.ok
	}
'@
Write-MyGoSource $path $source
[IO.File]::Copy((Join-Path $PSScriptRoot 'mygo/wallpaper.go.txt'), (Join-Path $local 'ui/meiko_wallpaper.go'), $true)
foreach ($test in 'windows/held_frame_test.go','raster/take_pixels_test.go','raster/frame_budget.go','raster/frame_budget_test.go') {
    [IO.File]::Copy((Join-Path $PSScriptRoot ('mygo/' + [IO.Path]::GetFileName($test) + '.txt')), (Join-Path $local ('internal/' + $test)), $true)
}
# Use the module's toolchain, which can be newer than the Go on PATH.
$fmt = Join-Path (go env GOROOT) 'bin/gofmt.exe'
& $fmt -w (Join-Path $local 'audio/flac/flac.go') (Join-Path $local 'ui/list.go') (Join-Path $local 'ui/virtual.go') (Join-Path $local 'ui/window.go') (Join-Path $local 'internal/windows/surface.go') (Join-Path $local 'internal/raster/damage.go')
if ($LASTEXITCODE) {throw 'Could not format the MyGo sources.'}

$modfile = Join-Path $folder 'native.mod'
[IO.File]::Copy((Join-Path $PWD 'go.mod'), $modfile, $true)
[IO.File]::Copy((Join-Path $PWD 'go.sum'), (Join-Path $folder 'native.sum'), $true)
$replacement = $local
$base = $PWD.Path + [IO.Path]::DirectorySeparatorChar
if ($local.StartsWith($base,[StringComparison]::OrdinalIgnoreCase)) {
    $replacement = './' + $local.Substring($base.Length).Replace('\','/')
}
go mod edit "-modfile=$modfile" "-replace=github.com/egoist/mygo=$replacement"
if ($LASTEXITCODE) {throw 'Could not prepare MyGo build.'}
$modfile
}
