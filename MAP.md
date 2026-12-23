# MeikoTag 项目地图与开发规范

本规范适用于所有功能、修复和重构。数据完整性是前提。优先缩短单曲保存延迟、提高批量写入吞吐量，同时保持界面响应和有界内存。修改模块职责、依赖、入口或写入流程时，须在同一次变更中更新本地图。

## 模块边界

[main.go](main.go) 负责启动、打开索引、装配窗口与释放资源。下表列出 `internal/` 下各包的职责和**允许直接导入的项目包**。禁止反向依赖、绕道其他包访问私有状态，或把 MyGo 组件传入业务层。

| 包 | 主要入口与职责 | 允许依赖 |
| --- | --- | --- |
| [uiapp](internal/uiapp/) | `app.go`、`workspace.go` 组织界面，`plan.go` 构建预览，`tracklist_import.go` 后台打开曲目表，`history.go` 管理草稿历史，`edit.go`、`batch.go` 编排保存任务，`encoding_menu.go` 共用分组编码选择，`tools.go` 编辑裸流参数，`playback.go` 控制试听，`about.go`、`updates.go` 管理关于与更新状态 | artwork、audition、boundedfile、charset、echo、library、lyrics、match、media、organize、update |
| [update](internal/update/) | 歌曲匹配不处理程序发布和替换。`github.go` 查询固定仓库的正式版，`install.go` 流式下载、校验便携包并备份、替换程序，不接触界面、曲库和音频 | 无 |
| [audition](internal/audition/) | `open.go` 将按需解码器（含 AU、SND 和录音格式的 `media.OpenPCM`）接到 MyGo 试听播放器。`packets.go` 处理 Ogg 与 Matroska 的音频包，复用 MyGo 的 FLAC、AAC 接口，使用 Pion 补足 Opus 解码。由 `record.go` 选择内置解码、手动参数的裸 PCM、DSD 或外部解码，PSF 音乐程序不交给外部播放器 | media、dsd、preview |
| [dsd](internal/dsd/) | `decoder.go` 读取 DSD 位流，按需降采样并定位 | 无 |
| [preview](internal/preview/) | `stream.go` 调用可选的外部 FFmpeg 进行本地流式解码，随试听结束释放进程 | 无 |
| [lazyregexp](internal/lazyregexp/) | 为歌词、匹配与整理模块按需编译静态表达式，避免在单曲启动时创建尚未使用的格式识别器。只依赖标准库，不接收用户输入的规则 | 无 |
| [charset](internal/charset/) | 标签、歌词、清单和表格都要识别字节序、编码声明和旧代码页。各自使用独立的编码表会让同一文件出现不同文字，借用歌词解析器又会引入反向依赖。`catalog.go` 提供只读编解码器和分组副本，`decode.go`、`declaration.go`、`legacy.go` 处理限长解码与候选判断。`converter.go` 隔离每次转换的状态，`gb_editions.go`、`east_asian.go`、`shifted.go`、`surrogate.go` 和 `unusual_order.go` 处理版本、转义、代理对和特殊字节序。`single_byte.go` 只在首次使用某页时构建映射，`pages_windows.go` 和 `icu_windows.go` 补充系统可用的代码页。文件、业务格式和回写策略由调用方负责 | lazyregexp |
| [library](internal/library/) | `scan.go` 扫描，`store.go` 维护 SQLite 索引和恢复记录，`rename.go` 协调音频、备份、歌词和歌单的联动更名，`query_ids.go`、`order.go` 管理查询结果和顺序，`pages.go` 按用途读取摘要或文件状态，`report.go` 记录批次结果 | echo、media、lyrics、playlist |
| [playlist](internal/playlist/) | 歌单有各自的路径、转义和编码规则，无法用音频标签或歌词解析器代替。`encoding.go` 核对原文与新路径能否无损往返，`cue.go` 只替换同扩展名音频的 FILE 路径，`xml.go`、`jspf.go` 根据元素或 JSON 层级和原文位置更新局部路径，`rewrite.go` 只对传入的文本和已确认的路径映射做转换，不读写磁盘，不接触数据库 | charset |
| [echo](internal/echo/) | `catalog.go`、`detail.go` 只读浏览，`table.go` 先解码再解析 CSV / TSV 标签表，`analysis.go`、`analysis_write.go` 核对目标并仅向 Steam 版 ECHO 的原生曲库回传缺失的测量值 | analysis、charset、lyrics、media |
| [analysis](internal/analysis/) | 试听解码器可能提前混音，无法提供原声道真峰值。仅分析时调用 FFmpeg，`process_windows.go` 从 Steam 应用 5105090 的本机安装记录定位解码器，`measure.go` 控制单次解码和取消，`meter.go` 读取 EBU R128 与直方图，`tempo.go` 从有限的节拍包络估计 BPM。不访问曲库或播放器 | 无 |
| [match](internal/match/) | `client.go`、`additional.go` 请求各来源，`search.go` 补搜与重试，`album.go` 查询整专，`score.go` 评分，`routing.go`、`resolve.go` 生成候选变更 | media、lazyregexp |
| [organize](internal/organize/) | `text.go`、`delimited.go`、`cue.go` 解析文本清单、带引号的表格和 CUE 分轨，`pair.go` 配对并检查版本冲突，`template.go` 处理模板与编号，`files.go` 查找封面并导出独立文件。`filter.go`、`rules.go` 编译和应用标签条件与操作，`rule_review.go` 核对整专署名，`charset.go`、`han_windows.go` 转换文字 | charset、lyrics、match、media、lazyregexp |
| [media](internal/media/) | `media.go` 定义摘要、记录和变更，`save.go` 统一保存与恢复。`caf.go`、`matroska*.go`、`mobile_audio.go` 处理容器，`pcm.go`、`ogg_audio.go`、`matroska_audio.go` 提供可定位的音频读取接口，`adts.go` 统计 AAC 帧。`tag_text.go`、`id3v1.go` 处理旧标签与尾部字段。`formats.go` 注册独立标签读取器，`studio_pcm.go`、`legacy_pcm.go` 与 `raw_pcm.go` 处理采样布局。`framed_audio.go`、`hd_audio.go`、`legacy_audio.go`、`portable_audio.go` 等核对码流和容器。模块、芯片音乐及游戏音库分别由 `module.go`、`tracker*.go`、`psf.go`、`chip.go`、`nintendo.go`、`sound_bank.go` 等解析。`disc.go` 和 `sidecar.go` 统一处理整碟、源文件指纹与独立标签 | boundedfile、charset、dsd |
| [lyrics](internal/lyrics/) | `file.go`、`encoding.go` 读写歌词，`compressed.go` 限长读取压缩歌词和 MIDI，`sidecar.go` 配对同名分轨，`rmid.go` 核对 RIFF 数据块，`midi.go` 按轨识别编码并只读提取 MIDI / KAR / RMI。格式解析汇入 `sheet.go` 的行与词，`timing.go` 调度偏移与转换，`sheet_output.go`、`extra_output.go`、`portable_output.go` 生成目标格式 | boundedfile、charset、lazyregexp |
| [boundedfile](internal/boundedfile/) | 封面、歌词和壁纸都要按长度限额读取普通文件。`os.ReadFile` 无读取上限，`io.ReadAll` 需要分段扩容。`read.go` 从同一文件句柄检查大小并一次分配，检测读取时的长度变化，内容校验由调用方负责 | 无 |
| [artwork](internal/artwork/) | `thumbnail.go` 缩放封面，`jpeg_windows.go` 提供 Windows JPEG 实现。`adjust.go` 控制裁切、方向及有界转码，`area.go` 逐行缩小大图 | 无 |

