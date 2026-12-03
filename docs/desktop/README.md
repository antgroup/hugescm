# HugeSCM Crane

> **实验性（Experimental）**：Crane 仍在快速演进，界面、配置格式与行为
> 可能随版本变化，暂不承诺向后兼容；请把它当作预览，而不是稳定产品。

Crane 是 HugeSCM 大型仓库的提交与审阅工作台：打开仓库即可看改动、
读代码、查看历史、管理 stash、跑终端，不离开一个窗口。

它不是通用 git 客户端。产品重心是 **diff 与提交质量**，以及 **大仓不卡**；
远端操作、合并与代码评审不在当前范围内。

## 能力概览

| 工作面 | 你能做什么 |
|---|---|
| 仓库与工作区 | 一窗一仓；最近仓库切换；会话恢复（视图、选中、草稿、终端高度） |
| Files | 按 HEAD 快照浏览目录树；阅读文本、二进制 hex、栅格图片；语法高亮；文件历史 |
| 编辑器 | 打开文件 tab；编辑、保存、脏点提示、关闭前确认；Markdown source/preview |
| Changes | 勾选即暂存；逐文件/逐行暂存；discard；只提交已暂存集合；amend/undo |
| Diff | 统一/分屏视图；双行号；± 计数；随暂存态切换 |
| History / Graph | 提交列表、详情卡、单提交 diff、泳道路由与 ref chips |
| Stashes | 列表、patch、apply/pop/drop、创建 |
| Doctor | 只读仓库体检（大文件、膨胀、残留、忽略目录、身份、远端、LFS） |
| 终端 | 内嵌 pty；主题、搜索、链接、图片、OSC 通知；面板保活 |
| 设置与外观 | 主题、系统字体/字号、缩放、终端配置、启动目录、profiles |
| 导航 | Command Center（Ctrl+P）；分支选择器；文件 tab 环 |

## 构建与运行

```sh
go run ./cmd/crane [仓库路径]
# 或
go build -o crane ./cmd/crane
```

不带参数时打开当前目录。配置写在用户配置目录的
`crane.toml`；无文件时使用默认值并能从设置窗写回。

## 键盘

| 快捷键 | 动作 |
|---|---|
| `Ctrl+P`（macOS `⌘P`） | 打开/关闭 Command Center |
| `Ctrl+W`（macOS `⌘W`） | 关闭当前文件 tab（PC 上终端聚焦时让位给 shell 的删词） |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | 文件 tab 环前后切换 |
| `Ctrl+S`（macOS `⌘S`） | 保存当前可编辑面（PC 上终端聚焦时让位给 XOFF） |
| `` Ctrl+` `` | 显示/隐藏终端面板 |
| `Ctrl+F` / `Ctrl+G` | 编辑器内查找 / 跳行（由编辑器持有键盘时生效） |
| `⌘C/⌘V/⌘A`（macOS）；`Ctrl+Shift+C/V/A`（PC） | 终端内复制 / 粘贴 / 全选（Windows 另有 `Ctrl+V`、`Ctrl+C`，X11 另有 `Ctrl+Insert` / `Shift+Insert`） |

## 文档

- [架构](architecture.md)：窗口与状态模型、内部包、后端抽象、加载线程。
- [会话恢复](session.md)：保存内容、恢复时序、失败策略、分阶段计划。
- [界面](ui.md)：布局、设计语言、组件与状态语法、可访问性。
- [功能](features.md)：各工作面的行为与边界。
- [质量](quality.md)：规格、自动化与真机三道门禁。
- [路线图](roadmap.md)：定位、里程碑、当前差距与非目标。