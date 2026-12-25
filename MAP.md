# MeikoTag 项目地图与开发规范

本规范适用于所有功能、修复和重构。数据完整性是前提。优先缩短单曲保存延迟、提高批量写入吞吐量，同时保持界面响应和有界内存。修改模块职责、依赖、入口或写入流程时，须在同一次变更中更新本地图。

音乐标签的七个入口、跨工具兼容性和专项验证见[音乐标签缺口复核](docs/tagging-implementation.md)。

## 模块边界

[main.go](main.go) 负责启动、打开索引、装配窗口与释放资源。下表列出 `internal/` 下各包的职责和**允许直接导入的项目包**。禁止反向依赖、绕道其他包访问私有状态，或把 MyGo 组件传入业务层。

| 包 | 主要入口与职责 | 允许依赖 |
| --- | --- | --- |
| [uiapp](internal/uiapp/) | `app.go`、`workspace.go` 管理窗口。选择、预览、草稿和任务各自持有状态，界面只编排读写。 | analysis、artwork、audition、boundedfile、charset、echo、library、lyrics、match、media、organize、update |
| [update](internal/update/) | `github.go` 查询固定仓库的正式版。`install.go` 流式下载、校验、备份并替换程序，不接触窗口、曲库和音频。 | 无 |
| [audition](internal/audition/) | `record.go` 选择解码器，`open.go` 接入 MyGo，`audio_blocks.go`、`adpcm.go`、`ima.go` 和 `qoa.go` 处理可定位的压缩采样。 | media、dsd、preview |
| [dsd](internal/dsd/) | `decoder.go` 按需降采样 DSD，`disc.go` 读取 SACD 扇区，`dst_*.go`、`framed.go` 按帧解压和定位。 | 无 |
| [preview](internal/preview/) | `stream.go`、`game.go`、`chip.go`、`console.go` 仅在试听本机文件时启动所需解码器，退出或取消时释放进程和临时数据。 | decoderpath |
| [lazyregexp](internal/lazyregexp/) | 仅为静态表达式提供延迟编译，不接受用户输入的规则。 | 无 |
| [charset](internal/charset/) | `decode.go` 限长解码并识别字节序、声明和旧编码。文件访问、业务格式和回写策略归调用方。 | lazyregexp |
| [library](internal/library/) | `scan.go` 扫描，`store.go` 维护 SQLite 索引和恢复记录，`rename.go` 协调联动改名，`report.go` 记录任务结果。 | echo、media、lyrics、playlist、filemove |
| [playlist](internal/playlist/) | `rewrite.go` 根据原文和路径映射更新歌单，`export.go` 编排相对路径 M3U8，不读写磁盘或数据库。 | charset |
| [echo](internal/echo/) | `catalog.go`、`detail.go` 只读浏览，`table.go` 解析标签表。仅向 Steam 版原生曲库回传缺失的测量值，`portraits.go` 在库旁补缺失的艺人头像。 | analysis、charset、lyrics、media |
| [analysis](internal/analysis/) | `measure.go` 调度和取消 FFmpeg 原声道测量，`meter.go`、`album.go` 处理单曲和整专响度，`tempo.go` 和 `key.go` 估计 BPM 与调性，`fingerprint.go`、`local_fingerprint.go`、`local_index.go` 提取和比对本地指纹，`split.go` 在临时目录解码分轨。不访问曲库或播放器。 | decoderpath |
| [match](internal/match/) | `client.go` 请求数据，`search.go` 补搜和重试，`album.go` 查询专辑，`edition.go` 识别版本，`score.go` 评分，`resolve.go` 生成候选。 | media、lazyregexp |
| [organize](internal/organize/) | `pair.go` 跨文件配对，`template.go` 处理模板与编号，`filter.go`、`rules.go` 处理筛选与规则，`files.go` 查找封面或导出副本。 | charset、lyrics、match、media、lazyregexp |
| [media](internal/media/) | `media.go` 定义 `Summary`、`Record`、`Patch`。`save.go` 统一编排保存与恢复，`sidecar.go` 处理独立标签。 | boundedfile、charset、dsd、filemove |
| [lyrics](internal/lyrics/) | `file.go`、`export.go`、`encoding.go` 读写歌词，`sidecar.go` 配对分轨，`sheet.go` 统一行与词，`timing.go` 处理偏移。 | boundedfile、charset、lazyregexp、filemove |
| [boundedfile](internal/boundedfile/) | `read.go` 用同一文件句柄检查普通文件大小，按上限一次分配，读取时检测长度变化。内容校验归调用方。 | 无 |
| [artwork](internal/artwork/) | `thumbnail.go` 缩放封面，`jpeg_windows.go` 提供 Windows JPEG 实现。`adjust.go` 控制裁切、方向及有界转码，`area.go` 逐行缩小大图。 | 无 |
| [filemove](internal/filemove/) | 同卷排他改名和暂存文件身份复核。曲库移动、媒体备份、独立标签、封面、歌词和分轨共用，避免跨层依赖和先检查再覆盖的竞态。 | 无 |
| [decoderpath](internal/decoderpath/) | `path.go`、`steam_windows.go`、`fpcalc.go` 定位本机解码器与指纹工具。选择可执行文件时不使用媒体路径或元数据。 | 无 |

### 文件与接口

- 一个文件只承担一项明确职责。新增容器、歌词格式、平台适配或独立工作流分别建文件，测试就近放在 `*_test.go`。禁止把解析、SQL、网络、文件替换和界面渲染堆进同一个函数或通用工具文件。
- 按功能边界拆分。若改一种格式必须修改多个无关页面，先把规则收回格式模块。单纯分文件、继续读写同一组全局变量仍属高耦合。
- 跨包只传必要的数据、上下文和结果。优先复用 `Summary`、`Record`、`Patch`、`Receipt`。禁止跨模块共享可变全局状态、传递整个 `App` 或暴露数据库连接。需要替换实现时由调用方定义小接口。
- 新增包或依赖前，说明现有数据结构或接口为何不足，检查职责是否重叠。同步更新上表与[依赖检查](tools/architecture_test.go)，禁止为通过测试而放宽整层权限。

## 关键路径

