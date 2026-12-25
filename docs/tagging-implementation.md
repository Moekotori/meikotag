# 音乐标签缺口复核与使用入口

2026-12-25 · [v0.2.0 原始复现条件](tagging-gaps-v0.2.0.md) · [使用手册](../GUIDE.md) · [保存对照](../PERFORMANCE.md#标签互操作与物理字段保护)

以下记录当前工作区的实现。原始复现条件对应 `676a934`，本次未发布新版本。

## 七个可用入口

| Windows 快捷键 | 入口与操作 | 范围和限制 |
| --- | --- | --- |
| `Ctrl+Alt+A` | [按目录校对发行](../GUIDE.md#按目录校对发行)按组列出差异、缺曲、额外曲目、重复轨位和失败原因。支持单组改配、重试和多组暂存 | 从已经入库的目录及子目录、当前列表或选区取文件。明确发行号按组查询，只有发行组时仍需确认。每批最多 2,000 首 |
| `Ctrl+Alt+F` | [离线指纹查重](../GUIDE.md#离线指纹查重)可用当前曲目查库，也可在范围内互比，支持切换试听 | [fpcalc](https://github.com/acoustid/chromaprint/blob/master/src/cmd/fpcalc.cpp) 或 [FFmpeg Chromaprint](https://ffmpeg.org/ffmpeg-formats.html#chromaprint) 生成前 120 秒的指纹，按文件版本本地缓存。互比使用候选索引，无法保证找出全部配对，不删除文件 |
| `Ctrl+Alt+I` | [查看物理标签](../GUIDE.md#查看物理标签)对照磁盘、草稿、联网或批量候选及目标位置 | 显示 ID3v1、ID3v2、Vorbis 注释、MP4 自定义原名和独立标签提示。其他格式按可读字段展示，最终以保存回读为准 |
| `Ctrl+Alt+R` | [目录归档](../GUIDE.md#条件模板与目录归档)预览音频、歌词、图片、独立标签、歌单和 CUE 后复制或移动 | 默认复制。移动先备份并更新索引，保留共享封面。已关联 ECHO 的音频只允许复制。中断后重开同库尝试回退，遇到新占用保留恢复记录 |
| `Ctrl+Alt+D` | [抓轨日志与整轨 CUE](../GUIDE.md#抓轨日志与整轨-cue)读取 EAC、XLD 或 TOC，按 [Disc ID](https://musicbrainz.org/doc/Disc_ID_Calculation) 选择碟片。整轨可逐段预听、修正标签、导出 FLAC | 单区音频碟，单 FILE CUE，按 INDEX 01 分割，前置音频可单列第 0 轨。只读用户选中的音频。导出需 FFmpeg，最高 24 位 |
| `Ctrl+Alt+B` | [分析 BPM 与调性](../GUIDE.md#分析-bpm-与调性)显示可信度，支持半速、倍速、自填 BPM 和手选大小调 | 本机 FFmpeg 解码前 90 秒。节拍与调性共用采样，调性将频谱归入十二个音级后与 [Krumhansl–Kessler 调性轮廓](https://music21.org/music21docs/_modules/music21/analysis/discrete.html) 比较。估计结果可手工修正 |
| `Ctrl+Alt+L` | [按专辑或歌单核对歌词](../GUIDE.md#按专辑或歌单核对歌词)支持网易云和 QQ，按未配对、时长冲突、无结果、仅原文、缺翻译和缺逐字等分类复查 | 公开目录或用户导出的 CSV / TSV。服务拒绝访问时不请求账户凭证。最多 2,000 首，保留来源重复条目，支持重配、停止和按分类继续 |

## 四处误写风险

| 原复现项 | 修复与证据 |
| --- | --- |
| P0-1 迁移跨发行误配、主图降清晰度 | [配对](../internal/organize/collection.go)、[字段筛选](../internal/organize/transfer.go)与[迁移预览](../internal/uiapp/collection_transfer.go)共用发行冲突判断。不同版不进入可靠歌单映射，缺证据及低清替换默认不选。相同发行仍可迁移。见[配对回归](../internal/organize/edition_guard_test.go) |
| P0-2 自动补全忽略发行组、按数组顺序选 ISRC | [单曲与整专](../internal/match/release_guard.go)保留组 ID。冲突、同组但版本不明或缺少必要证据时，不自动补版本字段和图。多个不同 ISRC 只在有证据时消歧。见[候选回归](../internal/match/edition_integrity_test.go) |
| P0-3 Vorbis / Opus 总数并存 | [注释投影](../internal/media/vorbis_fields.go)合并旧别名并保留矛盾值。显式编辑时才清理对应别名。体检、筛选与整专响度接受组合轨号，发现冲突时停止整专测量 |
| P0-4 M4A 改曲名复制其他自定义项 | [原始项核对](../internal/media/mp4_preserve.go)对未编辑自定义项保留原始字节，兼容 Acoustid Id。临时文件空间或结构不满足条件时中止。小表与带大图布局均有[回归测试](../internal/media/physical_test.go) |

## 九项跨工具与复核问题

| 原复现项 | 当前行为 |
| --- | --- |
| P1-1 复制多值列再粘贴 | [列编辑](../internal/uiapp/edit.go)保留作词、厂牌、ISRC 和语言等多值，支持值内分号与反斜杠。[表格粘贴](../internal/uiapp/cells.go)原样回贴没有差异，单值列需要合并多值时要求先手工核对 |
| P1-2 ID3v2.4 多段 UTF-16 | [文本解码](../internal/media/tag_text.go)按段处理字节序标记，保留正文字符。第二位艺人、作曲和 ID 的开头不再带隐藏字符 |
| P1-3 ID3 原始年份、评分 | [年份转换](../internal/media/id3_convert.go)识别 TORY 与 TDOR。[评分](../internal/media/id3_rating.go)展示 POPM 账户和播放计数，只改唯一账户的评分字节。多个账户或多种评分并存时拒绝合并改写，保留可安全转换的原帧 |
| P1-4 旧名和演奏者 | [别名与角色](../internal/media/vorbis_fields.go)识别旧专辑艺人键、同一乐器的多人署名及无角色条目。改一组时保留其他组的大小写和顺序，M4A 也能写入共用演奏者项。MP3 识别 MusicBrainz 发行类型与状态别名 |
| P1-5 署名、艺人列表和 ID | [署名检查](../internal/media/credits.go)对照显示名、独立姓名和 ID。预览和体检提示可能的不同步，允许保留有意使用的显示名 |
| P1-6 一轨多部作品 | [整专解析](../internal/match/brainz_release.go)分组保留作品、乐章、次序和各自 ID。写单组时由用户[选择关联作品](../internal/uiapp/album_works.go)，不按返回顺序覆盖 |
| P1-7 跨目录发行与轨号 | [体检](../internal/organize/health.go)可按发行 ID 跨目录归组，提示同一目录混入的不同版本。隐藏第 0 轨计入总数，0、1 两轨对应总数 2。重复轨号和缺轨仍需核对 |
| P1-8 不完整的 iTunes 曲目表 | [整专读取](../internal/match/album.go)去重并排除非音频条目，实际首数与声明不一致时列出两者并停止。已测 2/3、200/201、重复条目和音乐视频混入 |
| P1-9 Opus 两套增益 | [响度预览](../internal/uiapp/gain.go)默认保留旧 ReplayGain，出现并存风险时取消默认勾选。明确选择迁移才移除相应旧值，取消新 R128 字段也取消对应移除项。见[界面回归](../internal/uiapp/edition_review_test.go) |

## 验证结果与边界

- **写入与回读。** 在 D 盘隔离目录使用 81 个静音样本。50 个写入，29 个无差异，2 个多账户或混合来源评分改写按预期被拒。50 份备份均与原件逐字节一致。用 FFmpeg 流复制计算音频 SHA-256，写后与备份全部相同。用 Mutagen 1.47.0 独立核对字段，M4A 只改曲名时六个自定义项仍为六个。未扫描个人曲库。
- **原始复现与窗口。** Windows 原生界面专项测试 33 项通过，包括两项用临时 Go overlay 载入的原审计用例。覆盖 7 对迁移样本、12 对总数与轨号样本和 13 列回贴。回贴用实际序列化和解析函数，未操作系统剪贴板。窗口检查覆盖 990 × 640 和 2560 × 1440。
- **本地分析。** 同一段合成噪声的 MP3 与 FLAC、Opus 分别得到 98.8% 和 96.3% 相似度，复查时四份指纹均命中缓存。16 位和 24 位样本用 FFmpeg 分轨后按序拼接解码数据，均与原 PCM 逐字节一致。节拍、调性和指纹测试覆盖可控输入，未测真实歌曲命中率。
- **目录归档。** [复制、移动、冲突和中断回退](../internal/library/archive_commit_test.go)使用临时曲库和真实文件，另测[歌单与 CUE 引用](../internal/playlist/relocate_test.go)、移动后的草稿及旧备份恢复。仅在 Windows 同卷实测。未实测跨物理磁盘移动、网络盘或断电。Linux amd64 和 macOS arm64 仅交叉编译核心包。
- **公开元数据。** 用 [MusicBrainz 示例](https://musicbrainz.org/doc/MusicBrainz_API)的 TOC 计算 Disc ID，实查取得 5 个发行候选，首个版本取得 12 轨。用[公开列表样例](https://github.com/RayQuantum/TS3AudioBot-Plugin-Netease-QQ)核对 QQ 专辑 3/3、QQ 歌单 223/223、网易云歌单 10/10。网易云专辑请求返回 `-462`，成功响应以模拟数据验证。需要登录时可[导入自有曲目表](../GUIDE.md#按专辑或歌单核对歌词)，歌词仍受来源可用性影响。歌词配对与复查用模拟响应，未实测登录账户、Discogs 或 AcoustID 授权请求。
- **保存耗时。** [同条件短测](../PERFORMANCE.md#标签互操作与物理字段保护)中，带备份的普通 FLAC 由 10.07 变为 10.10 毫秒，带六个自定义项的 M4A 由 13.87 变为 14.78 毫秒。未测大目录归档和分轨吞吐量，也未做全量回归。
