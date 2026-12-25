# MeikoTag 第三方组件

Windows x64 包随附的许可文本位于 `licenses/`。依赖版本和检查值见源码的 `go.mod`、`go.sum`。可在源码目录运行 `go version -m build/MeikoTag.exe` 查看成品的 Go 模块信息。

| 组件 | 用途和源码 |
| --- | --- |
| [MyGo v1.0.0-beta.14](https://github.com/egoist/mygo/tree/v1.0.0-beta.14) | 原生界面、窗口、系统对话框和试听。三个桌面平台在构建副本中共用按编号访问的虚拟列表、壁纸缓存和 FLAC 解码缓冲。Windows 版另由 `tools/mygo-overlay.ps1` 调整首帧内存管理、按需渲染和文本输入缓存。 |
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

欢迎页使用本项目生成的海边列车插图。常规发布包不含音乐、用户曲库、测试素材或外部解码器。

## 可选的本机解码工具

[FFmpeg](https://ffmpeg.org/)、[LibreMPEG](https://github.com/librempeg/librempeg)、[vgmstream](https://github.com/vgmstream/vgmstream)、[ZXTune](https://zxtune.bitbucket.io/) 和 [OptimFROG](https://losslessaudio.org/) 通过独立进程提供本机试听。各工具与附带的动态库适用各自的许可。开发机还使用 FFmpeg、FFprobe 做互操作检查。

`tools/dss-preview` 是可选的独立构建，使用 [dss-codec](https://github.com/hirparak/dss-codec/tree/c38d3192239005b0570c5987cbde62e69dd7dbbe) 读取未加密录音。其 [MIT 许可](https://github.com/hirparak/dss-codec/blob/c38d3192239005b0570c5987cbde62e69dd7dbbe/LICENSE) 和 Cargo.lock 中的依赖适用于该工具。常规 Go 构建不链接此库。

`tools/console-preview` 可用 MinGW-w64 编译两个独立的本机试听程序。源码目录和输出目录由构建者传给 [build.ps1](tools/console-preview/build.ps1)，主程序不链接下列库。

- `meiko-snsf` 以 [snsf9x](https://github.com/loveemu/snsf9x/tree/128cb0d500c98caa815da117eb0339873cf157ae) 的 `snsf9x` 目录为 `-SNSFSource`。参阅其中的 [Snes9x 使用条件](https://github.com/loveemu/snsf9x/blob/128cb0d500c98caa815da117eb0339873cf157ae/snsf9x/snes9x/docs/snes9x-license.txt) 与 APU 许可。Snes9x 有非商业使用限制。
- `meiko-qsf` 使用 [Kodi 的 Highly Quixotic](https://github.com/xbmc/audiodecoder.qsf/tree/71f49d4cb6c6aeae98b4617e96a252afee12e3e9/lib/highly_quixotic)，`-QSFSource` 指向其 `Core` 目录。构建时在临时副本中补充采样地址边界检查。参阅其 [LICENSE.TXT](https://github.com/xbmc/audiodecoder.qsf/blob/71f49d4cb6c6aeae98b4617e96a252afee12e3e9/lib/highly_quixotic/LICENSE.TXT)。

LA 文件可选用本机已有的 Lossless Audio 0.4b 的 `la.exe` 与 `la-core.dll`。本项目不提供这些闭源文件的再分发许可。上述外部工具均不随主程序的便携压缩包分发。
