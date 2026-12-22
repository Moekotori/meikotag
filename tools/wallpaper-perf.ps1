param([string]$Output="build/themes/wallperf.test.exe")
$ErrorActionPreference='Stop'
Push-Location (Join-Path $PSScriptRoot '..')
try {
    & ./tools/with-build-env.ps1 {
        $folder=(New-Item -ItemType Directory -Force build/themes).FullName
        & "$PSScriptRoot/mygo-overlay.ps1" -OutputDirectory (Join-Path $PWD 'build/_wall')
        $files=@{}
        $files[(Join-Path $PWD 'build/_wall/mygo/ui/wallpaper_raster.go')]=(Resolve-Path tools/mygo/wallpaper_raster.go.txt).Path
        @{Replace=$files} | ConvertTo-Json | Set-Content -Encoding utf8 "$folder/perf-overlay.json"
        go test -c '-modfile=build/_wall/native.mod' "-overlay=$folder/perf-overlay.json" -tags 'sqlite_fts5,meiko_native,meiko_wallperf' -o $Output ./internal/uiapp
        if ($LASTEXITCODE){throw 'Build failed'}
        $binary=(Resolve-Path $Output).Path
        & $binary '-test.run=^TestWallpaperFrames$' '-test.v' '-test.timeout=12s'
        if ($LASTEXITCODE){throw 'Measurement failed'}
    }
} finally {Pop-Location}

