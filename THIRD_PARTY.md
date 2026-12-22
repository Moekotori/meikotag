# MeikoTag 第三方组件

Windows x64 包随附的许可文本位于 `licenses/`。依赖版本和检查值见源码的 `go.mod`、`go.sum`。可在源码目录运行 `go version -m build/MeikoTag.exe` 查看成品的 Go 模块信息。

| 组件 | 用途和源码 |
| --- | --- |
| [MyGo v1.0.0-beta.14](https://github.com/egoist/mygo/tree/v1.0.0-beta.14) | 原生界面、窗口、系统对话框和试听。Windows 版由 `tools/mygo-overlay.ps1` 和 `tools/mygo` 在构建时调整首帧内存管理、按需渲染、文本输入缓存和按编号访问的虚拟列表。 |
| [go-sqlite3 v1.14.55](https://github.com/mattn/go-sqlite3/tree/v1.14.55) | [SQLite](https://sqlite.org/) 本地存储、FTS5、只读 ECHO 连接 |
| [go-taglib v0.15.1](https://github.com/sentriz/go-taglib/tree/v0.15.1) | 通用音频标签读写，内含 [TagLib 2.1.1](https://github.com/taglib/taglib/tree/v2.1.1) 的 Wasm 模块 |
| [wazero](https://github.com/tetratelabs/wazero) | 在 Go 进程内按需运行标签模块 |
| [Pion Opus v0.2.0](https://github.com/pion/opus/tree/v0.2.0) | Opus 试听解码，许可及变换表声明见 `licenses/github.com-pion-opus-LICENSE.txt` |
| [Go](https://go.dev/)、[x/image](https://pkg.go.dev/golang.org/x/image)、[x/net](https://pkg.go.dev/golang.org/x/net)、[x/sys](https://pkg.go.dev/golang.org/x/sys)、[x/text](https://pkg.go.dev/golang.org/x/text) | 运行时、图片、字符集、网络、系统接口 |
| [purego](https://github.com/ebitengine/purego)、[go-text/typesetting](https://github.com/go-text/typesetting) | 平台调用与排版 |
| [bitio](https://github.com/icza/bitio)、[oggvorbis](https://github.com/jfreymuth/oggvorbis)、[flac](https://github.com/mewkiz/flac)、[pkg](https://github.com/mewkiz/pkg)、[term](https://github.com/mewpkg/term)、[go-mp3](https://github.com/tphakala/go-mp3)、[simd](https://github.com/tphakala/simd) | 试听与依赖的辅助组件 |
| [Outfit](https://github.com/Outfitio/Outfit-Fonts) | 拉丁字体，SIL Open Font License 1.1，随附四个字重 |
| [Lucide 1.94.0](https://lucide.dev/) | 界面图标，见 `licenses/Lucide-LICENSE.txt` |

go-taglib 的 LGPL 许可文本见 `licenses/go.senan.xyz-taglib-LICENSE.txt`。项目使用上游模块，未修改其源文件。要用修改后的版本重新构建，在源码树内运行 `go mod edit -replace=go.senan.xyz/taglib=本地源码目录`，按上游说明构建修改版模块后运行 `.\build.ps1`。使用 `go mod edit -dropreplace=go.senan.xyz/taglib` 恢复默认依赖。

## 联网服务和素材

联网功能调用网易云音乐、[LRCLIB](https://lrclib.net/docs)、[MusicBrainz](https://musicbrainz.org/doc/MusicBrainz_API)、[Cover Art Archive](https://musicbrainz.org/doc/Cover_Art_Archive/API) 和 [iTunes Search](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/) 的查询服务。歌曲、封面及歌词归相应权利人所有。使用、展示或分发查询内容时请遵守适用条款。

欢迎页使用本项目生成的海边列车插图。成品未附带音乐、用户曲库、测试封面或外部播放器。开发机可用 FFmpeg 进行互操作检查。需要额外解码器时，可调用用户另行安装的 FFmpeg 试听本地音频。发布包不含 FFmpeg。