### 文件与接口

- 一个文件只承担一项明确职责。新增容器、歌词格式、平台适配或独立工作流分别建文件，测试就近放在 `*_test.go`。禁止把解析、SQL、网络、文件替换和界面渲染堆进同一个函数或通用工具文件。
- 按功能边界拆分。若改一种格式必须修改多个无关页面，先把规则收回格式模块。单纯分文件、继续读写同一组全局变量仍属高耦合。
- 跨包只传必要的数据、上下文和结果。优先复用 `Summary`、`Record`、`Patch`、`Receipt`。禁止跨模块共享可变全局状态、传递整个 `App` 或暴露数据库连接。需要替换实现时由调用方定义小接口。
- 新增包或依赖前，说明现有数据结构或接口为何不足，检查职责是否重叠。同步更新上表与[依赖检查](tools/architecture_test.go)，禁止为通过测试而放宽整层权限。

## 关键路径

| 要改的行为 | 从这里追踪 |
| --- | --- |
| 新手引导与练习 | `uiapp/start.go`、`guide.go` 和 `onboarding.go` 提供练习入口。`practice.go` 只在对话框内保存示例值，复用 `simple.go` 的识别和互换控件，不创建曲目、不触碰真实草稿，Ctrl+S 也只模拟保存。简单模式的提示随编辑页、勾选和草稿状态变化，直接打开已有的 `review.go` 核对窗口。`workspace.go` 的歌词提示区分独立文件另存和歌曲草稿。主动跳过或在简单模式下成功保存单曲并更新索引后，`choices.go` 按曲库记住隐藏状态，使用指南可重开。 |
| 简单与进阶编辑 | `uiapp/workspace.go` 切换模式，`choices.go` 按曲库记住选择。两种模式共用同一选区、编辑器、草稿与保存流程。简单模式下 `inspector.go` 只展开三个常用字段，`simple.go` 通过 `match.FromTrack` 就地解析文件名，点击后复核空字段并作为一步草稿应用。同目录封面复用已有预览。单曲手动联网切换候选时，`online.go` 在简单模式只保留当前候选，进阶模式可跨来源选取。 |
| 简单模式的歌词和批量入口 | `track_row.go` 和 `simple.go` 共用 `lyrics.go` 的歌曲歌词入口，缺少原文时从原文轨开始。批量编辑的 `common_fields.go` 自动展开已填内容和可补空的共同值，`batch.go` 在默认设置下折叠来源、匹配度和并发选项，沿用同一套预览与写入任务。 |
| 偏好设置 | `uiapp/workspace.go` 通过页面状态切换保留首页、曲库或歌词工作区，`settings.go` 显示独立设置页及主题、关于子页。返回或 Esc 回上一级，完成回到原工作区。`choices.go` 按曲库恢复并校验工具选项，排除选区、草稿和操作确认。`preferences.go` 合并连续修改，按最后成功快照筛出变化的键，异步交给 `Store.SetPreferences`，退出前提交末次值并等待写入。 |
| 更新下载源 | 偏好设置和关于页共用 `uiapp/about.go` 的选择控件。`update/source.go` 在开始安装时按选择为固定资产 URL 加 HTTPS 镜像前缀。镜像只提供 ZIP，版本、长度和摘要始终由 `update/github.go` 向 GitHub 官方 API 查询。 |
| 关于与更新 | `uiapp/app.go` 窗口就绪后延迟检查，或从使用指南、偏好设置进入「关于」。`uiapp/updates.go` 串行检查、安装和重启。仅接受发布工作流生成的正式版标签与固定资产名，按 GitHub 返回的长度和 SHA-256 校验 ZIP，只解压根目录的 MeikoTag.exe，核对构建信息和原文件状态后同目录替换，失败尝试回退。默认启动检查后自动安装，下次启动生效。关闭自动安装可仅提示。`update/version_windows.go` 核对包内文件版本、产品版本与标签，防止重复安装和降级。后台安装时关闭窗口先取消并等待替换结束，再走原有草稿保护。 |
| 屏蔽 ECHO | `uiapp/echo_visibility.go` 按索引保存偏好，联动首页、侧栏、详情、关于和批量工具。取消可选的源库读取与补全回退。已经导入的内容、歌词格式和 `CheckEcho` 写前检查保持有效。 |
| ECHO 右键补全 | [启动交接](echo_launch.go) 登记当前便携版路径，读取有界 JSON 选曲或兼容路径参数。[选曲索引](internal/library/echo_completion.go) 核对本地文件并按路径取回 ID，[补全入口](internal/uiapp/echo_completion.go) 限定结果范围，单曲进入联网匹配，多曲和整专进入批量确认。单曲保存、批量写入和撤销成功后，按原选曲序号通过标准输出通知启动本次会话的 ECHO 刷新。 |
| Steam 版 ECHO 关联 | `echo/catalog.go` 只读校验 SQLite 应用标识和曲目字段，排除社区版。优先发现当前曲库。选曲时 `library.LinkEchoSelection` 每页 128 首，`echo/link.go` 核对唯一路径、文件大小及修改时间。仅更新本地 `echo_links`，保留草稿与导入批次。更换已有曲目编号须显式重新关联。 |
| ECHO 分析与回传 | `uiapp/echo_analysis.go` 确认曲库与范围 → `echo.Analyze` 每次读取 128 条，选曲时由 `library.LinkEchoSelection` 核对已有记录并补充缺失关联 → 关闭读取游标，核对文件、待写任务并在事务外执行 `analysis.Measure` → 单曲短事务复核范围、缺失项、待写任务和文件身份，再一起提交 BPM、响度与缓存。停止保留已提交曲目。普通导入、详情和标签保存不取得源库写权限。 |
| Windows 持续集成与打包 | [ci.yml](.github/workflows/ci.yml) 校验依赖 → [build.ps1](build.ps1) 用 MyGo 原生副本运行测试、构建并打包程序、文档、`LICENSE` 和第三方许可 → 用同一份 `native.mod` 执行 `go vet` → 上传便携 ZIP。[首页](README.md) 与[使用手册](GUIDE.md) 一起打包，离线副本省略徽标和截图。CI 的 Go 缓存路径与 [with-build-env.ps1](tools/with-build-env.ps1) 保持一致。`go.mod` 将生成目录 `build` 和 `scratch` 排除在包发现范围外。[release.yml](.github/workflows/release.yml) 在正式版标签推送时核对版本，用 `TestPortableUpdate` 隔离安装打好的 ZIP 后再发布。同名的 `.github/release-notes/v版本号.md` 提供发布说明，缺省时由 GitHub 生成。 |
| 单曲打开、目录扫描 | `uiapp/app.go` → `library/scan.go` 的 `OpenForEdit` → 单曲优先用 `media.Read`，其余交给 `Scan` 按需调用 `media.Probe` → 索引。原生 FLAC、MPEG、分块音频等用同一文件句柄取得状态和解析数据，`media/window_pool.go` 最多保留 8 个 8 KiB 缓冲。只读视图仅在下次访问前有效，返回的封面独立持有。`mp3.go` 完整打开时复用首尾边界校验音频并解析一次 ID3，`probe.go` 读取摘要或扩展字段时按偏移跳过图片正文。`library/pages.go` 复查时只取编号、路径、大小和修改时间。`media/probe.go` 校验 MPEG 帧边界，打开、扫描和写前核对共用无效音频判定。 |
| 大标签与图片写入 | `media/id3_parts.go` 按原顺序分段交给 `copySections`，大帧和图片正文只读引用，容器头和对齐填充单独计长。`flac.go` 在独占的内存块中整理 Vorbis 注释，保留未知条目和尾部数据，原生 FLAC 与 Ogg FLAC 共用。`revision.go` 按 4 KiB 分段计算文本摘要，保持版本标识格式不变。 |
| 单曲、批量保存 | [edit.go](internal/uiapp/edit.go) 的 `save` 或 [batch.go](internal/uiapp/batch.go) 的 `process` → `CheckEcho` 或补全专用的 `CheckCompletion` → `media.SaveGuarded` → `Store.RecordFill`。`media/save.go` 的 `copySections` 合并相邻小块，`stream_block.go` 通过弱引用复用 512 KiB 缓冲。单曲保存后 `load` 重新核对索引、路径和磁盘状态，通过后复用已校验的记录。`updateSavedRow` 仅在无筛选、排序值不变且已有目标页时更新单行。 |
| 批量调度与预览 | 联网补全默认并发 12 首，可设为 1–16 首，本地写入最多 6 首，导出逐项执行。`plan_batch.go` 用 `batch_workers.go` 有序收集本地预览，联网预览和本地预览分别受 128 MiB 预算限制，共用封面只计一次。`plan_pages.go` 按行结构大小为批量补全和批量编辑分配预览页，页内内容超限时收集已完成行，未完成的编号按原顺序留给下一批。整专配对、规则、编号和关联改名保持全选区核对。模板重命名通过 `job.go` 的 `renameSelection` 统一提交音频、独立标签、备份、歌词和歌单。 |
| 整理与导入 | `uiapp/organizer.go` 获取按屏幕顺序排列的选区，`organize` 独立处理剪贴板、文件命名规则、专辑配对和编号。这些操作需要跨多首曲目核对，单首候选评分无法保证一对一分配。`uiapp/plan.go` 生成差异，`plan_view.go` 核对后按组暂存。 |
| 曲库体检和智能查重 | `uiapp/collection_dialog.go` 固定当前结果或勾选范围，`collection_scan.go` 在后台每页 128 个编号读取已核对的磁盘字段。深入体检才读取图片和歌词正文，`organize/health.go` 按目录和碟号检查。查重的可选完整读取由 `media/compare.go` 共用一块 256 KiB 缓冲计算文件和音频区摘要。`organize/collection.go` 按标识和名称建索引，`collection_detail.go` 按可见项显示、对比试听或交给已有筛选范围。体检单独列出「音频无效」和「无法读取」，对缺失音频参数的旧 MP3 索引补做探测。 |
| 音质升级与标签迁移 | `library/collection.go` 复用只读枚举，`media.InspectFields` 优先跳过 MP3、FLAC 图片。`organize.Transfers` 只信任双向唯一且版本一致的配对。`uiapp/collection_transfer.go` 每页最多 256 首，重新核对两边身份、目录、目标草稿与 ECHO 冲突。`organize/transfer.go` 只生成补丁，复用 `plan.go` 预览、草稿和正常保存路径。歌单另经 `library/collection_playlist.go` → `playlist.Rewrite` 更新可靠配对的路径，确认后同目录暂存、回读、复核、独占发布副本，不覆盖原件。 |
| 组合筛选、自定义列和报告重选 | `uiapp/workbench.go` 载入预设与列布局，`scope.go` 在后台分页合并摘要和同版本草稿。`library/fields.go` 最多并行读取两首，按路径和文件状态缓存 512 份小文本，主动操作复核缓存。`media/text_fields.go` 优先跳过原生 MP3 与 FLAC 的图片。`columns.go` 只加载可见行，`column_sort.go` 对扩展列排序。`library/restrict.go` 将关键词结果与筛选快照求交，核对报告批次后按整组重选。 |
| 共同值、批量规则与审阅 | `uiapp/common_fields.go` 排除草稿并核对共同值，转为规则时验证值不变。`rule_form.go`、`rule_sample.go` 每组六首试算，`organize` 只生成差异。`plan.go` 对全选区重新读盘，`plan_compare.go` 提供逐字段取舍及清除确认，整组进入 `history.go`。自动补词由 `batch.go` 和 `match.Instrumental` 控制，手动搜索仍可用。 |
| 图片调整和多图保存 | `uiapp/cover_batch.go` 调用 `artwork.Adjust`，相同图片在同一批共享结果。`pictures.go`、`picture_view.go` 按需打开原生图片列表。`media/gallery.go` 定义有序的 `PictureList`，nil 只按原路径处理主图，非 nil 空列表明确删除全部。`id3.go`、`flac.go` 保留未改图块，`save.go` 在替换前回读多图顺序、类型、描述和内容。 |
| MusicBrainz 标识 | `media/musicbrainz.go` 归一旧 TXXX 和标准 ID3 键，录音 ID 通过指定所有者的 UFID 保存。其他所有者的帧不动。`match/resolve.go` 和规则均保护冲突值，`uiapp/inspector.go` 在扩展页提供明确选择。 |
| 键盘操作 | `uiapp/workspace.go` 按曲库或歌词工作区挂载 `shortcuts.go` 的按键，`shortcut_help.go` 共用绑定生成 F1 搜索。列表、编辑页签和对话框按自身生命周期处理局部按键。`catalog.go` 处理键盘连选与移除确认，`cell.go` 在保存、切歌等命令前校验并暂存输入。批量窗口的 Ctrl+Enter 只进入预览或暂存，最终写入与重命名保留原确认流程。 |
| 表格编辑与撤销 | `uiapp/cell.go` 从实际标签初始化输入，`history.go` 按组发布不可变草稿快照。同一字段连续输入只替换当前步骤的终点，复用其他字段的只读值。保存或移除曲目后从历史中剔除对应 ID，部分失败不清除其他文件的草稿。 |
| 音游目录保护 | `media/rhythm.go` 按目录名、谱面与游戏文件识别，任务内最多缓存 1,024 个目录。`library/scan.go` 跳过整目录，手动打开单曲时保留索引并标记隐藏。`library/rhythm.go` 在旧索引首次后台查询时分批检查路径和已关联 ECHO 的 `scan_game`，查询、搜索与统计排除 `rhythm_hidden` 中的编号，不删除草稿和恢复记录。仅当前手动打开的编号由 `uiapp/app.go` 临时传入 `Query.RevealRhythm`，切歌或重新隐藏后清除。`uiapp/online.go` 将该曲的联网请求和应用限制为歌词，保留 `CheckEcho`。批量补全、整专预览和 ECHO 分析继续跳过音游。 |
| 多来源补全 | `uiapp/online.go` 和 `sources.go` 保存每个字段的显式选择。批量按类别指定来源时，由 `match/routing.go` 检查每个候选和跨来源录音的一致性。`match/search.go` 为每首曲目独立打分，`resolve.go` 并发获取互不依赖的歌词、逐字歌词与封面。同一录音的标签和封面共用详情。`match/requests.go` 按主机排队，保留各平台请求间隔，每个客户端最多 16 个在途 HTTP 请求，等待中的同源请求会复查服务器的退避时间。相同地址与大小限制共享请求，已校验的封面最多保留 4 张、合计 4 MiB。 |
| 自动匹配与手选 | `match/identity.go` 预处理曲名、合作署名和版本，`score.go` 逐曲打分，`search.go` 仅对展示结果分组。`automatic.go` 共用最低分、录音冲突和近分版本判断。`match/batch.go` 按曲目缩小仅填空的联网范围。`uiapp/match_threshold.go` 持久化 1%–100%（含边界，默认 96%），单曲可复用已返回的候选，批量和续跑使用任务快照。`uiapp/online.go` 按来源统计进度，所有来源完成后才按同一规则预选安全候选，保留用户手选。 |
| 批量待手选 | `uiapp/batch.go` 在联网前识别无法自动通过的查询。预览和任务报告共享 `library/report.go` 的待手选标记，报告分页与 `restrict.go` 的整组重选共用过滤条件。`uiapp/match_review.go` 核对曲目、文件版本和草稿，手选后返回原预览或暂存为可撤销的草稿，不直接改写文件。 |
| 旧编码文件 | `charset.Decode` 优先核对手选编码、BOM、无标记宽字符特征和文件声明。UTF-7、SCSU、BOCU-1 的部分文件头参与解码状态，由 `Format.JoinedBOM` 让歌单和标签按同一规则往返。正常 UTF-8 直接使用原切片，旧编码只对首个高位字节附近最多 4 KiB 做候选比较，再校验全文和解码后大小。`uiapp/tracklist_import.go` 在后台读入曲目表并丢弃过期结果，交给 `organize` 解析、配对和预览。CUE 只提供字段与同一 FILE 内的起点差，不打开其中的路径。 |
| 模板重命名 | `organize/template.go` 生成同目录文件名。`library/rename_links.go` 按目录汇总歌词和本地歌单（含 CUE），复用 `lyrics` 的后缀规则和 `playlist.Rewrite` 的路径解析。确认时只重算勾选的映射，核对文件身份、内容和目标占用，在事务前为每份歌单准备并回读一份临时文件。`library/rename.go` 在一次 SQLite 事务内更新路径、搜索文档与恢复记录，独占移动音频、独立标签、备份、外置歌词及歌单。失败时按相反顺序回退。歌单原件留在歌单目录的 `.meikotag-backups`，音频和外置歌词不改写内容。 |
| 独立标签 | `media.readAs` 用文件头和边界校验有容器的格式，探测无独立标签时跳过指纹计算。完整读取复用头部并取中间和末尾样本。`saveSidecar` 与 `restoreSidecar` 通过 `sideVersion` 用同一读取器核对音频和标签。`write_gate.go` 在并发写入时额外核对独立标签及其实际备份的文件身份。校验后只替换 `.meikotag`。 |
| 同后缀与无头数据 | `chunks.go` 按标识区分原生 DSF 和 Dreamcast PSF。后者只接受独立标签，`save.go` 在原生备份恢复前复核两端。索引查询附带原生 DSF 标记，未变化时跳过原生文件，外置标签继续重读。裸 PCM 的扩展名独立登记，`library/scan.go` 经 `media.ScanCandidate` 只接受显式选择或带独立标签的候选。保存与试听共用参数校验，未指定完整参数不解码。 |
| 录音与游戏音频 | 录音格式读取、采样比较与内置试听共用 `studioAudio`。长帧流按限长窗口估算时长。PSF 标签尾部最多 256 KiB，不展开或执行音乐程序，不跟随外部库路径。多曲音库按文件保存，不合计子曲参数。 |
| 恢复原文件 | `uiapp/edit.go` 的 `undo` → `media.RestoreGuarded` → `Store.RecordSave` 刷新摘要与恢复记录 |
| 歌词导入、导出 | `lyrics.FindSidecars` 与 `uiapp/offline.go` 校验分轨，详细编辑和批量导入共用配对逻辑。GZIP、BZIP2 和单文档 ZIP 仅在内存中打开，输入和展开后各限 4 MiB。压缩后缀参与分轨与改名，导出仅写新的文本文件。工作台显式导出使用 `Sheet.Render` 和 `lyrics.Export`，UTF-8 副本同步更新 XML 或 SAMI 中的编码声明。批量导出经 `organize.ExportAs` 保留原始分轨或由 `organize/lyrics.go` 选择唯一原文，和单曲共用 `lyrics.ExportTrack`、`lyrics.Suffix`。内嵌歌词走音频保存流程 |
| 批量补全与恢复 | `uiapp/selection.go` 固定选择，`library/queue.go` 分段排队和持久化每项结果。`uiapp/job.go` 调度受限并发，`plan_online.go` 按原顺序收集预览。两条路径共享 `job.readFile` 和 `App.propose`。`match/detail_batch.go` 合并可共用的详情请求 |
| 草稿与表格 | `uiapp/recovery.go` 合并草稿写入，`library/drafts.go` 负责暂存，多图草稿用 `draft_galleries` 保留顺序和清空操作，`uiapp/conflict.go` 逐项选择冲突值。`uiapp/table.go` 校验多份 ECHO 表格，`export_parts.go` 暂存导出分卷 |
| 音频与附件保存 | Matroska 只移动标签与附件，保留音频块偏移并修正索引。各格式统一交给 `media.Save` 回读校验、备份和替换。`makeBackup` 在保留旧备份后直接创建原件的硬链接，不支持硬链接时仍在临时文件复制、同步后改名。Windows 替换与恢复遇到文件短暂占用时最多重试三次，重试前核对两端状态 |
| 检索与列表 | `uiapp/catalog.go` 处理搜索、多选和焦点 → `library/store.go`、`query_ids.go`、`membership.go` 在同一快照内分批读取命中编号 → `pages.go` 加载目标页 → `uiapp/cache.go`、`track_row.go` 只重建摘要变化的行。`library/draft_view.go` 与 `draft_query.go` 合并已暂存的草稿和磁盘索引，`uiapp/draft_view.go` 补入内存改动并更新筛选数量。正在编辑的行暂留至切歌或重新筛选。`DisplayPage` 按标题索引检查跨页重名，列表补充文件位置。查询同时返回隐藏的音游草稿编号，侧栏排除对应增量。损坏的草稿只回退到索引显示，打开和写入仍报错。 |
| 核对与还原草稿 | `uiapp/inspector.go` 的「已修改」打开 `review.go` → 核对歌曲与草稿版本 → 仅还原勾选项，更新草稿和「未保存」列表。写入仍由保存操作发起。`uiapp/review_lyrics.go` 分页对照歌词原文与草稿。 |
| 主题切换 | `uiapp/settings.go` → `theme_gallery.go` → `theme.go` 将预设、强调色和显示模式应用到窗口。`theme_motion.go` 监听窗口主题（含系统明暗变化），按 MyGo 帧时钟同步工作区、主题缩略图和背景，连续切换从当前显示颜色接续，减少动态效果时直接应用。`theme_gradient.go` 在长边最多 128 像素的画布上合成两层渐变。主题与背景偏好按曲库合并保存，退出时提交末次值。 |
| 背景 | `uiapp/wallpaper_controls.go` 控制壁纸。背景由 `wallpaper.go` 在后台单任务按文件长度限量读取，交给 `decodeFor` 复用 `media.CoverInfo` 校验和缩放。`wallpaper_effects.go` 管理效果预设，`wallpaper_surface.go` 统一计算各区域的透明度，`backdrop.go` 叠加壁纸与底色。原生构建通过 `tools/mygo/wallpaper.go.txt` 复用位图缩小层级，按模糊半径在源图上过滤，每个视图仅保留最近的过滤结果和一份最多 131,072 像素的合成结果。普通 Go 构建使用 MyGo 自带图层。 |
| 切歌与动效 | `uiapp/playback.go` 按当前结果切歌，`app.go` 核对加载序号和试听目标。`workspace.go` 短暂保留旧布局时禁用旧控件，`motion.go` 负责过渡和减少动态效果。`thumbnail_queue.go` 延迟加载可见行，移出视野就取消，同时最多读取两张列表封面。选中歌曲单独加载，歌词编辑、预览和精调通过 `lyrics.go` 按需查找同名文件。快捷页面和详细编辑器共用同名歌词菜单，成组载入可一次撤销。 |
| 试听与打轴 | `uiapp/playback.go` 限制并发打开并负责释放，`playback_clock.go` 为进度和歌词共用一次计时，窗口隐藏只保留行循环所需的唤醒。`seekbar.go` 松手提交跳转，打轴直接读取播放器位置。原生包在 `tools/mygo-overlay.ps1` 校验上游源码后为每个 FLAC 解码器复用一块立体声缓冲。`preview/stream.go` 为外部解码失败提供中文处理建议并保留底层错误。 |
| 歌词查找与微调 | `uiapp/lyric_view.go` → `lyric_desk.go` 查找匹配行，查找不定位音频。逐字微调和拖动共用 `lyric_timeline.go` 的边界约束，松开才提交一次拖动 |

