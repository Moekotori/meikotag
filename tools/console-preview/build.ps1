# Build optional local helpers with MinGW-w64. Pass the snsf9x directory
# containing SNESSystem.h and the highly_quixotic/Core directory separately.
# Upstream revisions and terms are documented in THIRD_PARTY.md.
param([string]$SNSFSource, [string]$QSFSource, [Parameter(Mandatory)][string]$Output)
$ErrorActionPreference='Stop'
if (!$SNSFSource -and !$QSFSource) { throw 'Specify SNSFSource or QSFSource' }
$main = Join-Path $PSScriptRoot 'main.cpp'
$out = (New-Item -ItemType Directory -Force -Path $Output).FullName
if ($SNSFSource) { $s = (Resolve-Path -LiteralPath $SNSFSource).Path }
if ($QSFSource) { $q = (Resolve-Path -LiteralPath $QSFSource).Path }
$work = (New-Item -ItemType Directory -Path (Join-Path $out ([guid]::NewGuid().ToString('N')))).FullName
Push-Location -LiteralPath $work
try {
    if ($SNSFSource) {
        $src = (Get-ChildItem -LiteralPath $s -Filter '*.cpp' -Recurse -File).FullName
        & g++ -DHAVE_STDINT_H -DMEIKO_SNSF -std=gnu++14 -O2 -static -s -I $s -I "$s/snes9x" $main $src -o "$out/meiko-snsf.exe"
        if ($LASTEXITCODE) { throw 'SNSF build failed' }
    }
    if ($QSFSource) {
        # Guard missing sample banks in a private build copy. Leave the
        # supplied source tree unchanged and fail closed on a different API.
        $mixer = [IO.File]::ReadAllText((Join-Path $q 'qsound_ctr.c'))
        $read = 'sample_data = chip->romData[rom_addr];'
        if (!$mixer.Contains($read)) { throw 'Unexpected QSound source version' }
        $mixer = $mixer.Replace($read,"if (rom_addr >= chip->romSize) return 0; $read")
        [IO.File]::WriteAllText((Join-Path $work 'qsound_ctr.c'),$mixer,[Text.UTF8Encoding]::new($false))
        $src = @('kabuki.c','qmix.c','qsound.c','z80.c') | ForEach-Object { Join-Path $q $_ }
        & gcc -DEMU_COMPILE -DEMU_LITTLE_ENDIAN -O2 -I $q -c $src qsound_ctr.c
        if ($LASTEXITCODE) { throw 'QSound build failed' }
        $objects = (Get-ChildItem -LiteralPath $work -Filter '*.o' -File).FullName
        & g++ -std=gnu++14 -DEMU_LITTLE_ENDIAN -O2 -static -s -I $q $main $objects -o "$out/meiko-qsf.exe"
        if ($LASTEXITCODE) { throw 'QSF build failed' }
    }
} finally {
    Pop-Location
    if ([IO.Path]::GetDirectoryName($work) -eq $out) {
        Remove-Item -LiteralPath $work -Recurse -Force
    }
}
