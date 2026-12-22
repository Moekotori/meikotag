# Run a build or a focused Go command with all mutable caches on the project
# drive. Nothing escapes into the calling shell or the user's Go settings.
param([Parameter(Mandatory,Position=0)][scriptblock]$Command)
$ErrorActionPreference = 'Stop'
$cache = $env:MEIKOTAG_BUILD_CACHE
if (!$cache) { $cache = Join-Path $PSScriptRoot '../build/_go' }
$cache = [IO.Directory]::CreateDirectory($cache).FullName
$temp = [IO.Directory]::CreateDirectory((Join-Path $cache 'tmp')).FullName
$paths = @{
    GOPATH = Join-Path $cache 'path'
    GOMODCACHE = Join-Path $cache 'path/pkg/mod'
    GOCACHE = Join-Path $cache 'go-cache'
    GOTMPDIR = $temp
    TEMP = $temp
    TMP = $temp
    TMPDIR = $temp
}
$previous = @{}
try {
    foreach ($key in $paths.Keys) {
        $previous[$key] = [Environment]::GetEnvironmentVariable($key)
        [Environment]::SetEnvironmentVariable($key, $paths[$key])
    }
    & $Command
} finally {
    foreach ($key in $previous.Keys) {
        [Environment]::SetEnvironmentVariable($key, $previous[$key])
    }
}
