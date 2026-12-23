<p align="center"><img src="internal/uiapp/assets/logo.png" width="88" alt=""></p>

<h1 align="center">MeikoTag</h1>

<p align="center">Windows x64 原生音乐标签与歌词编辑器</p>

<p align="center">
  <a href="https://github.com/Moekotori/meikotag/releases/latest/download/MeikoTag-windows-x64.zip"><strong>下载便携版</strong></a>　·　
  <a href="GUIDE.md">使用手册</a>　·　
  <a href="GUIDE.md#文件兼容与恢复">支持格式</a>　·　
  <a href="#项目架构">项目架构</a>　·　
  <a href="GUIDE.md#从源码构建">源码构建</a>
</p>

![MeikoTag 简单模式，右侧显示从文件名识别出的曲名「归途」和艺术家「夏野」](docs/editor.png)

## 快速上手

第一次用，可以先点首页的「用示例练习」。跟着做一次填入、核对和模拟保存，不会改动你的歌曲。

1. 解压后运行 `MeikoTag.exe`，把歌曲拖进窗口。
2. 在右侧改曲名、艺术家或专辑。像 `10 - 夏野 - 归途.wav` 这样的文件，核对建议后点「一键填入」就能补上歌名和歌手。
3. 点「保存标签」。默认会保留上一版文件。

默认打开「简单」模式。需要改音轨号、发行日期或自定义标签时，点窗口顶部的「进阶」。切换模式会保留当前选择和草稿。

启动后默认检查 [GitHub 正式版](https://github.com/Moekotori/meikotag/releases)，在后台下载并校验更新，下次启动生效。旧版保留为 `MeikoTag.exe.previous`。在「偏好设置 → 常规」可以改为仅检查或关闭启动检查。

| 想做什么 | 怎么操作 |
| :--- | :--- |
| [补全标签](GUIDE.md#联网补全) | 点「联网补全」选一条匹配的结果。进阶模式可分别挑选标签、封面和歌词的来源 |
| [筛选并批量修改](GUIDE.md#筛选与批量规则) | `Ctrl+Shift+F` 组合筛选，`Ctrl+H` 预览规则，`Ctrl+Shift+C` 自定义列 |
| [调整图片和管理多图](GUIDE.md#调整图片和管理多图) | 在「封面」页核对尺寸、类型和顺序，或通过「使用指南 → 筛选与批量整理 → 批量封面」统一整张专辑 |
| [整理整张专辑](GUIDE.md#整理与导出) | 按 `Ctrl+I` 粘贴曲目表，或按 `Ctrl+Shift+M` 搜索发行版本 |
| [逐字打轴](GUIDE.md#歌词) | 按 `Ctrl+L` 打开编辑器，边听边按 `Ctrl+T` 标记时间 |
| [单独编辑歌词](GUIDE.md#歌词) | 按 `Ctrl+Shift+L` 打开歌词文件，保存时默认另存一份 |

点击「已修改」核对差异，按 `Ctrl+S` 保存当前歌曲，`Ctrl+Shift+S` 保存全部。默认保留一版原文件，可从「文件」页恢复。

## 搭配 ECHO 听歌

在 MeikoTag 里排好曲序、校准歌词，再用 **ECHO** 无缝播放整张专辑。把逐字歌词和译文放到副屏，还能从 Steam 创意工坊换上喜欢的歌词样式。

**[在 Steam 查看 ECHO ↗](https://store.steampowered.com/app/5105090/)**　·　[曲库联动指南](GUIDE.md#连接-echo)

曲库联动仅支持 **Steam 版 ECHO**。可选全库、歌单、文件夹或单曲。

- **导入与关联**　只读导入索引，或按完整路径关联已打开的歌曲，对照标签、封面和歌词。
- **分析并回传**　自动查找 ECHO 自带的 FFmpeg。确认后补全 BPM、响度和真峰值，不改动音乐文件。

## 项目架构

MeikoTag 用 Go 和 MyGo 构建原生桌面界面，曲库索引保存在本机 SQLite。编辑和试听可离线使用，无需安装 ECHO。

```text
main.go                    启动应用、打开索引、创建窗口
└─ uiapp                   管理草稿、预览差异、调度后台任务
   ├─ library              扫描、检索、分页与恢复记录
   ├─ match · organize     联网匹配、曲目配对与批量整理
   ├─ lyrics · artwork     歌词解析、时间调整与封面处理
   ├─ audition · media     试听解码与音频文件读写
   └─ echo → analysis      曲库对接与本地音频分析
```

**保存标签**　先检查文件和关联曲库的待写任务，再由 `media` 写临时文件、回读校验并按设置备份。替换成功后，`library` 更新本地索引。

**回传分析**　`analysis` 只负责测量。`echo` 逐首复核文件和曲库记录，在短事务内写入结果。解码期间不占用数据库写锁。

[模块依赖与关键流程](https://github.com/Moekotori/meikotag/blob/main/MAP.md) · [性能实测](PERFORMANCE.md)

---

[Moekotori](https://github.com/Moekotori) · [MIT 许可](LICENSE) · [第三方许可](THIRD_PARTY.md)
