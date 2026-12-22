# MeikoTag 项目地图与开发规范

本规范适用于所有功能、修复和重构。数据完整性是前提。优先缩短单曲保存延迟、提高批量写入吞吐量，同时保持界面响应和有界内存。修改模块职责、依赖、入口或写入流程时，须在同一次变更中更新本地图。

## 模块边界

[main.go](main.go) 负责启动、打开索引、装配窗口与释放资源。下表列出 `internal/` 下各包的职责和**允许直接导入的项目包**。禁止反向依赖、绕道其他包访问私有状态，或把 MyGo 组件传入业务层。

| 包 | 主要入口与职责 | 允许依赖 |
| --- | --- | --- |
| [uiapp](internal/uiapp/) | `app.go`、`workspace.go` 组织界面，`plan.go` 构建预览，`history.go` 管理草稿历史，`edit.go`、`batch.go` 编排保存任务，`playback.go` 控制试听 | artwork、audition、echo、library、lyrics、match、media、organize |
| [audition](internal/audition/) | `open.go` 将按需解码器接到 MyGo 试听播放器。`packets.go` 处理 Ogg 与 Matroska 的音频包，复用 MyGo 的 FLAC、AAC 接口，使用 Pion 补足 Opus 解码。由 `record.go` 选择内置解码、DSD 或外部解码 | media、dsd、preview |
| [dsd](internal/dsd/) | `decoder.go` 读取 DSD 位流，按需降采样并定位 | 无 |
| [preview](internal/preview/) | `stream.go` 调用可选的外部 FFmpeg 进行本地流式解码，随试听结束释放进程 | 无 |
| [library](internal/library/) | `scan.go` 扫描，`store.go` 维护 SQLite 索引和恢复记录，`rename.go` 协调本地文件更名和索引更新，`order.go` 管理结果顺序，`report.go` 记录批次结果 | echo、media |
| [echo](internal/echo/) | `catalog.go`、`detail.go` 读取 ECHO 源库，`table.go` 转换标签表 | lyrics、media |
| [match](internal/match/) | `client.go`、`additional.go` 请求各来源，`search.go` 补搜与重试，`album.go` 查询整专，`score.go` 评分，`routing.go`、`resolve.go` 生成候选变更 | media、lazyregexp |
| [organize](internal/organize/) | `text.go` 解析清单，`pair.go` 配对并检查版本冲突，`template.go` 处理模板与编号，`files.go` 查找封面并导出独立文件 | lyrics、match、media、lazyregexp |
| [media](internal/media/) | `media.go` 定义摘要、记录和变更，`save.go` 统一保存与恢复。`caf.go`、`matroska*.go`、`mobile_audio.go` 处理容器，`pcm.go`、`ogg_audio.go`、`matroska_audio.go` 提供可定位的音频读取接口，`adts.go` 统计 AAC 帧。`disc.go` 和 `sidecar.go` 处理整碟与独立标签 | dsd |
| [lazyregexp](internal/lazyregexp/) | 为歌词、匹配与整理模块按需编译静态表达式，避免在单曲启动时创建尚未使用的格式识别器。只依赖标准库，不接收用户输入的规则 | 无 |
| [lyrics](internal/lyrics/) | `file.go`、`encoding.go` 读写歌词，`sidecar.go` 配对同名分轨，`midi.go` 只读提取。格式解析汇入 `sheet.go` 的行与词，`timing.go` 调度偏移与转换，`sheet_output.go`、`extra_output.go`、`portable_output.go` 生成目标格式 | lazyregexp |
| [artwork](internal/artwork/) | `thumbnail.go` 缩放封面，`jpeg_windows.go` 提供 Windows JPEG 实现 | 无 |

### 文件与接口

- 一个文件只承担一项明确职责。新增容器、歌词格式、平台适配或独立工作流分别建文件，测试就近放在 `*_test.go`。禁止把解析、SQL、网络、文件替换和界面渲染堆进同一个函数或通用工具文件。
- 按功能边界拆分。若改一种格式必须修改多个无关页面，先把规则收回格式模块。单纯分文件、继续读写同一组全局变量仍属高耦合。
- 跨包只传必要的数据、上下文和结果。优先复用 `Summary`、`Record`、`Patch`、`Receipt`。禁止跨模块共享可变全局状态、传递整个 `App` 或暴露数据库连接。需要替换实现时由调用方定义小接口。
- 新增包或依赖前，说明现有数据结构或接口为何不足，检查职责是否重叠。同步更新上表与[依赖检查](tools/architecture_test.go)，禁止为通过测试而放宽整层权限。

## 关键路径

