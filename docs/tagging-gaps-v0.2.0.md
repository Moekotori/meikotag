# MeikoTag v0.2.0 后续缺口与复核

2026-12-25 · Windows x64 · 基线 [676a934](https://github.com/Moekotori/meikotag/commit/676a934da1af3410c959d4f6a90acbf23e16f0aa) · [上一轮实现](open-source-tagging-audit.md) · [使用手册](../GUIDE.md)

> **后续进展**　4 项 P0、9 项 P1 和 7 项功能已在工作区实现。见[修复、入口和验证范围](tagging-implementation.md)。下文保留 v0.2.0 的复现条件与原始结果，便于回归对照。

**先修四处误写风险，再做跨专辑批量刷新。** 本轮发现，整专匹配能拦截的发行冲突，在标签迁移里可能被默认勾选。文件保存也有类似差异，应用内回读一致，外部工具仍可能读到两套字段。扩大批量范围前，先让不同入口对同一文件给出相同判断。

下文的 P0、P1 是建议的处理顺序。P0 包括默认选错、错误放行和保存后出现意料外字段。P1 包括条件性误判、信息表达不完整及操作不一致。最后一节单列新功能，便于区分已经复现的问题和产品建议。

## P0　可能误写的四处路径

### 1. 音质升级把不同发行当作可靠配对

两份临时 FLAC 的曲名、艺人、专辑、时长和轨号相同。新文件缺厂牌、目录号、条码、日期和发行地，旧文件有这些字段。用临时 SQLite 曲库执行旧目录扫描和迁移预览，使用界面默认的只填空选项。

| 唯一变化 | 整专配对 | 迁移报告和预览 |
| --- | --- | --- |
| Discogs 发行号分别为 1001、1002 | 不信任 | 可靠配对，默认勾选，无警告 |
| MusicBrainz 发行 ID 相同，发行曲目 ID 不同 | 不信任 | 可靠配对，默认勾选，无警告 |
| MusicBrainz 发行组 ID 不同 | 不信任 | 可靠配对，默认勾选，无警告 |
| MusicBrainz 发行 ID 不同 | 不信任 | 不同发行，取消勾选并提示核对 |
| Discogs 发行号相同 | 可匹配 | 可靠配对，默认勾选 |

前三组都建议把旧版五个字段补给新版。[预览生成](../internal/uiapp/plan_local.go#L137)会勾选有差异且没有警告的行。目标缺 Discogs 发行号时，默认「个人标签」还会带入旧版的发行号。[歌单迁移](../internal/uiapp/collection_playlist.go#L42)直接使用全部可靠配对，因此即使在标签预览中取消某行，另存歌单仍可能包含该映射。实际测试止于预览，未改写歌单。

另测开启「允许覆盖」的情况。新文件主图 2560 × 1440，旧图 256 × 256。程序能判断分辨率下降，迁移预览仍默认勾选且无警告。默认只填空不会替换已有主图。

**验收**　让[查重和迁移](../internal/organize/collection.go#L35)、[迁移字段筛选](../internal/organize/transfer.go#L14)、[预览](../internal/uiapp/collection_transfer.go#L78)和歌单沿用[已有发行冲突判断](../internal/match/release_guard.go#L34)。冲突配对不能直接用于歌单，也不能默认带入版本字段。需要人工确认的低清替换默认不选。保留相同发行的正常路径。

### 2. 自动补全没有用上发行组，多个 ISRC 受返回顺序影响

- 用 MusicBrainz [公开录音查询](https://musicbrainz.org/ws/2/recording/?fmt=json&limit=10&query=rid%3Ad90bc0ff-c7d9-4c09-a12b-d46f46f7281d)的原始 JSON 离线回放。4 个发行版本分属 2 个发行组，全部给出组 ID。[单曲搜索结构](../internal/match/brainz_positions.go#L8)未读取该字段。人为给本地样本指定正确发行 ID 和错误发行组 ID，候选仍为 100 分，允许补入日期、发行地和发行曲目 ID。没有精确发行 ID 且两个同名版本并列时，现有逻辑能要求手选。
- 另用单候选模拟响应，只有本地发行组 ID，来源组 ID 与本地不同或缺失，默认 96% 门槛下仍有自动补丁。完整的发行 ID 或录音 ID 冲突能拦截。
- 同一模拟录音有两个不同的 [ISRC](https://musicbrainz.org/doc/ISRC)，本地为空。只反转数组，建议值就从 `USABC0100001` 变成 `JPZZZ0200002`。[单曲逻辑](../internal/match/client.go#L404)默认取首项，[整专逻辑](../internal/match/brainz_release.go#L211)仅在唯一时填入。这组顺序测试使用人工构造的数据，公开录音样本只有一个 ISRC。

**验收**　单曲和整专都保留来源发行组。已知冲突阻止自动补版本字段和封面，证据不足提示核对，不凭同组认定同版。多个不同 ISRC 没有本地证据时不自动选首项。交换返回顺序，结果一致。

### 3. Ogg Vorbis 和 Opus 可能同时留下两套总数

原文件有 `TOTALTRACKS=10`、`TOTALDISCS=1`，候选为 12 轨、3 碟。调用 [ForTrack 只填空](../internal/match/resolve.go#L245) 和带备份保存。FLAC 没有改动，Ogg Vorbis、Opus 同时保留原两项并新增 `TRACKTOTAL=12`、`DISCTOTAL=3`。再次读取未标为冲突。[Picard 的 Vorbis 读取逻辑](https://github.com/metabrainz/picard/blob/master/picard/formats/vorbis.py#L223-L231)会优先使用已有的 `TOTALTRACKS`。

另用每组两首的实际文件调用[曲库体检](../internal/organize/health.go#L189)和[整专响度的选区检查](../internal/uiapp/gain.go#L79)，结果如下。通过仅表示选区校验放行。

| 同一碟选中第 1、2 轨 | FLAC | Ogg Vorbis、Opus |
| --- | --- | --- |
| 只有 `TRACKTOTAL=12` | 报缺轨，阻止整专测量 | 报缺轨，阻止整专测量 |
| 只有 `TOTALTRACKS=12` | 报缺轨，阻止整专测量 | 不报缺轨，允许整专测量 |
| 两套总数分别为 2、12 | 报冲突，阻止整专测量 | 不报冲突，允许整专测量 |
| 组合轨号 `1/2`、`2/2` | 体检正常，测量报轨号无效 | 体检正常，测量报轨号无效 |

**验收**　[通用容器读取](../internal/media/media.go#L450)和原生 FLAC 共用[编号与别名逻辑](../internal/media/numbers.go#L14)。保留物理来源，不能读取时直接丢弃矛盾值。只填空遇到已有别名时零写入。体检、筛选和响度对同一选区结论一致。

### 4. M4A 只改曲名也会新增无关字段

Mutagen 在临时文件中预置 6 个 iTunes 自定义项。仅修改 `TITLE` 后，底层自定义项增至 11 个。原 `Acoustid Id`、`MusicBrainz Disc Id`、`MixedCase`、`iTunNORM`、`iTunSMPB` 各多出一份全大写副本，`MusicBrainz Album Id` 未重复。测试值是占位文本，未验证播放器音量或无缝播放表现。

另测到 [Picard 使用的 Acoustid Id](https://github.com/metabrainz/picard/blob/master/picard/formats/mp4.py#L135-L152) 被读作 `ACOUSTID ID`，指纹结果使用 `ACOUSTID_ID`。只填空后可同时出现原名、大写名称和下划线名称。直接修改或清除空格名称时，现有回读保护拒绝替换原件。

**验收**　针对 [MP4 字段映射](../internal/media/aliases.go#L49)、[通用写入](../internal/media/media.go#L502)和[保存验证](../internal/media/save.go#L128)补物理字段检查。改曲名后，未编辑自定义项的原始名称、值、数量都保持不变。不能安全修改时提前提示。不要通过清空所有标签再重写来消除副本。

## P1　跨工具读写和复核体验

| 场景 | 实际结果 | 建议验收 |
| --- | --- | --- |
| 复制标签列再原样粘贴 | 经[复制序列化](../internal/uiapp/copy_cells.go#L57)、TSV 解析、[字段拆分](../internal/uiapp/edit.go#L42)和补丁比较，作词、厂牌、ISRC、语言的两个值变成一条含全角分号的字符串。作曲、艺术家和编曲能保持多值。发行地冲突会阻止覆盖 | 原样回贴不生成差异。不能表达多个值时保留原值并要求确认，补测值内含分号和反斜杠 |
| UTF-16 的 ID3v2.4 多值 | 用 Mutagen 为每段写入字节序标记。第二项起出现隐藏的 `U+FEFF`，按第二位艺术家、作曲或艺人 ID 精确筛选均失败。追加艺人后独立读取也能看到该字符。UTF-8 对照正常，两个编码下整专曲名配对均成功 | [按段解码](../internal/media/id3.go#L49)，各字段精确匹配结果一致，保留正文中的合法字符 |
| 旧版 ID3 原始年份和评分 | [v2.3 的 TORY](https://id3.org/id3v2.3.0) 为 1987 时，`ORIGINALDATE` 仍可被补成 2020，两个值并存。含 TORY 的版本转换安全中止。反向转换把年份写入自定义字段。已有 POPM 时另补 `RATING` 会写出新 TXXX，原 POPM 和计数仍在 | [转换预检](../internal/media/id3_convert.go#L22)识别原始年份。按 [POPM 的所有者](https://id3.org/id3v2.4.0-frames)展示评分来源和计数，不把不同账户直接合并 |
| 旧字段和演奏者角色 | FLAC、Vorbis、Opus 已有 `ALBUM ARTIST` 仍新增 `ALBUMARTIST`。已有 `PERFORMER=A (Piano)` 仍提议补 `PERFORMER:PIANO=C`。M4A 的带冒号角色写入 MeikoTag 私有转义名。MP3 中 MusicBrainz 的发行类型和状态也可能与短键并存 | 对照 [Vorbis 角色](https://github.com/metabrainz/picard/blob/master/picard/formats/vorbis.py#L175-L195)、[旧专辑艺人写法](https://wiki.hydrogenaudio.org/index.php?title=Foobar2000%3AEncouraged_Tag_Standards)和 [ID3 名称表](https://github.com/metabrainz/picard/blob/master/picard/formats/id3.py#L253-L278)，按来源和角色核对。允许同一乐器有多位演奏者 |
| 展示署名和独立艺人列表 | 只把 `ARTIST` 从 A feat. B 改成 D feat. E 后，`ARTISTS` 仍列 A、B，已有艺人 ID 没变。模拟整专结果有两个艺人 ID 和组合署名，没有独立姓名列表。[Navidrome](https://navidrome.org/docs/usage/library/tagging/)可将显示署名和可点击的艺人分开读取 | 同屏预览 `ARTIST(S)`、`ALBUMARTIST(S)`、署名顺序与 ID。提示潜在不一致，允许保留刻意不同的显示名 |
| 一轨包含两部作品 | 模拟一条录音关联两部不同作品和两个乐章。[整专解析](../internal/match/brainz_release.go#L131)保留两部作品名和两个作品 ID，乐章名、序号、乐章 ID 和父作品 ID 只剩后一组 | 保持各作品与乐章的对应关系。目标格式只能存一组时预览并让用户选，不能默认取最后一组 |
| 目录、发行与轨号 | 相同发行 ID、同一专辑的 2 轨放入两个普通目录，体检分成两组且互报缺轨。同目录两轨 Discogs 发行号不同却无拆专提示。[连续编号](../internal/organize/template.go#L139)从 0 开始生成的 0、1 轨，又被体检和整专测量报为异常 | [归组](../internal/organize/health.go#L134)提供按发行和按目录两种视图，处理副本与不同版本。统一说明隐藏第 0 轨的总数口径 |
| iTunes 返回不完整曲目表 | 模拟声明 3 首仅返回 2 首，以及声明 201 首仅返回 200 首，[整专接口](../internal/match/album.go#L89)都接受。缺曲列表只检查[实际收到的项目](../internal/uiapp/missing_tracks.go#L9)。MusicBrainz 碟内声明 3 首却返回 2 首时会报错 | 区分「已返回的曲目都配上了」与「发行曲目齐全」。数量不符、类型过滤或截断时显示已取数和声明数，缺失标题未知时不猜 |
| Opus 同时有两种响度标签 | 在已有 ReplayGain 的临时文件上添加 R128 后，两套值并存。[RFC 7845 §5.2](https://www.rfc-editor.org/rfc/rfc7845.html#section-5.2)建议避免会引起混淆的并存 | [响度预览](../internal/uiapp/gain.go#L59)列出旧值和新值，提供保留、迁移和取消。未确认前不得删除已有增益 |

## 新功能建议

| 建议顺序 | 用户能完成的操作 | 现有入口和参考 |
| --- | --- | --- |
| 1 | **选整个目录，按发行分组校对。** 已有明确 ID 的一组只查一次，缺 ID 的组先展示候选。每组列缺曲、加曲、重复轨位、字段差异和失败原因，可单组重试，确认后分批暂存 | [现在从当前曲目刷新一个发行](../internal/uiapp/album.go#L96)。参考 [Picard 聚类](https://picard-docs.musicbrainz.org/en/latest/workflows/workflow_metadata.html)、[beets MBSync](https://beets.readthedocs.io/en/stable/plugins/mbsync.html) 和 [Missing](https://beets.readthedocs.io/en/stable/plugins/missing.html) |
| 2 | **离线找同一录音的不同编码。** 从一首 MP3 找到同库 FLAC 或 Opus。按需生成并缓存指纹，展示相似度、时长和版本差异。现场版和不同母带保留人工核对，不自动删除 | [现有单曲指纹](../internal/uiapp/organizer.go#L76)和[查重](../internal/organize/collection.go#L82)尚未连接。参考 [beets 本地指纹检索](https://github.com/beetbox/beets/blob/master/beetsplug/chroma.py#L314-L382)。离线检索不应要求 AcoustID 密钥 |
| 3 | **保存前查看物理标签。** 对照 ID3v1、v2、MP4 自定义项和 Vorbis 原键，区分文件原值、草稿、候选和将写入位置。显示冲突、是否会落到独立标签、其他播放器可能忽略的字段 | [现有 ID3 预检](../internal/uiapp/id3_convert.go)和[独立标签](../internal/media/sidecar.go)可复用。参考 [Kid3 的多套标签及同步](https://docs.kde.org/trunk_kf6/en/kid3/kid3/kid3-cli.html) |
| 4 | **把目录归档预览变成可执行的整理。** 先支持复制到新目录，逐项核对音频、歌词、封面、独立标签、CUE 和歌单。原件保持不动。跨目录移动再加入中断恢复、备份和 ECHO 关联处理 | [当前跨目录只做报告](../internal/library/archive.go#L16)，同目录改名已可执行。参考 [beets move、copy 与预演](https://beets.readthedocs.io/en/stable/reference/cli.html#move) |
| 5 | **用抓轨日志定位实体碟。** 从日志提取曲目起点和光盘目录，按 Disc ID 列出发行候选。整轨 CUE 可先按曲目预听、校对，再按需导出分轨副本 | [当前 CUE 用于导入曲目表](../internal/organize/cue.go)。参考 [Picard 日志识别](https://picard-docs.musicbrainz.org/en/latest/workflows/workflow_extractor_log.html)和 [Music Tag Web 项目介绍](https://github.com/xhongc/music-tag-web) |
| 6 | **在本地直接补 BPM 和调性。** 将有把握的节拍、调性和不确定结果分开预览，可手改半速、倍速，再写入选中文件 | [节拍估计](../internal/analysis/tempo.go)已用于 [ECHO 回传](../internal/uiapp/echo_analysis.go)，快捷标签与 DJ 列也已具备。参考 [Mixxx 调性分析](https://manual.mixxx.org/2.5/en/chapters/preferences/key_detection.html)和 [One Tagger](https://github.com/Marekkon5/onetagger) |
| 7 | **按来源专辑或歌单核对歌词。** 将来源列表与本地文件一一配对，单列无结果、时长冲突、仅原文、缺翻译和缺逐字内容，用户可以只复查有问题的歌曲 | [已有按本地选区批量补全](../GUIDE.md#批量补全与续跑)。参考 [LDDC 的专辑、歌单和本地匹配](https://github.com/chenmozhijin/LDDC#readme) |

## 证据和范围

- 读取 v0.2.0 基线及当前工作区。测试时有其他未提交改动。只在独立临时目录使用静音样本、测试图片和临时数据库，未扫描个人曲库。用 Go 的 `-overlay` 参数从临时目录加载专项测试，未改应用源码。
- **文件读写**共 50 份。第一组 40 份，26 份保存、13 份无修改、1 份转换停止。第二组 10 份，8 份保存、2 份因回读不一致停止。34 份实际写入都启用备份，备份与写入前逐字节相同。FFmpeg 按音频流复制计算的 SHA-256 与备份一致。Mutagen 1.47.0 独立读取物理字段。此结果不能代表所有格式或标签写入场景。
- **通过的对照**包括已有 FLAC 总数只填空零写入、M4A 已有标准 MusicBrainz 发行号不被覆盖、M4A 改曲名或替换及移除主图时第二张图片保持不变、MP3 已有演奏名单能够阻止同角色只填空。
- **流程复核**另用了 7 对 FLAC 测迁移预览，12 对 FLAC、Ogg Vorbis、Opus 测轨号及整专选区检查。13 列表格使用实际序列化、解析与差异计算函数，没有操作系统剪贴板。响度检查未测真实歌曲听感，未跑全量回归或保存性能基准。
- **联网范围**仅查询公开 MusicBrainz 元数据，按录音 ID 返回成功，按曲名搜索和发行详情请求遇到 HTTP 503。公共响应回放与构造的单候选测试分开，未据此估计生产误匹配率。未调用个人授权的 Discogs 或 AcoustID 接口。参考项目依据上游代码和文档核对，没有逐个安装。