[打开与编辑](#打开与编辑) · [批量整理](#批量整理) · [保存与恢复](#保存与恢复) · [联网与曲库关联](#联网与曲库关联) · [歌词与试听](#歌词与试听) · [设置与发布](#设置与发布)

### 打开与编辑

**单曲打开、目录扫描**

- `main.go` 在启动前注册 Finder 打开事件。Linux 仅安装器生成的 `--desktop -- %F` 入口启用 MyGo 的同用户单实例锁。`desktop.go` 按发送端工作目录还原相对路径，常规命令行、自选索引和 ECHO 请求互不转发。
- `uiapp/documents.go` 在界面线程合并文件请求，等待扫描、写入和弹窗结束。系统打开的歌词在独立工作台按顺序编辑，只有显式拖放才向当前歌曲导入。`uiapp/mac_menu.go` 根据当前工作区的快捷键构建原生菜单，沿用单元格提交和关闭保护。
- `library/path_index.go` 在 macOS、Linux 使用精确路径键。目录范围使用二进制索引区间，避免 LIKE 混入大小写不同的目录。Windows 保留原有 NOCASE。旧库在独立连接的一次事务中按原编号重建路径唯一约束，重建索引和统计触发器，提交前核对外键。`availability.go` 仅在索引身份唯一且两个在盘路径指向同一普通文件时沿用原路径。
- 扫描跳过 AppleDouble 辅助文件、索引和桌面回收站。外置歌词保留主名大小写，格式后缀仍兼容大小写变化。`organize/folder_cover.go` 在 Unix 以单页识别目录封面混合大小写，大目录按常用拼写直接探测，批量处理沿用每目录缓存。

- `main.go` 在后台打开 SQLite，`uiapp.PrepareEditor` 通过 `library/preferences_snapshot.go` 一次读取偏好，取得草稿版本、恢复与修复提示。原生窗口并行创建，等待超过 180 ms 时由 `uiapp/startup.go` 显示状态。窗口线程挂载编辑器后按 128 首一页恢复草稿摘要，随后检查旧索引。

- `uiapp/app.go` → `library/scan.go` 的 `OpenForEdit` → 单曲优先用 `media.Read`，其余交给 `Scan` 按需调用 `media.Probe` → 索引。
- 一次传入多条路径时，`library/scan_order.go` 用有界窗口并发探测，按枚举顺序交给索引。单目录扫描沿用原并发路径。按添加顺序升序拖入多个音频时，若用户未另选歌曲，定位首个成功导入的文件。
- 原生 FLAC、MPEG、分块音频等用同一文件句柄取得状态和解析数据，`media/window_pool.go` 最多保留 8 个 8 KiB 缓冲。只读视图仅在下次访问前有效，返回的封面独立持有。
- `mp3.go` 完整打开时复用首尾边界校验音频并解析一次 ID3，`probe.go` 读取摘要或扩展字段时按偏移跳过图片正文。
- `library/pages.go` 复查时只取编号、路径、大小和修改时间。`media/probe.go` 校验 MPEG 帧边界，打开、扫描和写前核对共用无效音频判定。

**检索与列表**

- `uiapp/catalog.go` 处理搜索、多选和焦点 → `library/store.go`、`query_ids.go`、`membership.go` 在同一快照内分批读取命中编号 → `pages.go` 加载目标页 → `uiapp/cache.go`、`track_row.go` 只重建摘要变化的行。
- `library/draft_view.go` 与 `draft_query.go` 合并已暂存的草稿和磁盘索引，`uiapp/draft_view.go` 补入内存改动并更新筛选数量。
- `uiapp/workspace.go` 的「有歌词」「有封面」用可见总数减去对应缺失数。曲名、艺术家、专辑单项缺失按需在 `library/store.go` 的 `need_tags` 范围内筛选，以实际命中数显示结果，草稿单独核对各字段的空值变化。
- 正在编辑的行暂留至切歌或重新筛选。`DisplayPage` 按标题索引检查跨页重名，列表补充文件位置。查询同时返回隐藏的音游草稿编号，侧栏排除对应增量。损坏的草稿只回退到索引显示，打开和写入仍报错。
- `uiapp/cache.go` 在单曲改名时只核对已缓存页面里旧标题和新标题的同名关系。缩略图同时区分独立标签版本，索引重新关联与改名时同步更新该版本。

**切歌与动效**

- `uiapp/playback.go` 按当前结果切歌，`track_load.go` 取消上次加载，后台核对缓存、草稿与磁盘版本。
- 提交结果前再次检查上下文和选中编号，同曲重选也丢弃过期结果。`workspace.go` 短暂保留旧布局时禁用旧控件，`motion.go` 负责过渡和减少动态效果。
- `thumbnail_queue.go` 延迟加载可见行，移出视野就取消，同时最多读取两张列表封面。
- 选中歌曲单独加载，歌词编辑、预览和精调通过 `lyrics.go` 按需查找同名文件。
- 快捷页面和详细编辑器只为缺失的轨道显示同名歌词提示。单份直接载入，多份可整组或单独选择，按文件组识别轨道。详细编辑把载入状态纳入撤销历史，收起提示后仍可从菜单重新载入。

**简单与进阶编辑**

- `uiapp/settings.go` 在「常规 → 编辑模式」切换简单与进阶，`shortcuts.go` 保留曲库快捷键 F4，`choices.go` 按曲库记住选择。两种模式共用同一选区、编辑器、草稿与保存流程。
- 简单模式下 `inspector.go` 只展开三个常用字段，`simple.go` 通过 `match.FromTrack` 就地解析文件名，点击后复核空字段并作为一步草稿应用。
- 同目录封面复用已有预览。单曲手动联网切换候选时，`online.go` 在简单模式只保留当前候选，进阶模式可跨来源选取。

**新手引导与练习**

- 空曲库时，`uiapp/start.go` 展示文件、文件夹、歌词和 ECHO 曲库入口，`start_art.go` 用内置矢量图标绘制可点击的唱片封套。
- `uiapp/start.go`、`guide.go`、`onboarding.go` 提供练习入口。
- `practice.go` 复用 `simple.go` 的识别与互换控件，示例只存在对话框内，不创建曲目或真实草稿，Ctrl+S 模拟保存。
- 跳过引导或简单模式单曲保存并更新索引成功后隐藏提示，可从使用指南重开。

**简单模式的歌词和批量入口**

- `track_row.go`、`catalog.go` 和 `simple.go` 共用 `lyrics.go` 的歌词入口。显式添加或编辑时按歌曲编号聚焦一次，缺少原文时从原文轨开始。正常切歌保留列表焦点。
- `common_fields.go` 为全部批量字段保留输入，自动展开已填内容和可补空的共同值。`batch.go` 在无输入时禁用预览、直接写入和预览快捷键，批量补全单独按来源与范围处理。

**键盘操作**

- `uiapp/desktop_keys.go` 统一处理 Mac 修饰键、系统保留键及提示。实际绑定、菜单和 F1 共用平台选择。

- `uiapp/workspace.go` 按曲库或歌词工作区挂载 `shortcuts.go` 的按键，`shortcut_help.go` 共用绑定生成 F1 搜索。
- 列表、编辑页签和对话框按自身生命周期处理局部按键。`catalog.go` 处理键盘连选与移除确认，`cell.go` 在保存、切歌等命令前校验并暂存输入。
- `quick_tags.go` 的六个按键只向与试听目标一致的单曲草稿追加去重值。空值停用按键，菜单、按键分发和 F1 共用判断。
- 批量窗口的 Ctrl+Enter 只预览或存为草稿。保存文件和重命名都要明确选择对应按钮。

**表格编辑与撤销**

- `uiapp/cell.go` 从实际标签初始化输入，`history.go` 按组发布不可变草稿快照。
- 同一字段连续输入只替换当前步骤的终点，复用其他字段的只读值。保存或移除曲目后从历史中剔除对应 ID，部分失败不清除其他文件的草稿。

**核对与还原草稿**

- `uiapp/inspector.go` 的「N 项未保存」或 Ctrl+D 打开 `review.go`。可逐行或整首标记还原、撤销标记，取消时丢弃标记。确认时复核歌曲与编辑版本，再更新草稿，可同时用单曲保存流程写入其余修改。
- `uiapp/draft_save.go` 按当前结果、全选例外和草稿取交集。Ctrl+S 保存当前歌曲，Ctrl+Shift+S 打开全部草稿确认。仅部分草稿被勾选时，可直接只保存所选。从差异预览可以返回原确认框。两个范围的编号在首次确认前冻结，提交时复核草稿版本和隐藏状态，排除已隐藏的音游草稿。
- `uiapp/review_lyrics.go` 分页对照歌词原文与草稿。

**草稿与表格**

- `uiapp/recovery.go` 合并草稿写入，`library/drafts.go` 负责暂存，多图草稿用 `draft_galleries` 保留顺序和清空操作，`uiapp/conflict.go` 可逐项选择或全选保留本曲草稿。
- `library/edit_versions.go` 记录草稿和歌词工作台版本，旧记录兼容读取。每个编辑窗口只更新或丢弃自己已核对的版本。保存后按版本删除，曲目移除提交后解除临时 ECHO 关联，清理该曲的撤销与重做记录。
- `uiapp/table.go` 校验多份 ECHO 表格，`export_parts.go` 暂存导出分卷。

### 批量整理

**整理与导入**

- `uiapp/organizer.go` 按显示顺序获取选区，派发各工具并保留返回调整的输入。`naming.go` 管理文件名模板、歌单目录与连续编号。加载、输入和预览共用音轨与碟号范围。
- `tracklist_import.go` 在后台读入曲目表并丢弃过期结果，`organize/text.go`、`delimited.go`、`cue.go` 解析清单、表格和 CUE。
- CUE 只提供字段与同一 FILE 内的起点差，不打开其中的路径。`plan_view.go` 组织核对窗口，`plan_rows.go` 筛选并渲染可见行，确认后按组暂存。
- `uiapp/select_all.go` 根据各窗口提供的可选数和已选数显示三态，选择仍由各窗口管理。联网字段、冲突草稿、粘贴列、规则操作和可用发行各自限定范围。
- `plan_selection.go` 复用预览列表的筛选编号，保留筛选外的选择。存疑项需确认，配对不确定和改名警告保留逐行核对。右侧全选仅处理当前歌曲，封面独立于文字字段，旧增益移除依赖新增益。

**表格和音频分析**

- `uiapp/cells.go` 和 `copy_cells.go` 冻结显示顺序与曲目 ID。`organize/cells.go` 限制 1 MiB、2,000 行数据和 32 列，保留空行。`split.go` 拆署名、版本和碟号。经 `planOptions.textOp` 逐行试算，预览和应用前复核列表代次。空值清除须额外选择。
- `uiapp/gain.go` 直接复用 `analysis.Measure` 生成可预览的标签。整专使用 `analysis/album.go` 汇总 400 ms 测量块再计算相对门限，保留最大真峰值。版本、碟轨、完整性、时戳或测量有问题就停止整专预览。取消不接受部分结果。该流程独立于 ECHO 分析回传。

**批量调度与预览**

- `uiapp/plan.go` 按任务分派预览，`planFile.readOriginal` 校验文件版本、草稿和关联曲库。
- `plan_local.go` 每次读 128 条摘要，按目录复用封面，整专配对、规则、编号和关联改名保留全选区核对。
- `plan_batch.go` 用 `batch_workers.go` 有序收集结果，`plan_online.go` 处理联网预览。联网和本地预览各限 128 MiB，共用图片只计一次。
- `plan_pages.go` 按行大小为独立批量编辑与补全分页，超限时保留已完成行，其余编号按原顺序进入下一批。本批写入成功自动打开下一批预览。如有失败或跳过，可从本次报告继续核对，后续歌曲仍需单独确认。
- `plan_view.go` 的批量编辑和补全预览可存为草稿或保存所选。`plan.go` 的 `commitPlan` 复核草稿快照，按勾选行和字段生成同一组改动。直接保存时先落盘草稿，再将本批确认的编号交给写入队列，不重跑匹配。失败项保留草稿。

**批量补全与恢复**

- 联网补全默认并发 12 首，可设为 1–16 首。本地写入最多 6 首，导出逐项执行。
- `uiapp/selection.go` 固定选择，`library/queue.go` 分段排队和持久化每项结果。
- `job_inputs` 在建队事务中记录路径、文件状态、文件标识、独立标签和草稿版本。`WorkPage` 同时读取歌曲和快照，替换前 `CheckWork` 再核对任务与版本。无快照的旧任务及已变化项目跳过，需重新选曲。部分补全只在本次写入成功提交索引后更新本项的重试依据。
- `uiapp/job.go` 调度受限并发，`plan_online.go` 按原顺序收集预览。
- `job.limitArtwork` 覆盖所有联网封面路径，包括跳过伴奏歌词。下载前按需获取两个名额之一，写入完成、失败或取消时释放。
- 预览与直接写入共用 `App.readFile` 和 `App.propose`。取消「跳过已补全」时忽略历史完成记录与「已有内容」的提前跳过，保留「只填入空字段」、草稿、伴奏和文件冲突检查。`match/detail_batch.go` 合并可共用的详情请求。
- `uiapp/job.go` 的 `web/2` 完成记录区分范围、仅补空、最低匹配度、ECHO 可见性、伴奏和来源选项。单曲自动应用、批量预览与写入共用该规则。旧记录缺少最低分，新任务不复用。
- Windows 旧索引可能留有临时文件的创建时间。新建的强制匹配任务遇到仅创建时间不同的文件标识时，`Store.RepairBatchFileKey` 在同一事务中核对任务快照及完成记录中的文件状态、完整变更标识和标签版本，只更正该项的索引与任务标识。无凭证、已换文件和续跑任务仍跳过。
- `jobOptions` 保存备份、仅补空、导出和跳过伴奏等任务设置。补全预览直接保存时保留 `GuardCompletion`，续跑时仍执行补全检查。
- 首次批量标签任务全部写入成功时，`job.go` 显示「查看报告」提示。`report.go` 用任务开始时间核对报告，避免打开其他批次。部分成功、失败、中断与恢复任务仍打开报告。
- `library/index_repair.go` 将已替换文件的回执、文件身份与草稿版本独立存入 `index_repairs`。报告把待修复项计入已写入，排除出失败重试。`uiapp/index_repair.go` 只读取并核对文件，再在事务中更新索引、保存历史与回执状态。

**组合筛选、自定义列和报告重选**

- `uiapp/workbench.go` 载入预设与列布局，`scope.go` 在后台分页合并摘要和同版本草稿。
- `catalog.go` 在虚拟列表外显示空结果。可保留关键词并退出当前筛选，或只清空关键词。`scope.go` 和侧栏共用筛选切换逻辑，避免重复发起查询。
- `library/fields.go` 最多并行读取两首，按路径、文件状态和独立标签变更标识缓存 512 份小文本。主动操作重新核对版本，`DraftTexts` 按页获取恢复草稿的筛选字段，不读图片。
- `media/text_fields.go` 优先跳过原生 MP3 与 FLAC 的图片。
- `columns.go` 只加载可见行。`column_sort.go` 对扩展列排序，文件名自然排序按数字段大小比较，不解析为定长整数，沿用后台摘要读取和排序预算。
- `library/restrict.go` 将关键词结果与筛选快照求交，核对报告批次后按整组重选。

**共同值、批量规则与审阅**

- `uiapp/common_fields.go` 排除草稿并核对共同值，转为规则时验证值不变。
- `rule_form.go`、`rule_sample.go` 每组六首试算，`organize/rule_review.go` 核对整专署名，`charset.go`、`han_windows.go` 处理文字转换。
- `plan.go` 对全选区重新读盘，`plan_compare.go` 提供逐字段取舍及清除确认，整组进入 `history.go`。
- 自动补词由 `batch.go` 和 `match.Instrumental` 控制，手动搜索仍可用。

**图片调整和多图保存**

- `uiapp/cover_preview.go` 优先使用选中歌曲的当前封面，否则从前六首取样。改动设置或关闭窗口会取消旧预览。
- `uiapp/cover_batch.go` 调用 `artwork.Adjust`，相同图片在同一批共享结果。
- `pictures.go`、`picture_view.go` 按需打开原生图片列表。
- `media/gallery.go` 定义有序的 `PictureList`，nil 只按原路径处理主图，非 nil 空列表明确删除全部。
- `id3.go`、`flac.go` 保留未改图块，`save.go` 在替换前回读多图顺序、类型、描述和内容。

**曲库体检和智能查重**

- `uiapp/collection_dialog.go` 选择当前结果或勾选范围，`collection_scan.go` 在后台每页 128 个编号读取已核对的磁盘字段。查重至少需要两首。普通检查无结果时可沿用原范围和选项直接深入检查。
- 深入体检才读取图片和歌词正文。`organize/health.go` 默认按目录和碟号检查，也能按明确发行跨目录归组。体检、`rule_review.go`、发行校对和整专响度共用编号解析。存在 0 轨时总数包含 0 轨，发行组不能单独指定某一发行。
- 查重的可选完整读取由 `media/compare.go` 共用一块 256 KiB 缓冲计算文件和音频区摘要。
- `organize/collection.go` 使用 `match.VersionBase` 去掉明确的版本后缀来查找候选，仍按原始曲名和标识核对冲突。
- `collection_detail.go` 按可见项显示、对比试听或交给已有筛选范围。
- 体检单独列出「音频无效」和「无法读取」，对缺失音频参数的旧 MP3 索引补做探测。

**离线指纹、节拍与调性**

- `uiapp/local_fingerprint.go` 复用曲库检查的只读范围。先查 `library/local_prints.go` 的曲目、路径、时间、文件身份和算法版本缓存，缺失时由 `analysis.LocalFingerprint` 调用本机 fpcalc 或 FFmpeg。只取前 120 秒。指定参考曲时逐首比对，范围互比使用有界候选索引。结果只供对比试听和选择。
- `uiapp/tone.go` 将需要的字段传给 `analysis.AnalyzeTrack`，节拍与调性共用 90 秒单声道采样。低置信度需手工确认，修正后仍走普通差异预览与草稿。Opus 在 `gain.go` 明确选择迁移才提议移除对应的 ReplayGain。预览排除新 R128 值时同步排除旧值移除项。

**音质升级与标签迁移**

- `library/collection.go` 复用只读枚举，`media.InspectFields` 优先跳过 MP3、FLAC 图片。
- `organize.Transfers` 只信任双向唯一且版本一致的配对。录音、发行、发行组、发行曲目、Discogs 冲突与整专配对共用 `match.EditionIDs`。发行证据不足需手选，个人标签过滤发行资料和录音标识，降清晰度的换图默认不选。
- `uiapp/collection_transfer.go` 每页最多 256 首，重新核对两边身份、目录、目标草稿与 ECHO 冲突。
- `organize/transfer.go` 只生成补丁，复用 `plan.go` 预览、草稿和正常保存路径。
- 歌单另经 `library/collection_playlist.go` → `playlist.Rewrite` 更新可靠配对的路径，确认后同目录暂存、回读、复核、独占发布副本，不覆盖原件。

**模板重命名**

- `uiapp/job.go` 的 `renameSelection` 统一提交已核对的映射。
- `organize/template.go` 生成同目录文件名。
- `library/rename_links.go` 按目录汇总歌词和本地歌单（含 CUE），由 `playlist.Rewrite` 解析歌单路径。
- 改名和归档预览共用 `lyrics.SidecarBases` 识别附件，包括带一层压缩后缀的同名歌词。完整文件名与主名都命中同一首歌时只计一次，有其他音频也能匹配时仍报冲突。
- 确认时只重算勾选的映射，核对文件身份、内容和目标占用，在事务前为每份歌单准备并回读一份临时文件。
- `library/rename.go` 在一次 SQLite 事务内更新路径、搜索文档与恢复记录，独占移动音频、独立标签、备份、外置歌词及歌单。失败时按相反顺序回退。
- 歌单原件留在歌单目录的 `.meikotag-backups`，音频和外置歌词不改写内容。

**目录归档与新歌单**

- `organize/archive.go` 解析候补字段、可选段、数字宽度和路径层级。实际重命名通过 `uiapp/naming.go` 的显式开关使用单层模板，沿用同目录更名事务。
- `uiapp/archive.go` 合并草稿并按选区生成拟归档路径。`library/archive.go`、`archive_attachments.go` 只读检查重名、关联文件、图片、歌单、恢复记录与 ECHO 影响，不建目录、不移动文件、不提交索引变更。
- `library/archive_plan.go` 收集音频、独立标签、歌词、封面、备份和歌单快照，`playlist.Relocate` 同步重算副本中相对引用。确认后 `uiapp/archive_execute.go` 刷新草稿日志，`archive_commit.go` 复核计划，`archive_files.go` 独占建立临时文件、流式复制、同步并回读 SHA-256。再次复核后才在短事务内发布，核对最终文件版本并更新移动后的路径、文件身份、搜索文档和恢复记录。复制不动原索引。移动保留源目录备份，拒绝已关联 ECHO 的文件。
- 归档发布和回退使用 `archive_rename_*.go`。Windows 走排他移动，Linux 和 macOS 走 `filemove.Atomic`。文件系统不支持原子排他改名时停止操作，避免创建硬链接后中断导致同一文件出现在两个位置。
- `archive_recovery.go` 和各平台 `archive_lock_*.go` 为同库归档提供进程间互斥。预备和提交前分别落库，提交事务同时移除恢复记录。`PrepareEditor` 打开后在后台按相反顺序恢复未提交的操作，保留无法确定身份或位置被占用的记录，避免覆盖新文件。
- `uiapp/export_playlist.go` → `library/export_playlist.go` → `playlist/export.go`。按选区显示顺序生成同卷相对路径，限制 16 MiB，校验文件身份，临时文件回读后独占发布新副本。

**歌单路径**　`playlist/encoding.go` 核对原文和新路径可无损往返。`cue.go` 仅替换同扩展名的音频 FILE 路径，`xml.go`、`jspf.go` 根据元素或 JSON 层级定位原文。

### 保存与恢复

**物理标签和跨格式读写**

- `uiapp/physical.go` 重新打开并核对当前文件，`media/physical.go` 与 `physical_read.go` 按原始字段、草稿、候选和预计目标生成有界只读报告。`credits.go` 比较组合署名、独立艺人和 ID 顺序。`edit.go` 使用相同的多值分隔与转义规则读写表格。
- `tag_text.go` 按 UTF-16 子段处理字节序。`id3.go`、`id3_convert.go` 识别 TORY、TDOR 和 MusicBrainz 类型及状态。`id3_rating.go` 将 POPM 单账户评分投影到 0–1，只修改评分字节，转换时保留各账户和播放计数。
- `vorbis_fields.go` 处理总数别名、组合编号、专辑艺人和演奏者角色。按需重建改变的物理项，保留其他演奏者的拼写和顺序。`mp4_atoms.go` 与 `mp4_preserve.go` 在临时文件调用 TagLib 前后核对自定义项，32 KiB 内的小型 ilst 合并处理，大图按偏移跳过。只在 ilst 与相邻 free 的空间内重排，不能安全保留则停止替换。

**编号、角色与 ID3 版本**

- `media/numbers.go` 将轨号、碟号、乐章号和各自总数分列。读入组合编号和独立总数时保留冲突，显式修改编号时才重组 TRCK、TPOS、MVIN、trkn、disk。MP4 数字先验证表示范围并规范化。乐章号和总数分别使用 ©mvi 和 ©mvc，`aliases.go` 映射 ©mvn、©mvc 和 shwm 的 TagLib 名称，读取时合并旧自定义值并保留冲突。FLAC 摘要和全文共用别名映射，写入只替换触及的同义字段。
- `media/id3_date.go` 和 `id3_people.go` 处理 v2.3 日期帧、IPLS、TIPL、TMCL。未触及的帧保留原字节。多值冲突由扩展页决选，自动补全和规则不能静默决定。
- `uiapp/id3_convert.go` → `media.PrepareID3` 检查原生 MPEG 标签版本、帧、日期、图片和角色。拒绝无法安全处理的转换。用户确认后 `savePrepared` 强制备份并复用 `SaveGuarded`、替换前回读、ECHO 检查与恢复记录。

**单曲、批量保存**

- [edit.go](internal/uiapp/edit.go) 的 `save` 或 [batch.go](internal/uiapp/batch.go) 的 `process` → `CheckEcho` 或补全专用的 `CheckCompletion` → `media.SaveGuarded` → `Store.RecordFill`。
- `media/save.go` 的 `copySections` 合并相邻小块，`stream_block.go` 通过弱引用复用 512 KiB 缓冲。
- 单曲保存后 `load` 重新核对索引、路径和磁盘状态，通过后复用已校验的记录。`updateSavedRow` 仅在无筛选、排序值不变且已有目标页时更新单行。

**恢复原文件**

- 两个恢复入口都调用 `uiapp/edit.go` 的 `confirmRestore`，按 `Receipt.SidecarBackup` 区分完整音频和独立标签。
- 首次创建独立标签前没有旧文件，恢复时按备份标记移除新文件。
- `undo` 复核草稿与 ECHO 冲突，再用 `media.RestoreWithBPM` 比较恢复前后已核验的标签并通知 ECHO，更新摘要与恢复记录。

**音频与附件保存**

- Matroska 只移动标签与附件，保留音频块偏移并修正索引。各格式统一交给 `media.Save` 回读校验、备份和替换。
- `makeBackup` 优先建立原件硬链接，不支持硬链接时临时复制，保留权限和修改时间，复核源文件后排他发布。`filemove.New` 在 Linux、macOS、Windows 分别使用 `RENAME_NOREPLACE`、`RENAME_EXCL`、`MoveFile`。旧 Unix 卷缺少排他改名时，普通新建路径可退回硬链接，禁止直接覆盖。
- `filemove/attributes_unix.go` 用文件描述符复制 Linux 用户属性和访问 ACL、Finder 标签、资源分支等指定属性，合计限 4 MiB。无法保留时取消写入。`filemove.Unchanged` 比对身份、普通文件权限、大小、修改时间和 Unix inode 变化时间。建立备份硬链接会改变 ctime，等待外部检查前在链接完成后重新取得基线，原来的标签与图片复核仍执行。
- `uiapp/lyric_export.go` 在后台调用 `lyrics.ExportContext`，同步并分块回读后再复核目标和发布。首次创建不覆盖并发写入，已存在的歌词仅允许替换经核对的可写普通文件。独立歌词的完成回调核对编辑器与修订号。
- Windows 自临时文件回读起保留允许更名且禁止写入的句柄。每次外部检查后复核临时文件身份、大小、时间与变更标识。替换成功后从同一句柄重新取得文件标识与变更标识，避免播放中替换继承旧创建时间导致索引失效。替换和恢复遇到短暂占用最多重试三次。`withBackup` 统一处理现有文件和首次创建独立标签的备份暂存与失败回滚。

**大标签与图片写入**

- `media/gallery.go` 仅在编辑图集时计算顺序、类型、说明和副图内容摘要，主图字节沿用标签版本。`draft_picture_bases` 随草稿保存原图集摘要。保存和冲突重新确认时核对，普通文字编辑不解析整套图片。
- 单图导出由 `uiapp/edit.go` 在后台调用 `media.ExportCover`。同目录临时文件同步后逐块回读，复核目标身份，再替换已有图片或创建新文件。

- `media/id3_parts.go` 按原顺序分段交给 `copySections`，大帧和图片正文只读引用，容器头和对齐填充单独计长。
- `flac.go` 在独占的内存块中整理 Vorbis 注释，保留未知条目和尾部数据，原生 FLAC 与 Ogg FLAC 共用。
- `revision.go` 按 4 KiB 分段计算文本摘要，保持版本标识格式不变。

**扩展格式与独立标签**

- `media/embedded.go` 登记可直接修改的字段。已有独立标签时继续使用它。字段、容量或只读限制使一次编辑无法完整写入时，整次编辑保存到独立标签，不混合两个目标。解析、校验和冲突错误直接返回。
- `SaveGuarded` 通过 `saveTo` 在对应写入锁下生成临时文件。扩展格式由 `embedded_*.go`、`real_write.go`、`hca_comment.go` 等生成修改区间。`vgm_write.go` 限制 VGZ 解压量，`smaf_write.go` 重算校验，`dst_index.go` 在 DFF 音频前移或后移时修正绝对索引。
- 替换前回读临时文件，比较标签、音频属性与源文件版本，独立标签的出现或消失也算冲突。恢复按 `Receipt.SidecarBackup` 判断备份的实际目标，重命名预检同时检查可能占用的伴随文件名。

- `media.readAs` 用文件头和边界校验有容器的格式，探测无独立标签时跳过指纹计算。完整读取复用头部并取中间和末尾样本。
- `saveSidecar` 与 `restoreSidecar` 通过 `sideVersion` 用同一读取器核对音频和标签。
- `write_gate.go` 在并发写入时额外核对独立标签及其实际备份的文件身份。校验后只替换 `.meikotag`。

**容器与采样**

- `media/caf.go`、`matroska*.go`、`mobile_audio.go` 处理容器。
- `pcm.go`、`ogg_audio.go`、`matroska_audio.go` 提供可定位的读取接口，`adts.go` 统计 AAC 帧。
- `tag_text.go`、`id3v1.go` 处理旧标签与尾部字段。`formats.go` 注册扩展格式，`embedded.go` 选择可写字段与独立标签。
- `studio_pcm.go`、`legacy_pcm.go`、`pcm_extra.go` 和 `raw_pcm.go` 处理采样布局。`sample_layout.go` 给 `audition` 提供经过边界检查的压缩块参数。
- `framed_audio.go`、`hd_audio.go`、`legacy_audio.go`、`portable_audio.go` 核对码流和容器。`la.go` 解析 LA04 保存的 WAV 块和绝对跳转表。写入时复用 `embedded_portable.go` 的 INFO 与 ID3 拼接，并按实际增量更新长度和地址。

**同后缀与无头数据**

- `chunks.go` 按标识区分原生 DSF 和 Dreamcast PSF。前者使用 ID3，后者使用 PSF 文本尾标或已有独立标签。`save.go` 在恢复前复核两端容器和版本。
- 索引查询附带原生 DSF 标记，未变化时跳过原生文件，外置标签继续重读。
- 裸 PCM 的扩展名独立登记，`library/scan.go` 经 `media.ScanCandidate` 只接受显式选择或带独立标签的候选。保存与试听共用参数校验，未指定完整参数不解码。
- 参数入口在 `uiapp/tools.go`。

**录音与游戏音频**

- `media/module.go`、`tracker*.go`、`psf.go`、`chip.go`、`nintendo.go`、`sound_bank.go` 解析模块、芯片音乐和游戏音库。
- 录音格式读取、采样比较与内置试听共用 `studioAudio`。长帧流按限长窗口估算时长。
- PSF 标签尾部最多 256 KiB。扫描、读标签和保存均不展开或执行音乐程序，不跟随外部库路径。多曲音库按文件保存，不合计子曲参数。

**MusicBrainz 标识**

- `media/musicbrainz.go` 归一旧 TXXX 和标准 ID3 键，录音 ID 通过指定所有者的 UFID 保存。其他所有者的帧不动。
- `match/resolve.go` 和规则均保护冲突值，`uiapp/inspector.go` 在扩展页提供明确选择。

### 联网与曲库关联

**多来源补全**

- `uiapp/online.go` 和 `sources.go` 保存每个字段的显式选择。
- 批量按类别指定来源时，`match/routing.go` 逐类检查候选，换用备用结果后再核对其他类别。指定来源出错且没有候选时记为失败，可重试。标签和封面共用的详情请求失败时，保留缺失项。
- `match/search.go` 为每首曲目独立打分，`resolve.go` 并发获取互不依赖的歌词、逐字歌词与封面。同一录音的标签和封面共用详情。
- `match/requests.go` 按主机排队，保留各平台请求间隔，每个客户端最多 16 个在途 HTTP 请求，等待中的同源请求会复查服务器的退避时间。
- 相同地址与大小限制共享请求，已校验的封面最多保留 4 张、合计 4 MiB。

**发行、图片和声学识别**

- `match/release_guard.go` 区分录音、发行、发行组、发行曲目和 Discogs 发行 ID。`brainz_positions.go` 保留重复轨位。候选顺序不能决定发行版本。只补歌词可以根据录音单独核对，版本未确定时不自动混入发行资料或图片。
- `match/client.go`、`batch.go` 和 `brainz_release.go` 传递发行组和独立艺人列表。多个不同 ISRC 仅按已有明确值消歧。`album.go` 比较去重过滤后的实际曲数、声明数及上限。`uiapp/album_works.go` 将作品、乐章和父级 ID 作为一组供用户选择。
- `uiapp/reconcile_files.go` 读入有界的文本快照，`organize/release_groups.go` 按明确发行号或目录和专辑名分组。`release_board.go` 按组查询、重试和配对，不跨组补位。单组可重配，多组按整组分批复用差异预览、暂存和撤销。
- `match/source_list.go` 仅从链接提取来源类型和编号，按固定地址读取公开曲目表。`source_table.go` 从有界 CSV / TSV 读取平台编号和配对字段。`uiapp/source_lyrics.go` 本地一一配对，按来源表中的位置保留结果。只请求歌词，支持按问题分类重试，预览时重新核对文件和草稿。
- `organize/ripper.go` 和 `cue_segments.go` 提取扇区，`match/disc_id.go` 按 TOC 计算 Disc ID，查询时只发送编号。整轨 CUE 从用户选中的音频预听，`uiapp/disc.go`、`cue_view.go` 保存手工修正，切换发行从原始信息重新配对。`analysis.RenderSplit` 只写暂存目录，`media.ExportSplit` 校验采样数、声道和源文件版本，复用 Save 写入标签并独占发布新文件。
- `match/discogs_positions.go` 为专辑曲数、配对和缺曲清单提供同一份曲序。连续同轨分段按位置合并并保留分段明细，标题分区、独立轨位和作品索引分开处理。
- `uiapp/album.go`、`album_lookup.go` 调用 `match/release_lookup.go`、`brainz_release.go`、`discogs.go` 和 `discogs_tracks.go`。仅从发行链接提取编号，固定服务地址。按 ID 获取的详情可在同一选择内复用。
- 切换专辑会取消旧封面请求。勾选导入封面时配对等待取图完成。`organize/pair.go` 按发行曲目和录音优先配对，`missing_tracks.go` 从未配对项生成清单。
- `match/art.go` 返回可选图。`uiapp/release_art.go` 按需加载，逐首合并 `PictureList`，不自动降低清晰度。深入体检只在摘要不同时调用 `cover_similarity.go`，复核首图文件状态，再以 `artwork/similarity.go` 比较缩略图。相似度仅用于报告。
- `uiapp/fingerprint.go` 在用户主动发起后调用 `analysis.Fingerprint`，优先本地 fpcalc，缺失时尝试 FFmpeg Chromaprint。`match/acoustid.go` 只查询，先选录音、再选发行及轨位。预览复核文件版本。
- 带密钥请求走 `match/private_request.go`，限定 HTTPS 主机，拒绝重定向，不使用共享响应缓存。密钥不进偏好、草稿或日志。

**自动匹配与手选**

- `match/identity.go` 预处理曲名、合作署名和版本，`score.go` 逐曲打分，`search.go` 仅对展示结果分组。
- `automatic.go` 的 `Evidence.Accepts` 与 `ReviewReason` 统一候选颜色、单曲和批量判断。先提示录音或发行冲突，再提示最低分。`Automatic` 和候选分组累计核对同组的录音与发行标识。只有本地明确标识能排除与其直接冲突的近分版本。
- `match/search.go` 按批量最低分和范围判断是否继续智能补搜，重试时保留录音、发行和轨位校验。`match/batch.go` 按曲目缩小仅填空的联网范围，首选来源缺少歌词或封面时再查尚未使用的来源。
- `match/supplement.go` 核对备用来源间的录音、发行和时长。LRCLIB 的歌词可单独保留，缺标签时不记为整项完成。已有歌词不占备用请求次数。
- `uiapp/match_threshold.go` 持久化 1%–100%（含边界，默认 96%），单曲可复用已返回的候选，批量和续跑使用任务快照。
- `uiapp/online.go` 按来源统计进度，所有来源完成后才按同一规则预选安全候选，保留用户手选。

**批量待手选**

- `uiapp/batch.go` 在联网前识别无法自动通过的查询，无候选、低分及版本冲突的歌曲进入待手选。
- 预览和任务报告共享 `library/report.go` 的待手选标记，报告分页与 `restrict.go` 的整组重选共用过滤条件。
- `uiapp/match_review.go` 核对曲目、文件版本和草稿，手选后返回原预览或暂存为可撤销的草稿，不直接改写文件。

**音游目录保护**

- `media/rhythm.go` 按目录名、谱面与游戏文件识别，任务内最多缓存 1,024 个目录。
- `library/scan.go` 跳过整目录，手动打开单曲时保留索引并标记隐藏。
- `library/rhythm.go` 的 `PrepareIndex` 在旧索引首次查询前读取关联 ECHO 的 `scan_game`，仅对尚未隐藏的路径分批检查目录。全部完成后才记录升级标记。查询、搜索与统计排除 `rhythm_hidden` 中的编号，保留草稿和恢复记录。
- `uiapp/startup.go` 在首屏等待超过 180 ms 时显示当前步骤、已检查数量和总数。恢复自定义列排序时可切回添加顺序，旧查询的结果和进度随之失效。
- 仅当前手动打开的编号由 `uiapp/app.go` 临时传入 `Query.RevealRhythm`，切歌或重新隐藏后清除。
- `uiapp/online.go` 将该曲的联网请求和应用限制为歌词，保留 `CheckEcho`。批量补全、整专预览和 ECHO 分析继续跳过音游。

**屏蔽 ECHO**　`uiapp/echo_visibility.go` 按索引保存偏好，联动首页、侧栏、详情、关于和批量工具。取消可选的源库读取与补全回退。已经导入的内容、歌词格式和 `CheckEcho` 写前检查保持有效。

**ECHO 右键补全与独立保存**

- [启动交接](echo_launch.go) 登记当前便携版路径，读取有界 JSON 选曲或兼容路径参数。
- [选曲索引](internal/library/echo_completion.go) 核对本地文件并按路径取回 ID，[补全入口](internal/uiapp/echo_completion.go) 限定结果范围，单曲完成匹配窗口初始化后回执，多曲和整专进入批量确认。仅 ECHO 标记的音游单曲也走临时歌词模式，首次入库即从普通列表隐藏。
- 新版 ECHO 通过环境变量 `MEIKOTAG_ECHO_DATABASE` 指定发起选曲的本地曲库。按文件和曲库记录建立仅限本次会话的关联，保存前复用 `CheckEcho` 或 `CheckCompletion`。单曲编辑器或批量确认加载后通过标准输出返回 `ECHO-READY` 和数量，失败或取消返回 `ECHO-FAILED`。
- 单曲、批量写入和撤销成功后，[本机保存记录](internal/echo/save_journal.go)在同一事务中记录路径、保存前后的文件大小与修改时间、BPM 是否变动。保留最近 32,768 次变更，每条路径只保留最后一次通知，供 ECHO 分页读取。旧版 ECHO 和记录失败时仍可按原选曲序号通过标准输出通知。
- Windows 的[播放中替换](internal/media/rename_windows.go)在普通重命名遇到占用时尝试原子替换，只允许支持共享删除的读取器继续读取原文件。
- 失败沿用原有的重试、冲突检查和备份回滚。

**Steam 版 ECHO 关联**

- 三端通过 `echo/desktop.go` 定位用户数据目录。启动成功后以临时文件替换 `MeikoTag/echo.path`，只登记当前可执行文件。Windows 取 LOCALAPPDATA，macOS 取 Application Support，Linux 取 XDG_DATA_HOME 或 ~/.local/share。自定义索引不会改变联动位置。
- `main.go` 与 `echo_launch.go` 限长接收标准输入选曲和发起曲库。Unix 的回执管道关闭不终止编辑器。`library/echo_completion.go` 逐项校验来源、文件身份和冲突，`uiapp/echo_completion.go` 在完整载入后确认。独立打开、批量和撤销沿用 `echo/save_journal.go`，仅成功写入后在当前用户目录更新有界记录，不写 ECHO 曲库。旧客户端保留序号回执。协议窗口短测见 `tools/smoke-echo.py`。
- `echo/catalog.go` 只读校验 SQLite 应用标识和曲目字段，排除社区版。优先发现当前曲库。
- `uiapp/workspace.go` 的 `echoNavigation` 在「未保存」下方单列「ECHO 曲库」分类，统一放置浏览曲库、全库分析、补全艺人头像和有记录时的上次导入。窄侧栏保留文字。`uiapp/echo_visibility.go` 控制整组可见性和分析、补全操作的忙碌状态。
- 首页、选曲窗口和全库分析共用 `uiapp/echo_source.go` 在后台查找本机曲库，并重新校验上次选择的路径。首页未找到曲库时，切回窗口自动重试，不轮询。
- 「专辑列表」由 `uiapp/echo_albums.go` 按需搜索、翻页，切换曲库、关键词或页码时取消旧查询并清空选择。`echo/albums.go` 在同一只读快照中查询 `albums`，每页 50 张，仅核对本页的 `local_album_tracks` 和曲目路径，复用导入筛选，不打开音频。导入与分析按专辑 ID 限定曲目，保留 ECHO 的手动合并与同名版本。
- 选曲时 `library.LinkEchoSelection` 每页 128 首，`echo/link.go` 核对唯一路径、文件大小及修改时间。
- 仅更新本地 `echo_links`，保留草稿与导入批次。更换已有曲目编号须显式重新关联。

**ECHO 艺人头像**

- 首页在查找中或未找到曲库时仍显示补全按钮，找到后按曲库直接启动。曲目页侧栏「ECHO 曲库」提供全库补全入口，窄侧栏显示「补全头像」。唯一发现的曲库直接启动，未发现或有多个曲库时打开选择器。范围窗口直接补当前范围。`uiapp/echo_portraits.go` 在开始及有头像时提醒开启「头像优先」。选曲按页取路径，由 `MatchLocal` 核对文件，不建立关联。全库、专辑等范围复用 `Catalog.constraint`。`echo/portrait_catalog.go` 每页读取 128 条 ECHO 署名，按艺人 ID 去重，联网前释放查询。
- `match/artist_portrait.go` 按艺人名查询网易云音乐，接受唯一同名、别名或译名匹配。服务返回 405、406、429、503 时头像查询暂停使用该源 5 分钟，改用 Deezer 的唯一同名结果。复用客户端分主机限速。`echo/portraits.go` 最多并发处理 6 份查询和图片，`artwork.Adjust` 输出最长边 560 像素的方形 PNG。单线程统计和发布，取消后回收任务。
- 核对常规和专辑艺人已有的手动、工坊图片，沿用 ECHO 本地艺人 ID 的文件名规则。`media.ExportNewCover` 同目录暂存、同步、回读，发布前复核曲库身份、选曲、署名和头像冲突，排他创建到曲库旁的 `.artist-artwork` 目录。取消保留已完成项。音频和两端数据库均不写入头像。

**ECHO 分析与回传**

- 本地标签编辑不需要 ECHO 曲库和回传权限，`uiapp/gain.go` 直接复用 `analysis` 的本机解码、取消与测量。`analysis/album.go` 合并瞬时直方图，在完整选区上重算相对门限与真峰值。结果进入差异预览和草稿，文件写入仍由原保存入口负责。
- 首页 `uiapp/start.go` 的「分析 ECHO 全库」与侧栏「ECHO 曲库 → 全库分析」均经 `analyzeWholeEcho` 直达确认窗口。固定 `Kind: "all"` 和空选集（`nil`），不查询歌单、文件夹和专辑，不读取或覆盖上次范围，不导入歌曲。后台只读校验所选曲库，切换时旧结果失效。
- 全库、指定范围、选曲和单曲入口共用 `uiapp/echo_analysis_dialog.go`，开始时固定目标库与范围，确认 BPM、响度或两项。以 `echo.AnalysisOptions` 传递本次勾选项及并发上限，未选曲库或分析项时禁止启动。批量并发偏好只在开始时记入 `toolChoices.EchoAnalysisWorkers`，与联网补全分开。单曲固定 1 首。
- `uiapp/echo_analysis.go` 在后台调用 `echo/analysis.go` 的 `Analyze`。曲库范围每次读取 128 条，选曲由 `library.LinkEchoSelection` 核对已有记录并补充缺失关联。只分析目标 ECHO 曲库中符合条件的本地曲目。
- `echo/analysis_workers.go` 按 `GOMAXPROCS` 自动选择并发数，自动和手动均限制在 1–32 首。任务与结果队列各容纳一组并发任务，已补全和未匹配项不进入解码队列。单处汇总进度。停止或枚举失败时取消在途解码，收齐已提交结果后才关闭曲库。
- 同一查询在枚举、写前复核和回读时只检查勾选项的缺失状态。关闭读取游标并核对文件和待写任务后，`echo/analysis_pairs.go` 在事务外调度分析，最多 16 个 FFmpeg 进程。分析项相同、预计测量时长相差不超过 20% 的两首可共用一次启动。每首占一个并发名额，最多等 3 ms 配对。时长仅用于调度，响度测量覆盖整首。
- `analysis/pair.go` 用独立音轨和命名滤镜测量。原声道计量后才限流节拍采样。`pair_pcm.go` 只解析本次 FFmpeg 输出的双音轨 PCM 管道，`pair_meter.go` 按音轨校验和汇总 100 ms 测量块。配对失败时丢弃整组输出，各自回到 `analysis.Measure`。同一模式连续两次失败后，本轮停止尝试配对。取消时不重试。
- 在等待写入前并行编码响度直方图。沿用曲库单连接，逐首在短事务内复核库身份、范围、缺失项、待写任务和文件身份，经 `analysis_write.go` 直接提交所选结果。BPM 写入 `tracks.bpm`，响度和真峰值写入 `local_track_loudness` 并同步 `local_track_loudness_cache`。完成后只刷新 ECHO 详情，保留草稿和播放位置。
- 中止分析时保留已提交曲目。普通导入、详情和标签保存不取得源库写权限。

### 歌词与试听

**旧编码文件**

- `charset.Decode` 优先核对手选编码、BOM、无标记宽字符特征和文件声明。
- UTF-7、SCSU、BOCU-1 的部分文件头参与解码状态，由 `Format.JoinedBOM` 让歌单和标签按同一规则往返。
- 正常 UTF-8 直接使用原切片，旧编码只对首个高位字节附近最多 4 KiB 做候选比较，再校验全文和解码后大小。
- 短文本候选接近时，`lyrics.Decode` 对第二种编码也做全文校验。`uiapp/lyric_file.go` 供用户对照同一份原文选择，`offline.go` 在批量导入时拦下歧义项。
- 手选编码不参与猜测。

**歌词导入、导出**

- `lyrics.FindSidecars` 与 `uiapp/offline.go` 校验分轨，详细编辑和批量导入共用配对逻辑。
- GZIP、BZIP2 和单文档 ZIP 仅在内存中打开，输入和展开后各限 4 MiB。压缩后缀参与分轨与改名，导出仅写新的文本文件。
- 工作台显式导出使用 `Sheet.Render` 和 `lyrics.Export`，UTF-8 副本同步更新 XML 或 SAMI 中的编码声明。
- 批量导出经 `organize.ExportAs` 保留原始分轨或由 `organize/lyrics.go` 选择唯一原文，和单曲共用 `lyrics.ExportTrack`、`lyrics.Suffix`。
- `lyric_tools.go` 在空白歌曲上直接载入单份原文，替换、对齐和编码选择仍需确认。详细编辑先保留在时间轴，Ctrl+Enter 应用到草稿，Ctrl+S 经相同歌词校验后调用 `edit.go` 的单曲保存，包含此曲原有更改。
- `lyric_file.go` 从独立歌词返回时可以另存，只有成功保存当前版本才退出。分卷导出通过 `lyric_export.go` 的完成回调复核版本。

**歌词格式**

- `lyrics/compressed.go` 限长读取压缩歌词和 MIDI，`rmid.go` 核对 RIFF 块，`midi.go` 逐轨识别编码并只读提取 MIDI、KAR、RMI。
- `lyrics/companions.go` 解析逐字时间和字幕。`sheet.go` 与 `echo.go` 按每条轨道的原始顺序对齐同一时间的多行。修改已有 ECHO 原稿时，`portable.go` 仍要求时间唯一，避免把译文写给错误的歌手。
- `sheet_output.go`、`extra_output.go`、`portable_output.go` 输出目标格式。

**歌词查找与微调**　`uiapp/lyric_view.go` → `lyric_desk.go` 查找匹配行，查找不定位音频。逐字微调和拖动共用 `lyric_timeline.go` 的边界约束，松开才提交一次拖动。

**试听与打轴**

- `uiapp/lyrics.go` 的「预览歌词」和 `playback.go` 的底栏入口共用 `lyric_preview.go` 的只读预览，优先显示当前轨道的草稿。「返回编辑」回到歌词页，底栏「收起预览」回到打开预览前的页签。
- `uiapp/playback.go` 限制并发打开并负责释放，`playback_clock.go` 为进度和歌词共用一次计时，窗口隐藏只保留行循环所需的唤醒。
- `seekbar.go` 松手提交跳转，打轴直接读取播放器位置。原生包在 `tools/mygo/main.go` 校验上游源码后为每个 FLAC 解码器复用一块立体声缓冲。
- `preview/stream.go` 为外部解码失败提供中文处理建议并保留底层错误。

**试听解码**

- `audition/open.go` 接入 `media.OpenPCM`，`packets.go` 处理 Ogg 和 Matroska 音频包，复用 MyGo 的 FLAC、AAC 接口和 Pion Opus。
- `audition/record.go` 优先使用内置解码，包括手动指定参数的裸 PCM、DSD 及 SACD 音频区。DFF 的 DST 优先使用经过检查的索引，否则按需建立稀疏索引。SACD 按帧时间定位。
- `decoderpath` 从程序目录、已配置的工具位置和 PATH 查找可信程序。游戏音频、OptimFROG、LA 和口述录音分别通过 vgmstream、ofr、la 和 meiko-dss 输出 WAV 管道。FFmpeg 预读并保留首批样本，仅在没有输出时尝试其他解复用器。AC-4、DSS、DS2 可使用独立 LibreMPEG，先重采样再以输出采样点裁切。
- SID、支持的 PSF 及部分模块和芯片音乐按需使用 ZXTune。只有用户试听时才调用 `media/program_preview.go`，校验同目录引用、长度、版本与 CRC，限制深度和总量，重写库名并将允许的参数交给私有临时目录里的副本。解码器随试听任务取消。
- SNSF 和 QSF 复用相同的配套库校验。`preview/console.go` 按库顺序解压受限的数据块并检查地址，只通过标准输入传递合并后的数据和时长。`tools/console-preview` 独立编译两个可选命令行程序，通过 `WavePipe` 输出 PCM。跳转时重放至目标采样点，主程序无需链接模拟器。
- `tools/dss-preview` 独立构建可选的 `meiko-dss`。锁定上游 dss-codec 版本，只读本机明文录音，先校验分块与样本数，SP、QP、QP7 按块解码，Grundig 单独限制输入。主程序的 Go 构建不需要 Rust。
- `tools/generate-audio-formats.go` 从 `media.Extensions` 与 `Record.EmbeddedFields()` 生成[逐后缀清单](docs/audio-formats.md)。新增后缀或调整试听顺序时同步检查工具中的试听说明和指南。

### 设置与发布

**偏好设置**

- `uiapp/workspace.go` 保留原工作区，`settings.go` 管理设置、主题与关于页。返回或 Esc 回上一级，完成回原工作区。
- `choices.go` 按曲库恢复工具选项，排除选区、草稿和操作确认。`preferences.go` 只排队最新快照，按上一次成功提交去重，后台调用 `Store.SetPreferences`。
- 退出前提交末次值并等待写入。

**预设保存**　`uiapp/workbench.go` 将预设类型存为固定标识，兼容旧版中文名称。预设和列布局仅在内容变化时重新编码。当前预设随偏好提交成功后才提示已保存。

**主题切换**

- `uiapp/settings.go` → `theme_gallery.go` → `theme.go` 将预设、强调色和显示模式应用到窗口。
- `theme_motion.go` 监听窗口主题（含系统明暗变化），按 MyGo 帧时钟同步工作区、主题缩略图和背景，连续切换从当前显示颜色接续，减少动态效果时直接应用。
- `theme_gradient.go` 在长边最多 128 像素的画布上合成两层渐变。主题与背景偏好按曲库合并保存，退出时提交末次值。

**背景**

- `uiapp/wallpaper_controls.go` 控制壁纸。
- 背景由 `wallpaper.go` 在后台单任务按文件长度限量读取，交给 `decodeFor` 复用 `media.CoverInfo` 校验和缩放。
- `wallpaper_effects.go` 管理效果预设，`wallpaper_surface.go` 统一计算各区域的透明度，`backdrop.go` 叠加壁纸与底色。
- 原生构建通过 `tools/mygo/wallpaper.go.txt` 复用位图缩小层级，按模糊半径在源图上过滤，每个视图仅保留最近的过滤结果和一份最多 131,072 像素的合成结果。
- 普通 Go 构建使用 MyGo 自带图层。

**关于与更新**

- `update/github.go` 按操作系统、架构和 Debian 安装路径匹配正式包。macOS 和 Linux 检查发布元数据后交给浏览器下载，不启动自动替换流程。下列安装、镜像和回退流程适用于 Windows x64。

- `uiapp/app.go` 窗口就绪后延迟检查，或从使用指南、偏好设置进入「关于」。
- `uiapp/updates.go` 串行检查、安装和重启。
- `uiapp/update_card.go` 共用检查结果，在标题栏、通知和关于页显示更新状态。发布说明可用 `### 更新亮点` 小节提供至多三条 `- ` 开头的纯文本短句，每条不超过 52 个字符。`update/github.go` 从已有响应提取，不解析链接，缺省时只展示版本与操作。
- 仅接受发布工作流生成的正式版标签与固定资产名，按 GitHub 返回的长度和 SHA-256 校验 ZIP，只解压根目录的 MeikoTag.exe，核对构建信息和原文件状态后同目录替换，失败尝试回退。
- 默认启动检查后自动安装，下次启动生效。关闭自动安装可仅提示。`update/version_windows.go` 核对包内文件版本、产品版本与标签，防止重复安装和降级。
- 后台安装时关闭窗口先取消并等待替换结束，再走原有草稿保护。

**更新下载源**

- 偏好设置和关于页共用 `uiapp/about.go` 的选择控件。`update/source.go` 在开始安装时按选择为固定资产 URL 加 HTTPS 镜像前缀。
- 镜像只提供 ZIP，版本、长度和摘要始终由 `update/github.go` 向 GitHub 官方 API 查询。

**macOS 和 Linux 持续集成与打包**

- [build.sh](build.sh) 和 Windows 构建调用 [tools/mygo](tools/mygo/main.go)，复制目标架构实际使用的源码、汇编和嵌入文件。校验上游 SHA-256 和替换次数，用独立模块文件启用 `meiko_native` 的按需列表、壁纸和 FLAC 优化。原生测试和编译共用同一份副本，保留模块缓存。
- macOS 使用 `lipo` 合并两种架构，添加系统菜单、图标和文件声明，临时签名后用 `codesign` 检查。Linux 打包便携目录、[用户安装脚本](tools/install-linux.sh)、图标、MIME 类型和桌面入口。有 `dpkg-deb` 时由 [build-deb.sh](tools/build-deb.sh) 使用相同二进制生成安装包。Linux 主机可选用 Zig 交叉构建测试包，Mac 临时签名由 rcodesign 完成。
- [desktop.yml](.github/workflows/desktop.yml) 由 CI 和正式版流程共用。原生主机运行短测、打包和[窗口导入检查](tools/smoke-desktop.sh)。Linux 检查 Debian 文件和用户安装版，实际通过 GIO 加入后续选曲。Mac 通过 Finder 打开事件加入第二首歌。发布任务收集五份桌面包及 Windows ZIP。
- `decoderpath/path.go` 检查 Unix 执行位，在 Mac 图形会话的 PATH 不完整时额外查找常用工具安装目录。`organize/han_darwin.go` 调用 Core Foundation，`han_linux.go` 通过已有的 purego 按需加载系统 ICU，转换实例限定在单次操作内。无需捆绑词典或随进程启动加载 ICU。

**Windows 持续集成与打包**

- `build.ps1 -Workshop` 在独立目录生成 ECHO 工坊版，链接时指定更新渠道。`uiapp/updates.go` 阻止工坊版检查和安装 GitHub 更新，沿用便携版偏好。`tools/workshop/package.ps1` 核对版本并生成清单、摘要和预览图，`plugin.mjs` 仅在用户点击工具时启动同目录的 `MeikoTag.exe`。双击程序沿用原启动和选曲注册流程。该包包含原生程序，使用开发者 Steamworks 发布路径，ECHO 通用创作上传器不接受此包。
- 工坊后续更新在开发机使用 Node.js 22 和 `steamworks.js@0.4.0`，无需打入客户端。执行 `node tools/workshop/update.cjs <content目录>` 检查文件清单、摘要和当前 Steam 账号在 ECHO 下的同名作品。加 `--submit <作品编号>` 只更新唯一匹配且编号一致的已有作品内容，保留可见性、介绍和预览图。
- [mygo-overlay.ps1](tools/mygo-overlay.ps1) 核对上游文件 SHA-256，每处替换必须精确命中约定次数。只改副本，保留模块缓存。
- [ci.yml](.github/workflows/ci.yml) 校验依赖 → [build.ps1](build.ps1) 用 MyGo 原生副本运行测试、构建并打包程序、文档、`LICENSE` 和第三方许可 → 用同一份 `native.mod` 执行 `go vet` → 上传便携 ZIP。
- [首页](README.md)、[使用手册](GUIDE.md) 和[音频后缀清单](docs/audio-formats.md) 一起打包。离线副本省略徽标和截图，未打包的源码链接指向对应标签或提交。
- CI 的 Go 缓存路径与 [with-build-env.ps1](tools/with-build-env.ps1) 保持一致。
- `go.mod` 将生成目录 `build` 和 `scratch` 排除在包发现范围外。
- [release.yml](.github/workflows/release.yml) 在正式版标签推送时核对版本，用 `TestPortableUpdate` 隔离安装打好的 ZIP 后再发布。
- 同名的 `.github/release-notes/v版本号.md` 提供发布说明，缺省时由 GitHub 生成。

## 快速写入的硬性要求

1. **少写。** 合并同一文件本次确认的字段、歌词和封面变更，生成一个 `Patch`。跳过空变更，禁止按字段反复保存、每次输入就重写文件或为更新索引再次整曲读取。
2. **控制复制。** 音频原始数据按段或按流复制，复用有上限的缓冲区。禁止为修改标签将完整音频装入内存。新增格式复用 [save.go](internal/media/save.go) 的提交逻辑，禁止自行覆盖原件。
3. **保留完整校验。** 保存前检查变更和原文件状态。同目录写临时文件，回读核对标签、未改字段、封面与音频参数，完成同步。按用户设置保留备份，替换前再次检查取消和文件变化。禁止为提速擅自关闭备份、跳过同步或削弱冲突检测。
4. **失败可恢复。** 替换前失败或取消须保住原件与上次可用备份，清理临时文件。文件替换成功后用返回的摘要和回执更新索引。索引失败必须单独提示，禁止盲目重写已成功的音频。
5. **限制并发。** `media/write_gate.go` 为 `Save` 和 `Restore` 共用，最多同时处理 6 个文件。同路径或文件身份重叠的原件、备份必须互斥。排队可取消，获准后仍须核对文件状态。变动时验证路径冲突、取消和恢复。禁止为每首歌无限创建 goroutine，禁止在数据库写事务中等待网络或音频复制。

## 旧代码页与系统能力

- `charset/catalog.go` 提供只读编解码器和分组副本，`declaration.go` 解析编码声明，`legacy.go` 比较候选。`uiapp/encoding_menu.go` 供多个入口共用。
- `converter.go` 隔离单次转换状态。`gb_editions.go`、`east_asian.go`、`shifted.go`、`surrogate.go`、`unusual_order.go` 处理版本、转义、代理对和特殊字节序。
- 常用编码使用 `x/text`。`single_byte.go` 按需构建映射。对 `x/text` 缺少的单字节字符集，`tools/generate-charsets.go` 用 GNU libiconv 1.18 逐字节核对并生成 `pages_generated.go`，只在更新映射时运行。运行时无需 iconv。
- `pages_windows.go`、`icu_windows.go` 在 Windows 额外按需检测 [NLS 代码页][nls] 和 [系统 ICU][icu]，只使用系统目录中的 DLL。不可用项不显示。

[nls]: https://learn.microsoft.com/en-us/windows/win32/intl/code-page-identifiers
[icu]: https://learn.microsoft.com/en-us/windows/win32/intl/international-components-for-unicode--icu-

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
