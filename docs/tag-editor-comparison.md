# MeikoTag 与 8 款音乐标签工具的功能对照

2026-12-22 · Windows 桌面版 · 核对基线为 `c15542f` 和调研时的本地改动

## 12 月 22 日的修复与验证

下表列出在 Windows 工作区实现的四组改动。[使用手册](../GUIDE.md#筛选与批量规则)介绍操作入口，[批量整理实测](tag-workbench.md)记录了从筛选到撤销的过程。

| 优先级 | 已落实的改动 | 检查方式 |
| --- | --- | --- |
| P0 | MP3 的录音、发行标识兼容，冲突时交给用户选择 | [ID3v2.3、v2.4 读写、TagLib 交叉回读与备份检查](../internal/media/musicbrainz_test.go) |
| P0 | 组合筛选、可复用规则和自定义列，筛选后直接处理结果 | [规则和专辑署名保护](../internal/organize/rules_test.go)与[列表、预览、暂存、整组撤销](../internal/uiapp/workbench_test.go) |
| P1 | 旧编码修复、繁简转换、共用封面、逐首缩放转码和多图管理 | [图片处理](../internal/artwork/adjust_test.go)与[图片顺序、描述、主图和音频保留](../internal/media/gallery_test.go) |
| P1 | 选区共同值只补空、跳过伴奏歌词、按报告整组重选 | [返回不丢输入、清除确认和报告重选](../internal/uiapp/workbench_review_test.go)，[歌词请求检查](../internal/match/instrumental_test.go) |

曲库体检、查重、标签迁移、CUE 曲目表导入和歌单联动也已有实现。缺轨清单、声纹查询和其他后续改动见 [12 月 23 日的互操作短测](open-source-tagging-audit.md)。以下保留改动前的样本、判断和建议。

## 调研时的判断

当时最容易造成误写的是 MP3 中的 MusicBrainz 标识。批量操作中，条件筛选、可复用的规则和自定义列能连起来用，先在列表里找出问题，再根据每首歌的原值生成修改，最后逐项核对差异。

例如，选中几张专辑后，筛出「有艺术家、缺专辑艺术家」的曲目。对整张专辑艺人一致的歌曲，一次填入各自的艺人。合集、多人合作和只选了部分曲目的专辑留给用户核对。下一批文件可以复用同一套规则。

对照对象包括 Mp3tag、MusicBrainz Picard、Kid3、TagScanner、音乐标签 PC 版、Music Tag Web、beets 和 One Tagger。优先级按能省多少重复操作、写入风险和现有能力能否复用判断。竞品依据来自开发者文档、项目说明和注明出处的社区示例，未逐个安装。MeikoTag 依据本地代码和文档，其中 MP3 标识问题做了短测。没有使用真实曲库或向外部服务提交音频。

## 改动前复现的互操作问题

[Mp3tag 的字段映射](https://docs.mp3tag.de/mapping/)和 [Picard 的字段映射](https://picard-docs.musicbrainz.org/en/latest/appendices/tag_mapping.html)对这两个标识的 MP3 写法一致。基线版本的原生 ID3 读写把同一含义当成了不同字段。

| 标识 | Mp3tag 和 Picard 使用的 ID3 帧 | 基线版本新增的帧 |
| --- | --- | --- |
| MusicBrainz 录音 ID | `UFID:http://musicbrainz.org` | `TXXX:MUSICBRAINZ_TRACKID` |
| MusicBrainz 发行 ID | `TXXX:MusicBrainz Album Id` | `TXXX:MUSICBRAINZ_ALBUMID` |

**用户影响**　从其他编辑器转入的 MP3 即使已有标识，选择「只填入空字段」仍可能勾选新的 ID。确认保存后，另一个读取器可能同时看到新旧两套值。只读回 MeikoTag 自己写入的字段无法发现这类冲突。

**复现**　用 1 秒静音 MP3 分别构造 ID3v2.3 和 v2.4。每种版本各有一份只有曲名的对照样本，一份带上述两种通行帧的样本。用模拟的 MusicBrainz 候选提供不同的新值，经过 [ForTrack](../internal/match/resolve.go) 的仅填空逻辑和开启备份的 [Save](../internal/media/save.go)，再用 TagLib 和原始帧检查。

- 两份已有标识的样本都生成了两项本应跳过的变更。保存后 TagLib 对每种标识均读出旧值和新值，原始帧也同时存在。两份空白对照均只读出新值。四份样本的音频区字节均未改变。
- [原生 ID3 解析](../internal/media/id3.go)没有把该 UFID 映射成录音 ID，把带空格的发行 ID 描述转成了大写带空格的键。[匹配结果](../internal/match/album.go)使用带下划线的键，比较时无法认出同一字段。
- 范围限于这组 MP3 和原生读写路径。没有实测 Picard 或 Mp3tag 客户端的显示效果，也没有推断 FLAC、M4A 或其他标签都存在同样问题。

**当时的验收条件**　兼容读取通行写法和 MeikoTag 旧写法。已有值时仅填空应产生零项 ID 修改。遇到两套不同的值要提示冲突，显式替换后每种标识只有一个有效值。修改曲名时保留原标识、其他来源的 UFID 和未知帧。

## 最初列出的五项优先功能

| 顺序 | 用户想完成的事 | 改动前的 MeikoTag | 建议的首版范围与竞品依据 |
| --- | --- | --- | --- |
| 1 | 找到有特定问题的一批歌 | [关键词搜索和固定筛选](../internal/library/store.go)可叠加。「标签不全」只查曲名、艺术家和专辑。 | 用字段、条件、值组成筛选行，支持缺失、包含、相等、数值范围、全部或任一满足。常用条件可收藏。参考 [Mp3tag 筛选](https://docs.mp3tag.de/filter/)。 |
| 2 | 按每首歌的原值批量改标签 | [普通批量编辑](../internal/uiapp/batch.go)提供 10 个固定字段，留空表示保留。[快速整理](../internal/uiapp/tools.go)可单曲清空格、转半角、复制艺术家。歌词查找替换不能直接用在整批标签上。 | 支持扩展和自定义字段，明确区分保留、填空、覆盖、清除。加入字段复制、前后缀、文本或正则替换、多值拆分与去重，按顺序保存成预设。参考 [Mp3tag 动作组](https://docs.mp3tag.de/actions/)、[扩展标签](https://docs.mp3tag.de/extended-tags/)和[音乐标签 PC 版](https://www.cnblogs.com/vinlxc/p/11347744.html)。 |
| 3 | 在同一屏核对整张专辑 | [列表](../internal/uiapp/track_row.go)可直接编辑曲名、艺术家和专辑。左侧序号是结果行号，无法代替真实音轨号。[扩展页](../internal/uiapp/inspector.go)已经可以添加自定义字段。 | 让用户勾选、调整、保存列布局。先给「专辑校对」布局加碟号、音轨号、专辑艺术家、日期、厂牌和 ISRC。支持按碟号和音轨号做数值排序。参考 [Mp3tag 列设置](https://docs.mp3tag.de/customization/file-list/)及[面板配置](https://docs.mp3tag.de/customization/tag-panel/)。 |
| 4 | 统一中文标签与旧文件编码 | [ID3](../internal/media/id3.go)已有部分旧编码识别，[歌词](../internal/lyrics/encoding.go)可选编码。普通音乐标签缺少逐字段选择编码、预览修复和繁简转换。 | 分开提供「乱码修复」和「繁简转换」。先预览原文与候选，不默认改艺名、日文汉字或歌词。参考 [Mp3tag 代码页转换](https://docs.mp3tag.de/actions/convert-codepage/)和[音乐标签 PC 版](https://www.cnblogs.com/vinlxc/p/11347744.html)。 |
| 5 | 给整张专辑统一内嵌封面 | 已能读取目录封面、联网取图、批量嵌入和导出主图。[编辑器](../internal/uiapp/inspector.go)围绕一张主图操作，缩略图缩放用于显示。 | 先允许把一张本地图应用给选区，按最长边缩小或转 JPEG，显示处理前后尺寸和大小。再做封底、碟面、册页的顺序、类型和描述。参考 [Mp3tag 多图管理](https://docs.mp3tag.de/menus/cover/)、[封面调整](https://docs.mp3tag.de/actions/adjust-cover/)和 [TagScanner](https://www.xdlab.ru/en/)。 |

前三项可复用[差异预览](../internal/uiapp/plan.go)和[草稿撤销](../internal/uiapp/history.go)。首版可从选区开始，扩展字段在后台分批读取，区分「未核对」与「确实为空」。只对用户确认的变更按文件合并保存一次，保留原有校验、冲突检测和备份选项。不要为显示自定义列在界面线程逐行打开音频。

### 三项批量操作的原始需求

- **显示选区的共同值**　同一张专辑中有 11 首写了同一家厂牌、1 首没写时，提示「11 首相同，1 首为空」，可选仅补缺失项。当时的[批量面板](../internal/uiapp/batch.go)以空输入框开始。参考 [Mp3tag 对不同值的处理](https://docs.mp3tag.de/extended-tags/)。
- **可选跳过伴奏歌词**　[版本匹配](../internal/match/score.go)已识别 Instrumental、Off Vocal、伴奏等字样。让用户决定是否在批量补词时跳过这些歌，保留手动搜索入口。[音乐标签 PC 版](https://www.cnblogs.com/vinlxc/p/11347744.html)已有此选项。
- **从处理报告重新选歌**　当时的[批量报告](../internal/uiapp/report.go)能筛选失败和跳过项、逐首定位。增加「选中这些曲目」，重新预览前复核文件状态，不直接重放上次写入。参考 [One Tagger 的失败项后续处理](https://onetagger.github.io/)。

## 12 月 22 日记录的其他需求

| 用途 | 当时的功能和限制 | 调研建议 |
| --- | --- | --- |
| 专辑检查和查重 | [整专配对](../internal/organize/pair.go)已有一对一匹配与版本冲突检查。仍缺跨专辑的重复曲目、缺轨、重号和同专辑字段不一致清单。 | 参考 beets 的[查重](https://beets.readthedocs.io/en/stable/plugins/duplicates.html)和[缺曲检查](https://beets.readthedocs.io/en/stable/plugins/missing.html)。分开显示完全相同的文件和疑似同一录音，保留现场版、重制版、合辑等差异，先只做报告。 |
| 无标签文件识别 | [当前匹配](../internal/match/score.go)综合文本、版本、时长和 ISRC。只有 `Track01.mp3` 一类文件名时，证据往往不足。 | 参考 [Picard 的 AcoustID](https://picard.musicbrainz.org/)，提供用户主动发起的指纹查询。说明发送的内容，先给录音候选，再单独确认发行版。 |
| 找准发行版本 | [整专搜索](../internal/match/album.go)已有 iTunes 和 MusicBrainz。可手填条码、目录编号，尚缺专门按这些标识定位版本的流程。 | 支持粘贴发行链接或编号，按条码、厂牌目录号核对版本，再考虑 [Discogs 来源](https://docs.mp3tag.de/tag-sources/)和 [Picard 式抓轨日志查询](https://picard-docs.musicbrainz.org/en/v3.0/workflows/workflow_extractor_log.html)。游戏原声可参考 [Mp3tag 社区的 VGMdb 脚本](https://community.mp3tag.de/t/ws-vgmdb/9731?page=9)，需另查来源可用性。 |
| 目录归档 | [命名模板](../internal/organize/template.go)只处理同目录文件名。已有按文件名反向提取。 | 参考 [Picard 文件整理](https://picard-docs.musicbrainz.org/en/latest/config/options_filerenaming.html)和 [Kid3](https://kid3.kde.org/)，支持按「专辑艺术家 / 年份与专辑 / 碟号 / 音轨与曲名」预览目标目录。先处理冲突、附件归属、备份和 ECHO 路径关联。 |
| 表格和歌单交换 | [ECHO 标签表](../internal/echo/table.go)可导入 CSV、TSV 和导出 TSV，每份最多 200 首、1 MiB。[本地文件](../internal/library/table.go)也能按文件名在选区内匹配。 | 另加自选列、列名映射和分批导出，支持从所选顺序新建 M3U8。保留 ECHO 表的原有限制与歧义检查。参考 [TagScanner](https://www.xdlab.ru/en/)和 [Kid3](https://kid3.kde.org/)。 |
| 边听边标记 | 已有试听、快捷切歌及流派、情绪、调性等字段，缺少一键赋值的个人标签面板。 | 参考 [One Tagger 的 Quick Tag](https://onetagger.github.io/)，把常用流派、情绪和自定义值绑定按键，快速加入草稿并可撤销。 |
| 旧设备兼容 | 原生 ID3 路径通常沿用现有版本。缺少面向用户的版本转换、多值分隔和不兼容字段预览。 | 参考 [Kid3 的版本转换](https://kid3.kde.org/)和 [Picard 的 ID3 设置](https://picard-docs.musicbrainz.org/en/latest/config/options_tags_compatibility_id3.html)。先显示哪些字段会丢失或合并，再允许选择输出方案。 |
| 整轨和自动化 | [ECHO 导入](../internal/echo/catalog.go)跳过 CUE 分轨。[命令行](../main.go)用于指定索引和打开文件。 | [Music Tag Web](https://github.com/xhongc/music-tag-web)提供 CUE 分轨，[Kid3](https://kid3.kde.org/)有脚本和命令行，beets 有 [ReplayGain 分析](https://beets.readthedocs.io/en/stable/plugins/replaygain.html)。建议按需求单独规划。CUE 可先只读导入曲目表，避免多个分轨改写同一个音频。 |

## 调研时的工作区

- **已有**　逐字打轴、多语言歌词、按字段混选在线来源、整专配对、粘贴曲目表、连续编号、文件名提取、草稿差异与撤销、ECHO 关联和原件备份。入口见[使用说明](../README.md)。
- **开发中**　调研时工作区已有[外置歌词与歌单联动更名](../internal/library/rename_links.go)和[批量歌词格式导出](../internal/organize/lyrics.go)的改动。未验证发布状态。联动更名与按标签跨目录归档、新建播放列表是三种不同需求。
- **验收场景**　同时选中多张专辑，补齐字段并核对各碟曲序，逐首取消不需要的字段后统一保存。
