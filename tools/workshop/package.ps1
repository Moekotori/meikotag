param([Parameter(Mandatory)][string]$Content)
$ErrorActionPreference = 'Stop'
$version = (Get-Item -LiteralPath "$Content/MeikoTag.exe").VersionInfo.ProductVersion
if (!$version -or (Get-Content "$PSScriptRoot/../../internal/uiapp/style.go") -cnotcontains "const Version = `"$version`"") {
    throw 'Workshop executable version does not match the application.'
}
Copy-Item -LiteralPath "$PSScriptRoot/plugin.mjs" -Destination $Content
Copy-Item -LiteralPath "$PSScriptRoot/../../internal/uiapp/assets/logo.png" -Destination "$Content/../preview.png"
$files = foreach ($file in Get-ChildItem -LiteralPath $Content -Recurse -File | Sort-Object FullName) {
    [ordered]@{
        path = $file.FullName.Substring($Content.Length + 1).Replace('\','/')
        size = $file.Length
        sha256 = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    }
}
$manifest = [ordered]@{
    type = 'echo-workshop-item'
    schemaVersion = 1
    id = 'echo.meikotag'
    title = 'MeikoTag'
    version = $version
    description = @"
MeikoTag · Windows x64 音乐标签与歌词编辑器

整理本地音乐的曲名、歌手、专辑和封面，编辑逐行或逐字歌词。可批量补全、预览差异并在确认后保存，默认保留上一版备份。

在 ECHO 里打开
订阅并下载后，在 ECHO 的插件管理中安装并启用 MeikoTag。点击「插件工具 → 打开 MeikoTag」。首次启动后，可在本机曲库右键选中一首或多首歌曲，选择「使用 MeikoTag 补全」。

独立打开
双击 Steam 库中 steamapps\workshop\content\5105090\本作品编号\MeikoTag.exe 即可，不需要启动 ECHO。可以为它创建桌面快捷方式。

包内含 Windows 原生程序，启用插件不会自动运行编辑器。更新前请退出 MeikoTag，保持订阅，由 Steam 下载新版。ECHO 内的插件副本更新后如需重新授权，请再次启用并打开一次。
"@
    content = @{ kind = 'plugin-package' }
    gpui = @{ protocol = 1; entry = 'plugin.mjs'; requires = @{ features = @('workspace.tools') } }
    files = @($files)
}
[IO.File]::WriteAllText("$Content/echo.workshop.json", ($manifest | ConvertTo-Json -Depth 6), [Text.UTF8Encoding]::new($false))