## 快速写入的硬性要求

1. **少写。** 合并同一文件本次确认的字段、歌词和封面变更，生成一个 `Patch`。跳过空变更，禁止按字段反复保存、每次输入就重写文件或为更新索引再次整曲读取。
2. **控制复制。** 音频原始数据按段或按流复制，复用有上限的缓冲区。禁止为修改标签将完整音频装入内存。新增格式复用 [save.go](internal/media/save.go) 的提交逻辑，禁止自行覆盖原件。
3. **保留完整校验。** 保存前检查变更和原文件状态。同目录写临时文件，回读核对标签、未改字段、封面与音频参数，完成同步。按用户设置保留备份，替换前再次检查取消和文件变化。禁止为提速擅自关闭备份、跳过同步或削弱冲突检测。
4. **失败可恢复。** 替换前失败或取消须保住原件与上次可用备份，清理临时文件。文件替换成功后用返回的摘要和回执更新索引。索引失败必须单独提示，禁止盲目重写已成功的音频。
5. **限制并发。** `media/write_gate.go` 为 `Save` 和 `Restore` 共用，最多同时处理 6 个文件。同路径或文件身份重叠的原件、备份必须互斥。排队可取消，获准后仍须核对文件状态。变动时验证路径冲突、取消和恢复。禁止为每首歌无限创建 goroutine，禁止在数据库写事务中等待网络或音频复制。

