param([switch]$Test,[switch]$ResourcesOnly,[switch]$Package,[switch]$Workshop)
$ErrorActionPreference = 'Stop'
if ($Workshop -and ($Package -or $ResourcesOnly)) { throw 'Build the Workshop edition separately with -Workshop.' }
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
        $flags = '-s -w -H=windowsgui'
        $outputExe = 'build/MeikoTag.exe'
        if ($Workshop) {
            $flags += ' -X meikotag/internal/uiapp.updateChannel=workshop'
            # A fresh directory keeps previous builds and local files out of Steam.
            $stage = Join-Path $PSScriptRoot ("build/workshop/" + [IO.Path]::GetRandomFileName())
            $content = (New-Item -ItemType Directory -Path "$stage/content").FullName
            $outputExe = Join-Path $content 'MeikoTag.exe'
        }
        go build "-modfile=$modfile" -trimpath -tags 'sqlite_fts5,meiko_native' -ldflags $flags -o $outputExe .
        if ($LASTEXITCODE) { throw 'Build failed.' }
        if ($Package -or $Workshop) {
            # Keep the portable guide self-contained without bundling the
            # repository's high-DPI screenshots in every Windows download.
            $revision = if ($env:GITHUB_REF_TYPE -eq 'tag') { $env:GITHUB_REF_NAME } elseif ($env:GITHUB_SHA) { $env:GITHUB_SHA } else { 'main' }
            $repo = 'https://github.com/Moekotori/meikotag'
            $package = @('LICENSE','licenses')
            foreach ($name in 'README.md', 'GUIDE.md', 'docs/audio-formats.md', 'PERFORMANCE.md', 'THIRD_PARTY.md') {
                $text = [IO.File]::ReadAllText((Join-Path $PSScriptRoot $name))
                $text = $text -replace '(?m)^!\[[^\]]*\]\(docs/[^)]+\)\r?\n\r?\n',''
                $text = $text -replace '(?m)^<p align="center"><img src="internal/uiapp/assets/logo.png".*</p>\r?\n\r?\n',''
                $text = $text.Replace('](docs/audio-formats.md)', '](audio-formats.md)').Replace('](../GUIDE.md', '](GUIDE.md')
                # Keep the format list offline. Links to unbundled sources
                # must resolve against the revision the package came from.
                $text = $text -replace '\]\((tools/[^/)]+/\))', ("]($repo/tree/$revision/" + '$1')
                $text = $text -replace '\]\((?=(?:internal|tools|docs)/)', "]($repo/blob/$revision/"
                $output = Join-Path $PSScriptRoot "build/$([IO.Path]::GetFileName($name))"
                [IO.File]::WriteAllText($output,$text,[Text.UTF8Encoding]::new($false))
                $package += $output
            }
            if ($Workshop) {
                Copy-Item -LiteralPath $package -Destination $content -Recurse
                & ./tools/workshop/package.ps1 -Content $content
            } else {
                Compress-Archive -LiteralPath (@($outputExe) + $package) -DestinationPath build/MeikoTag-windows-x64.zip -Force
            }
        }
        Get-Item -LiteralPath $outputExe | Select-Object FullName,Length,LastWriteTime
    }
} finally {
    Pop-Location
}
