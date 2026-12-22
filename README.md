<p align="center"><img src="internal/uiapp/assets/logo.png" width="88" alt=""></p>

<h1 align="center">MeikoTag</h1>

<p align="center">Windows x64 原生音乐标签与歌词编辑器</p>

<p align="center">
  <a href="https://github.com/Moekotori/meikotag/releases"><strong>下载便携版</strong></a>　·　
  <a href="GUIDE.md">使用手册</a>　·　
  <a href="GUIDE.md#文件兼容与恢复">支持格式</a>　·　
  <a href="#项目架构">项目架构</a>　·　
  <a href="GUIDE.md#从源码构建">源码构建</a>
</p>

![MeikoTag 曲库与标签编辑界面](docs/editor.png)

## 快速上手

解压后运行 `MeikoTag.exe`，拖入歌曲或文件夹。双击曲名、艺术家或专辑即可编辑。

| 想做什么 | 怎么操作 |
| :--- | :--- |
| [补全标签](GUIDE.md#联网补全) | 按 `Ctrl+M`，分别挑选标签、封面和歌词的来源 |
| [筛选并批量修改](GUIDE.md#筛选与批量规则) | `Ctrl+Shift+F` 组合筛选，`Ctrl+H` 预览规则，`Ctrl+Shift+C` 自定义列 |
| [调整图片和管理多图](GUIDE.md#调整图片和管理多图) | 在「封面」页核对尺寸、类型和顺序，或通过「整理与导出 → 批量封面」统一整张专辑 |
| [整理整张专辑](GUIDE.md#整理与导出) | 按 `Ctrl+I` 粘贴曲目表，或按 `Ctrl+Shift+M` 搜索发行版本 |
| [逐字打轴](GUIDE.md#歌词) | 按 `Ctrl+L` 打开编辑器，边听边按 `Ctrl+T` 标记时间 |
| [单独编辑歌词](GUIDE.md#歌词) | 按 `Ctrl+Shift+L` 打开歌词文件，保存时默认另存一份 |

点击「已修改」核对差异，按 `Ctrl+S` 保存当前歌曲，`Ctrl+Shift+S` 保存全部。默认保留一版原文件，可从「文件」页恢复。

## 搭配 ECHO 听歌

在 MeikoTag 里排好曲序、校准歌词，再用 **ECHO** 无缝播放整张专辑。把逐字歌词和译文放到副屏，还能从 Steam 创意工坊换上喜欢的歌词样式。

**[在 Steam 查看 ECHO ↗](https://store.steampowered.com/app/5105090/)**　·　[曲库联动指南](GUIDE.md#连接-echo)

在「ECHO 曲库」选择全库、歌单或文件夹，支持 ECHO GPUI 和 Community。

- **导入到曲库**　只读导入索引，逐首对照标签、封面和歌词。
- **分析并回传**　[配置 FFmpeg](GUIDE.md#连接-echo) 后，在本机估算 BPM、测量综合响度和真峰值。确认后只补全曲库缺失项，不改动音乐文件。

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
