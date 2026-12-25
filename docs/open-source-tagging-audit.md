# MeikoTag 开源标签工具对照与互操作短测

2026-12-23 · Windows · 修复前基线 `8ad8445` · [12 月 22 日的对照记录](tag-editor-comparison.md)

> 后续的版本核对、目录归档、分轨与其他互操作改动见[12 月 25 日复核](tagging-implementation.md)。本页保留当时的复现条件和结果。

## 工作区修复与复测

下表列出本地工作区的修复和验证依据。后文保留基线版本的复现步骤和结果。

[操作手册](../GUIDE.md#整理与导出) · [代码边界](../MAP.md) · [同条件保存基准](../PERFORMANCE.md#发行识别与标签互操作)

| 需求 | 入口和结果 | 核对依据 |
| --- | --- | --- |
| 同名发行版与重复录音 | 交换模拟请求的发行顺序后，日版始终保留 JP 和 2001-10-10。已有标识不能核实时阻止自动拼接标签和封面。手选可区分同一录音的不同轨位 | [发行保护](../internal/match/release_guard_test.go)、[重复轨位和显示上限](../internal/match/positions_test.go) |
| 字段互操作与预检 | 合辑、发行地、日期、角色和编号采取统一逻辑字段。扩展页处理冲突。文件页可对原生 MPEG 做 ID3v2.3 ↔ v2.4 预检、确认并强制备份 | [跨格式回读](../internal/media/tag_interop_test.go)、[ID3 预检](../internal/media/id3_convert_test.go)、[确认、强制备份与恢复](../internal/uiapp/id3_convert_test.go) |
| 发行定位、古典和原声 | `Ctrl+Shift+M` 支持 MusicBrainz 与 Discogs 的发行链接、编号、条码、厂牌目录号，按已有版本刷新并复制缺曲清单。按来源导入作品、乐章、演奏与制作角色 | [发行查询与曲目解析](../internal/match/album_lookup_test.go)、[免重复计数的分段与独立乐章](../internal/match/discogs_positions_test.go)、[末轨检查](../internal/uiapp/tagging_views_test.go) |
| 表格与拆分 | `Ctrl+Alt+C` 复制，`Ctrl+Shift+V` 按列粘贴，`Ctrl+Alt+S` 拆分合作艺人、版本和碟号，预览后整组暂存、撤销 | [12 行选区](../internal/uiapp/cells_test.go)、[空行、列映射及拆分](../internal/organize/cells_test.go) |
| 主图和附件 | 在整专结果中点「比对与多图」，按需加载原图或缩略图。保留未替换附件，防止自动降级。深入体检区分相似图和不同设计 | [图片列表解析](../internal/match/art_test.go)、[多图写入及分类](../internal/uiapp/release_art_test.go) |
| 指纹识别 | `Ctrl+Alt+M` 仅在主动查询时提取本地指纹。可只选录音，也可继续核对发行及具体轨位 | [查询内容和服务隔离](../internal/match/acoustid_test.go)、[重复录音与本机工具](../internal/uiapp/fingerprint_test.go) |
| 试听和歌单 | `Alt+1` 至 `Alt+6` 追加情绪、流派或个人标签。`Ctrl+Alt+E` 按屏幕顺序另存同卷相对路径 M3U8 | [快捷标签](../internal/uiapp/quick_tags_test.go)、[歌单顺序与防覆盖](../internal/library/export_playlist_test.go) |
| 单曲与整专响度 | `Ctrl+Alt+G` 计算 ReplayGain，Ogg Opus 写 R128。整专按测量块重新计算，发现冲突、已知缺轨或失败即停止 | [门限与峰值](../internal/analysis/album_test.go)、[选区完整性和取消](../internal/uiapp/gain_test.go) |
| 条件命名和目录归档 | `Ctrl+R` 开启条件模板可在原目录实际改名。`Ctrl+Alt+R` 只读列出跨目录目标、冲突、附件、备份、歌单和 ECHO 影响 | [模板边界](../internal/organize/archive_test.go)、[目录无写入检查](../internal/library/archive_test.go) |

**复测结果**　重新构造相同的 11 份静音样本。仅填空时，已有的 FLAC 总数、MP3 合辑与发行地、人员署名、组合编号共 7 份均无写入。3 份空白编号与 1 份明确修改年份的文件实际保存，4 份备份与写入前逐字节一致。TagLib 和 Mutagen 交叉核对了 ID3、FLAC 及 MP4 底层字段。11 份音频流复制后的 SHA-256 均未变。另测 M4A 的单改编号、单改总数、清除任一半、前导零、组合输入和越界拒绝。M4A 按数值回读，MP3 文本保留前导零。

**乐章与响度**　用 Mutagen 在 MP3、FLAC、M4A、Ogg Vorbis 和 Opus 静音文件上复读预设的单曲、整专增益。Opus 为 R128，其余四种为 ReplayGain。另在 M4A 上更改乐章名、乐章号、总数和显示开关，检查 `©mvn`、`©mvi`、`©mvc` 和 `shwm` 的新值，同时保留 `©wrk`。ID3v2.3、v2.4 的 `MVIN` 用组合编号读写。参见 [TagLib 原生字段映射](https://github.com/taglib/taglib/blob/master/taglib/mp4/mp4itemfactory.cpp)、[Picard MP4](https://github.com/metabrainz/picard/blob/master/picard/formats/mp4.py) 和 [Picard ID3](https://github.com/metabrainz/picard/blob/master/picard/formats/id3.py)。[Discogs 曲序规则](https://support.discogs.com/hc/en-us/articles/360005055373-Database-Guidelines-12-Tracklisting)中的同轨连续分段用模拟响应验证，保留原编号和标题，曲数只计一次。

**验证边界**　Windows x64 原生配置构建，针对性短测覆盖工作区、联网模拟、整理、媒体、歌单、响度和依赖边界。界面测试检查了 990 × 640 窗口，并用 2560 × 1440 视图复核。用公开的 [Become Desert 发行版](https://musicbrainz.org/release/987f3e2d-22a6-4a4f-b840-c80c26b8b91a)实查到 1 首曲目，按[录音 ID](https://musicbrainz.org/recording/d90bc0ff-c7d9-4c09-a12b-d46f46f7281d)反查到 4 个发行版本，[Cover Art Archive](https://coverartarchive.org/release/987f3e2d-22a6-4a4f-b840-c80c26b8b91a)返回 2 条图片记录。此前查询遇到过 HTTP 503 和超时。Discogs 和 AcoustID 带凭据请求采用模拟服务，未使用个人密钥或曲库。指纹提取用本机工具和静音样本，整专门限与增益用数值样本，未验证真实歌曲识别率或播放器听感。未跑全量回归。

## 修复前的「只填空」问题

在 `8ad8445` 上，「只填空」有两种误判。遇到同名发行版时，单曲匹配忽略了文件里已有的发行 ID。遇到其他编辑器写入的标签时，部分已有字段被当成了空值。

## 调研时已有的能力

[使用手册](../GUIDE.md)和[项目地图](../MAP.md)已覆盖组合筛选、规则预设、列布局、按字段取舍、多图、查重、按轨号体检、音质升级时迁移标签、CUE 曲目表导入、外置歌词和歌单联动更名。继续比较时只计仍需用户手工完成的步骤。

| 基线版本已支持 | 当时仍须手工处理 |
| --- | --- |
| 按文件或编码音频区摘要查重 | 文件换过编码、只剩 `Track01` 时，按声音找录音 |
| 按本地碟号、轨号和总数查缺 | 没有总数时找出缺失的末曲，列出曲名，辨认不同版本的加曲 |
| 搜专辑、选发行版、配对曲目 | 已有准确发行链接、条码或目录号时直接定位，日后按原版本刷新 |
| 按表头解析曲目表、逐格编辑、导入 ECHO 表 | 把表格中连续两列直接贴到列表选区，自行指定目标字段 |
| 按模板同目录改名、迁移已有歌单 | 条件目录归档、把当前选区按显示顺序另存为新歌单 |
| 向 ECHO 回传缺失的分析结果 | 为其他播放器计算并写入单曲、整专 ReplayGain |

## 修复前的发行版混用（P0）

**样本**　文件已有日版发行 ID，曲名 Sun、艺人 Blue、专辑 Sky、时长 180 秒，未填日期和发行地。用模拟 HTTP 返回同一录音的两版 Sky，其他来源返回空列表。使用默认 96% 门槛、仅标签、只填空，依次调用 `SearchBatch → ResolveBatch → ForTrack`。

| 模拟返回顺序 | 交给自动判断的候选 | 匹配分 | 建议补入 | 保留的本地发行 ID |
| --- | --- | --- | --- | --- |
| 日版、美版 | 1 条 | 100 | JP、2001-10-10 | 日版 |
| 美版、日版 | 1 条 | 100 | US、2019-02-01 | 日版 |

两次均未要求手选。第二次如果接受建议，日版 ID 将配上美版的日期与发行地。这里只生成了补丁，未执行联网写入。提高最低分无法解决这个例子。

- [查询构造](../internal/match/score.go)只带曲名、艺人、专辑、ISRC、时长和文件名推断标记。[MusicBrainz 单曲来源](../internal/match/client.go)每个录音只留下一个发行版，仅当专辑名相似度更高才换掉首项。[自动判断](../internal/match/automatic.go)看不到被提前丢弃的版本。[只填空](../internal/match/resolve.go)保护了非空 ID，但日期和发行地仍可来自其他版本。
- 可参考 [beets mbsync](https://github.com/beetbox/beets/blob/master/beetsplug/mbsync.py)按发行 ID 取专辑、按发行曲目 ID 定位曲目。[Picard 的元数据解析](https://github.com/metabrainz/picard/blob/master/picard/mbjson.py)区分录音、发行曲目、发行组和艺人。两者的内部键名不宜直接照搬，MeikoTag 的 `MUSICBRAINZ_TRACKID` 表示录音。
- **验收**　交换返回顺序，已有唯一匹配的日版 ID 时结果始终相同。若本地 ID 与所有候选冲突，或缺 ID 且同名多版难以区分，将日期、发行地、碟轨号、发行 ID、封面留待手选。只补歌词仍可沿用已核实的同录音规则。冲突保护也要覆盖手动混选、批量指定来源和整专配对。

## 修复前的字段误判和重复值（P0）

| 样本与操作 | 基线版本的结果 | 修复验收 |
| --- | --- | --- |
| FLAC 有 `TOTALTRACKS=10`、`TOTALDISCS=1`，只填空候选给出 12 轨、2 碟 | 仍新增 `TRACKTOTAL=12`、`DISCTOTAL=2`，两套同时存在。[Picard 读取逻辑](https://github.com/metabrainz/picard/blob/master/picard/formats/vorbis.py)在这组冲突中优先取前者。[本地体检](../internal/organize/health.go)取后者 | 同义字段只填空应为零变更。原文件已有矛盾时提示核对，未确认前保留两套原值 |
| MP3 v2.3、v2.4 有 `TCMP=1`、`TXXX:MusicBrainz Album Release Country=JP`，模拟只填空候选给出 0、US | TagLib 各读出两个值，合辑为 1 和 0，发行地为 JP 和 US。另测一首完整的单轨专辑，只有 TCMP 时[补专辑艺术家的规则](../internal/organize/rule_review.go)没有合辑提示，补入等价的内存字段后出现提示 | [原生 ID3](../internal/media/id3.go)和[自定义名称映射](../internal/media/musicbrainz.go)兼容两套写法。既有合辑标记参与规则审阅，发行地参与只填空。参照 [TagLib 帧映射](https://github.com/taglib/taglib/blob/master/taglib/mpeg/id3v2/id3v2frame.cpp)及 [Picard ID3](https://github.com/metabrainz/picard/blob/master/picard/formats/id3.py) |
| MP3 v2.3 的 IPLS、v2.4 的 TIPL 已有编曲 Original，只填空候选给出 New | 两版都新增 `TXXX:ARRANGER`，TagLib 读出 Original 和 New。原制作人及吉他手仍在 | 按角色识别编曲，避免另添同义值。显式改编曲时保留制作人、乐器、其他参与者和未知角色。参照 [Picard 角色处理](https://github.com/metabrainz/picard/blob/master/picard/formats/id3.py) |
| MP3 v2.3 有 `TYER=2001`、`TDAT=3112`，将日期明确改成 `2025` | MeikoTag 显示 2025，旧月日仍在。TagLib 和 Mutagen 都读成 2025-12-31 | 先展示日期的完整精度。明确改为仅年份时一并处理关联帧，修改其他字段不动日期。参照 [Mutagen 日期转换](https://github.com/quodlibet/mutagen/blob/main/mutagen/id3/_tags.py) |

共同要求是让详情、只填空、体检、组合筛选和保存校验对同一逻辑字段给出一致结果。保留原始字段来源，避免读取时直接丢弃冲突值。无需改动的文件跳过保存，有改动时仍按文件合并一次，沿用备份、回读和冲突复核。

## 修复前的总轨数和总碟数兼容问题（P1）

给未编号文件补入第 3 轨共 12 轨、第 1 碟共 2 碟。MeikoTag 与 TagLib 的通用字段接口都能读到四项，检查底层结构才看出区别。

| 容器 | 本次新写结果 | 其他工具采用的编号位置 |
| --- | --- | --- |
| MP3 v2.3、v2.4 | `TRCK=3`、`TPOS=1`，两个总数另写入 TXXX | [Picard ID3](https://github.com/metabrainz/picard/blob/master/picard/formats/id3.py)采用 `TRCK=3/12`、`TPOS=1/2` |
| M4A | `trkn=(3,0)`、`disk=(1,0)`，总数写到两个 iTunes 自定义字段 | [Picard MP4](https://github.com/metabrainz/picard/blob/master/picard/formats/mp4.py)读取和写入 `trkn=(3,12)`、`disk=(1,2)` |

只读取组合编号的客户端可能看不到总数。已有组合编号的 MP3 v2.4、M4A 两个对照样本均未产生多余补丁。建议新写时按容器生成组合编号，补测只改轨号、只改总数、清除总数、保留前导零和已有独立总数冲突的情形。用户没有编辑编号时原样保留。

## 调研时的功能优先级

下表保留原始建议。实现情况和验证范围见[工作区修复与复测](#工作区修复与复测)。

| 顺序 | 用户操作与首版验收 | 可借鉴的项目与本地入口 |
| --- | --- | --- |
| P1 · 1 | **按准确发行版补整专**。粘贴发行链接或 ID、按条码或厂牌目录号查询。列出国家、日期、介质、厂牌、目录号、曲数。选定后可刷新同版，显示缺失曲名及末轨。重复录音优先按发行曲目 ID 配对 | [beets 指定 ID](https://github.com/beetbox/beets/blob/master/docs/guides/tagger.rst)、[缺曲清单](https://github.com/beetbox/beets/blob/master/docs/plugins/missing.rst)、[MusicBrainz 检索字段](https://musicbrainz.org/doc/MusicBrainz_API/Search/ReleaseSearch)。[整专接口](../internal/match/album.go)已有按 ID 取详情的后半段，仍缺直接入口和完整字段提取 |
| P1 · 2 | **从表格粘贴到选区**。复制 12 行作曲、编曲，选中首格后映射两列，逐行预览。遇到空单元格默认保留原值，清空另选。行数不符或排序改变时停止，不循环填充，整组可撤销 | [puddletag 单元格粘贴](https://docs.puddletag.net/source/menus.html)。[曲目表解析](../internal/organize/delimited.go)要求曲名加另一已知列。选区粘贴需按固定曲目 ID 对齐，避免依赖曲名 |
| P1 · 3 | **拆分署名与版本**。把 `夜航 (Live)` 的版本、`A feat. B` 的合作艺人、专辑名里的 Disc 2 分别提取到目标列。原文与拆分结果同时展示，已有目标不静默覆盖，允许保留标题里的版本 | [Quod Libet / Ex Falso](https://github.com/quodlibet/quodlibet/blob/main/quodlibet/qltk/edittags.py)。本地[匹配](../internal/match/identity.go)已识别部分合作署名，[规则](../internal/organize/rules.go)可以组合复制和正则，缺一套可直接预览的拆分操作 |
| P1 · 4 | **同版高清封面与附件**。先对照当前主图，显示分辨率、类型和来源。可选封底、碟面、册页。相似图和不同设计分开，低分辨率不自动替换高清原图 | [SACAD 候选排序](https://github.com/desbma/sacad)、[Picard 图片类别](https://picard-docs.musicbrainz.org/en/latest/config/options_cover_art_archive.html)。本地[整专](../internal/match/album.go)取主封面，[深入体检](../internal/organize/health.go)比较图片字节摘要，同图重新压缩也可能被报为不一致 |
| P2 | **无标签文件听音识别**。用户主动发起后，用时长和声学指纹查询，先确认录音再挑发行版。首次说明发送内容，默认不提交指纹关联 | [beets Chroma](https://github.com/beetbox/beets/blob/master/docs/plugins/chroma.rst)。[现有摘要](../internal/media/compare.go)用于字节比较。新功能还需评估解码、服务授权和请求限制 |
| P2 | **边听边标记与导出歌单**。常用情绪、流派、个人标记绑定快捷键，按一次加入草稿。按当前显示顺序另存相对路径 M3U8 | [One Tagger](https://github.com/Marekkon5/onetagger)、[Nickvision Tagger](https://github.com/NickvisionApps/Tagger)。复用[快捷键](../internal/uiapp/shortcuts.go)、[历史](../internal/uiapp/history.go)，与已有歌单路径替换分开 |
| P2 | **兼容性预检与整专响度**。先报告 ID3 版本转换、多值合并、日期和角色可能丢失的内容。响度另做单曲、整专两种结果预览 | [Kid3](https://kid3.kde.org/)、[beets ReplayGain](https://beets.readthedocs.io/en/stable/plugins/replaygain.html)。现有[分析](../internal/analysis/measure.go)服务于 ECHO，不能直接把单曲响度当成整专增益 |
| 专项 | **原声、古典与归档**。原声先按目录号和发行版本定位，古典音乐保留作品、乐章及演奏角色。归档先做条件模板和只读目录预览，逐项列出同名、附件、备份、歌单和 ECHO 关联影响 | [beets Discogs](https://github.com/beetbox/beets/blob/master/docs/plugins/discogs.rst)、[Classical Extras](https://github.com/metabrainz/picard-plugins/blob/2.0/plugins/classical_extras/Readme.md)、[Ex Falso 模板](https://quodlibet.readthedocs.io/en/quodlibet-4.6/guide/commands/exfalso.html)。[当前模板](../internal/organize/template.go)缺字段即停止，仅同目录更名 |

## 基线版本的验证范围

- 读取上游源码和文档，未逐个安装客户端。资料链接指向上游分支或文档，后续可能变更。未核验第三方接口上线可用性。
- 用 FFmpeg 生成 1 秒静音样本，Mutagen 1.47.0 构造和检查原始标签。通过项目的 `media.Read → match.Resolved.ForTrack → media.Save` 路径，以模拟候选验证字段语义。合辑和编曲等候选为人工构造，不能据此推断某个在线来源会返回这些字段。
- 共 11 份文件，其中 MP3 8 份、M4A 2 份、FLAC 1 份。9 份执行保存且备份与保存前逐字节相同，2 份组合编号对照未写入。11 份音频经 FFmpeg 流复制计算的 SHA-256 均与源样本一致。另用项目所依赖的 TagLib 交叉读取。
- 同名发行版顺序测试单独用模拟网络执行。未使用个人曲库、上传音频或测试真实联网命中率，未做界面验收。这些数字只统计改动前的样本。修复后的保存耗时见[性能记录](../PERFORMANCE.md#发行识别与标签互操作)。
