param([switch]$Test,[switch]$ResourcesOnly,[switch]$Package)
$ErrorActionPreference = 'Stop'
Push-Location -LiteralPath $PSScriptRoot
try {
    & ./tools/with-build-env.ps1 {
        if ((go env GOOS) -ne 'windows' -or (go env GOARCH) -ne 'amd64') {
            throw 'Use Windows x64 with Go and MinGW-w64.'
        }
        if ((go env CGO_ENABLED) -ne '1') { throw 'Enable CGO for SQLite and install MinGW-w64.' }
        [void][System.IO.Directory]::CreateDirectory((Join-Path $PSScriptRoot 'build'))
        $logo = [System.IO.File]::ReadAllBytes((Join-Path $PSScriptRoot 'internal/uiapp/assets/logo.png'))
        $icon = [System.IO.BinaryWriter]::new([System.IO.File]::Create((Join-Path $PSScriptRoot 'build/meikotag.ico')))
        try {
            $icon.Write([byte[]](0,0,1,0,1,0,0,0,0,0,1,0,32,0))
            $icon.Write([int]$logo.Length)
            $icon.Write([int]22)
            $icon.Write($logo)
        } finally { $icon.Dispose() }
        windres -I . -i resources/windows.rc -o meikotag_windows_amd64.syso -O coff
        if ($LASTEXITCODE) { throw 'Could not compile the Windows manifest and icon.' }
        if ($ResourcesOnly) { return }
        $modfile = & ./tools/mygo-overlay.ps1 -OutputDirectory (Join-Path $PSScriptRoot 'build/_meiko')
        if ($Test) {
            go test "-modfile=$modfile" -tags 'sqlite_fts5,meiko_native' -timeout 20s ./... github.com/egoist/mygo/internal/windows github.com/egoist/mygo/internal/raster
            if ($LASTEXITCODE) { throw 'Tests failed.' }
        }
        go build "-modfile=$modfile" -trimpath -tags 'sqlite_fts5,meiko_native' -ldflags '-s -w -H=windowsgui' -o build/MeikoTag.exe .
        if ($LASTEXITCODE) { throw 'Build failed.' }
        if ($Package) {
            # Keep the portable guide self-contained without bundling the
            # repository's high-DPI screenshots in every Windows download.
            foreach ($name in 'README.md', 'GUIDE.md') {
                $text = [IO.File]::ReadAllText((Join-Path $PSScriptRoot $name))
                $text = $text -replace '(?m)^!\[[^\]]*\]\(docs/[^)]+\)\r?\n\r?\n',''
                $text = $text -replace '(?m)^<p align="center"><img src="internal/uiapp/assets/logo.png".*</p>\r?\n\r?\n',''
                [IO.File]::WriteAllText((Join-Path $PSScriptRoot "build/$name"),$text,[Text.UTF8Encoding]::new($false))
            }
            Compress-Archive -LiteralPath build/MeikoTag.exe,build/README.md,build/GUIDE.md,PERFORMANCE.md,LICENSE,THIRD_PARTY.md,licenses -DestinationPath build/MeikoTag-windows-x64.zip -Force
        }
        Get-Item -LiteralPath build/MeikoTag.exe | Select-Object FullName,Length,LastWriteTime
    }
} finally {
    Pop-Location
}