## 旧代码页与系统能力

`charset` 现有的 x/text 仍处理常用编码。对其缺少的单字节字符集，`tools/generate-charsets.go` 用 GNU libiconv 1.18 逐字节核对并生成 `pages_generated.go`，只在更新映射时运行。运行时无需 iconv。Windows 额外按需检测 [NLS 代码页](https://learn.microsoft.com/en-us/windows/win32/intl/code-page-identifiers) 和 [系统 ICU](https://learn.microsoft.com/en-us/windows/win32/intl/international-components-for-unicode--icu-)，只使用系统目录中的 DLL。不可用项不显示。没有引入新的 Go 模块或跨包依赖。

## 性能与验收

- 界面线程只处理交互和必要的展示更新。磁盘、网络、批处理和大图解码放到后台，支持取消，丢弃过期结果。列表按可见范围分页，缓存设上限，避免每帧全量查询、解析或分配。
- 扫描跳过未变化文件，优先读摘要，复用单曲已读结果。索引批量更新使用有界事务和预编译语句。重复查找可用带类型的 Go `map`，密集连续编号优先评估范围或位图，避免给全库常驻一份重复索引。
- 修改热点路径须在同机、同磁盘、同样本和相同备份配置下比较前后结果。保存看每次耗时、有效吞吐量、分配字节和次数，批量另看总耗时、成功曲数和曲目每秒，界面看帧耗时与工作集。出现可重复退化须定位并消除，必要的取舍须列明影响及原因。禁止凭单次波动宣称提速。
- 默认运行相关短测。涉及依赖时跑第一条，涉及音频写入时跑第二条。显著变化的复测数据、环境及测量范围记入 [PERFORMANCE.md](PERFORMANCE.md)。

```powershell
.\tools\with-build-env.ps1 { go test ./tools -run '^TestModuleBoundaries$' -count=1 }
.\tools\with-build-env.ps1 { go test ./internal/media -run '^Test(Containers|FailedReplacePreservesUndo)$' -bench '^BenchmarkSave$' -benchtime=5x -benchmem -count=1 }
```

依赖检查覆盖 `internal/` 下所有平台的非测试 Go 文件。它只检查直接导入，状态归属和职责划分仍须审查。[保存基准](internal/media/save_bench_test.go) 用临时目录中的合成 FLAC 交替修改曲名，分开测量开关备份的 `media.Save`。吞吐量按输入文件大小计算，未覆盖索引、界面或真实曲库批量写入。