| 要改的行为 | 从这里追踪 |
| --- | --- |
| 单曲打开、目录扫描 | `uiapp/app.go` → `library/scan.go` 的 `OpenForEdit` → 单曲优先用 `media.Read`，其余交给 `Scan` 按需调用 `media.Probe` → 索引 |
| 单曲、批量保存 | [edit.go](internal/uiapp/edit.go) 的 `save` 或 [batch.go](internal/uiapp/batch.go) 的 `process` → `CheckEcho` → `media.SaveGuarded` → `Store.RecordFill`，已保存的摘要、备份版本和补全标记在同一事务中更新 |
| 批量补全与恢复 | `uiapp/selection.go` 固定选择，`library/queue.go` 分段排队和持久化每项结果。`uiapp/job.go` 调度受限并发，`plan_online.go` 按原顺序收集预览。两条路径共享 `job.readFile` 和 `App.propose`。`match/detail_batch.go` 合并可共用的详情请求 |
| 草稿与表格 | `uiapp/recovery.go` 合并草稿写入，`library/drafts.go` 负责暂存，`uiapp/conflict.go` 逐项选择冲突值。`uiapp/table.go` 校验多份 ECHO 表格，`export_parts.go` 暂存导出分卷 |
| 整理与导入 | `uiapp/organizer.go` 获取按屏幕顺序排列的选区，`organize` 独立处理剪贴板、文件命名规则、专辑配对和编号。这些操作需要跨多首曲目核对，单首候选评分无法保证一对一分配。`uiapp/plan.go` 生成差异，`plan_view.go` 核对后按组暂存。 |
| 表格编辑与撤销 | `uiapp/cell.go` 从实际标签初始化输入，`history.go` 按组发布不可变草稿快照。保存或移除曲目后从历史中剔除对应 ID，部分失败不清除其他文件的草稿。 |
| 多来源补全 | `uiapp/online.go` 和 `sources.go` 保存每个字段的显式选择。批量按类别指定来源时，由 `match/routing.go` 检查每个候选和跨来源录音的一致性。 |
| 模板重命名 | `organize/template.go` 仅生成同目录文件名。由 `library/rename.go` 校验文件身份与关联，独占移动音频和现有备份，并在同一 SQLite 事务中更新路径、搜索文档与恢复记录。提交失败尝试回退，重命名不改写音频内容。 |
| 恢复原文件 | `uiapp/edit.go` 的 `undo` → `media.RestoreGuarded` → `Store.RecordSave` 刷新摘要与恢复记录 |
| 歌词导入、导出 | `lyrics.FindSidecars` 与 `uiapp/offline.go` 校验分轨，详细编辑和批量导入共用配对逻辑。单曲由 `lyrics.ExportTrack` 合并已对齐的轨道，工作台显式导出使用 `Sheet.Render` 和 `lyrics.Export`。整理导出见 `organize/files.go`，名称共用 `lyrics.Suffix`，内嵌歌词走音频保存流程 |
| 音频与附件保存 | Matroska 只移动标签与附件，保留音频块偏移并修正索引。各格式统一交给 `media.Save` 回读校验、备份和替换。Windows 替换与恢复遇到文件短暂占用时最多重试三次，重试前核对两端状态 |
| 检索与列表 | `uiapp/catalog.go` 处理搜索、多选和焦点 → `library/store.go`、`order.go` 查询并组织编号 → `uiapp/cache.go`、`track_row.go` 按需显示 |
| 核对与还原草稿 | `uiapp/inspector.go` 的「已修改」打开 `review.go` → 核对歌曲与草稿版本 → 仅还原勾选项，更新草稿和「未保存」列表。写入仍由保存操作发起 |
| 主题与背景 | `uiapp/dialogs.go` → `theme_gallery.go`、`wallpaper_controls.go`。配色由 `presets.go` 和 `theme.go` 映射到窗口主题。背景由 `wallpaper.go` 在后台单任务按文件长度限量读取，交给 `decodeFor` 复用 `media.CoverInfo` 校验和缩放。`wallpaper_effects.go` 管理效果预设，`wallpaper_surface.go` 统一计算各区域的透明度，`backdrop.go` 叠加壁纸与底色。原生构建通过 `tools/mygo/wallpaper.go.txt` 复用位图缩小层级，按模糊半径在源图上过滤，每个视图仅保留最近的过滤结果和一份最多 131,072 像素的合成结果。普通 Go 构建使用 MyGo 自带图层。设置按曲库保存，连续调节合并写入偏好，退出时提交末次值。 |
| 切歌与动效 | `uiapp/playback.go` 按当前结果切歌，`app.go` 核对加载序号和试听目标。`workspace.go` 短暂保留旧布局时禁用旧控件，`motion.go` 负责过渡和减少动态效果 |
| 试听与打轴 | `uiapp/playback.go` 限制并发打开并负责释放，`playback_clock.go` 为进度和歌词共用一次计时，窗口隐藏只保留行循环所需的唤醒。`seekbar.go` 松手提交跳转，打轴直接读取播放器位置。原生包在 `tools/mygo-overlay.ps1` 校验上游源码后为每个 FLAC 解码器复用一块立体声缓冲。 |
| 歌词查找与微调 | `uiapp/lyric_view.go` → `lyric_desk.go` 查找匹配行，查找不定位音频。逐字微调和拖动共用 `lyric_timeline.go` 的边界约束，松开才提交一次拖动 |

## 快速写入的硬性要求

1. **少写。** 合并同一文件本次确认的字段、歌词和封面变更，生成一个 `Patch`。跳过空变更，禁止按字段反复保存、每次输入就重写文件或为更新索引再次整曲读取。
2. **控制复制。** 音频原始数据按段或按流复制，复用有上限的缓冲区。禁止为修改标签将完整音频装入内存。新增格式复用 [save.go](internal/media/save.go) 的提交逻辑，禁止自行覆盖原件。
3. **保留完整校验。** 保存前检查变更和原文件状态。同目录写临时文件，回读核对标签、未改字段、封面与音频参数，完成同步。按用户设置保留备份，替换前再次检查取消和文件变化。禁止为提速擅自关闭备份、跳过同步或削弱冲突检测。
4. **失败可恢复。** 替换前失败或取消须保住原件与上次可用备份，清理临时文件。文件替换成功后用返回的摘要和回执更新索引。索引失败必须单独提示，禁止盲目重写已成功的音频。
5. **限制并发。** 当前 `Save` 与 `Restore` 共用写锁。同一文件的保存、恢复必须互斥。跨文件并发优化须限制并发数，验证路径冲突、取消和恢复。禁止为每首歌无限创建 goroutine，禁止在数据库写事务中等待网络或音频复制。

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
