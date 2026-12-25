# Serow

> **实验性软件。** 界面、配置格式与行为仍可能随版本变化，暂不承诺向后兼容。

Serow 是 HugeSCM（内部代号 zeta）与 git 仓库的提交与审阅工作台：一个窗口里
看改动、读代码、查历史、管 stash、跑终端。重点是 **diff 与提交质量**，以及
**大仓库下依然流畅**。支持本地与远端 VCS 操作、合并 / 变基 / cherry-pick / revert；force push、PR 与代码评审不在范围内。

## 状态与平台

| 项目 | 状态 |
|---|---|
| 仓库类型 | HugeSCM（zeta 后端，进程内）与 git（CLI 后端） |
| Linux | 开发与 CI 主力平台 |
| macOS | 支持；`make serow-package` 产出未签名的 `Serow.app` |
| Windows | 代码路径存在，尚未作为发布目标验证 |
| 许可 | Apache-2.0，见 [LICENSE](../../LICENSE) |

## 构建与运行

Go 版本以 [go.mod](../../go.mod) 为准（当前 `go 1.27.3`）。

```sh
go run ./cmd/serow [仓库路径]

make serow            # bin/serow/serow
make serow-package    # dist/serow-<version>-<os>-<arch>.tar.gz
make serow-bali-package  # bali 打包 -> out/serow/（需 bali；Windows 出 zip + setup 安装包）
```

bali 的 crate 配置在 `cmd/serow/{bali,crate,winres}.toml`。Windows 目标走 GUI
子系统（`-H windowsgui`），版本戳经 `SEROW_LDFLAGS` 以单个 `-ldflags` 传入；
安装包（`--pack setup`）按当前用户安装并创建开始菜单/桌面快捷方式。

可选依赖：`git`（git 后端）、`ripgrep`（搜索与替换）、`gopls`（Go 的补全、
定义、hover、诊断与格式化）。缺失时界面给出提示，不影响其他功能。

## 启动形态

| 命令 | 形态 |
|---|---|
| `serow [<仓库>]` | 完整工作台；省略路径时恢复上次会话（无会话则欢迎页），`serow .` 打开当前目录 |
| `serow <文件>` / `serow --editor [<文件>]` | 编辑器；仓库内保留 LSP / diff / blame，仓库外为简单编辑器 |
| `serow --diagnostics <仓库>` | 仓库诊断窗口 |
| `serow --diagnostics --json <仓库>` | 不开窗口，向 stdout 输出报告 |
| `serow --terminal [<目录>]` | 终端窗口；`--shell`、`--profile`、`--cwd` 覆盖启动参数 |
| `serow --new-window [<仓库>]` | 新开工作台窗口（同进程；不恢复/写入主窗口 session） |
| `serow --reuse-window <仓库>` | 交给已有工作台窗口打开（默认带路径的后续启动新开窗口） |

所有形态共用一个 Serow 进程：首个启动创建一个进程，后续启动把命令行交给
运行中的实例，并在同一进程内开新窗口（共享配置、外观、键位与 LSP 服务）。
`serow <仓库>` 默认在新的工作台窗口打开（与 VS Code 一致）；`--reuse-window`
交接到已有工作台窗口（切仓库），`--diagnostics <仓库>` 默认交接到已有工作台
窗口（切诊断视图）；加 `--new-window` 则强制新窗。`serow <文件>` / `--editor`
/ `--terminal` 总是新开窗口；冷启动时 `--new-window` 仍由首窗持有会话。
macOS 上 Finder / Dock 的 `open-file`（拖入目录或文件）与无窗口时的 Dock
激活会打开或补齐工作台窗口；非终端启动会解析登录 shell 的环境变量（PATH
等），供 git、LSP、搜索与终端使用。

常规工作台内也能开窗口：终端菜单 → New terminal window；Diagnostics
面板右上角 → Open diagnostics in new window；文件 tab 右键 → Open in new
window（编辑器窗口）；仓库菜单 → Open current repository in new window 或
`Ctrl/Cmd+Shift+N`。终端菜单 → Run Task 从 `.vscode/tasks.json`（以及 Go /
Makefile / npm 自动发现）选择任务，在工作台底部终端面板以分屏 pane 运行；
面板已满或非工作台窗口时回退为同进程任务终端窗口。
无图形环境时使用 `--diagnostics --json`。

## 文件位置

| 文件 | 说明 |
|---|---|
| `~/.config/zeta/serow.toml`（遵循 `XDG_CONFIG_HOME`） | 外观、终端、键位与 profiles；手写注释会保留 |
| `~/.config/zeta/serow/session.json` | 最近仓库、视图、文件 tab、草稿、终端布局 |
| `~/.config/zeta/serow/terminal-session.json` | 开启记忆终端会话时 `--terminal` 的 tab、布局与显示回放 |
| `~/.config/zeta/serow/window-state.json` | 窗口位置、尺寸、最大化与全屏（mygo 管理） |

首次启动写入带注释的默认 `serow.toml`。升级时旧的 `~/Library/Application Support/{zeta,serow}`（macOS）与 `~/.config/serow` 会被迁入上述目录并清理旧副本。字段与边界见 [会话恢复](session.md)。

## 常用快捷键

全部动作可在设置窗 Keyboard 区或 `[keymap]` 表重绑；`Ctrl/Cmd+/` 显示完整
列表。

| 快捷键 | 动作 |
|---|---|
| `Ctrl/Cmd+P` | Command Center |
| `Ctrl/Cmd+Shift+F` | 搜索工作树；终端聚焦时查找 scrollback |
| `Ctrl/Cmd+W` | 关闭当前文件 tab |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | 文件 tab 环切换 |
| `Ctrl/Cmd+S` | 保存当前可编辑面 |
| `` Ctrl+` `` | 显示 / 隐藏终端面板 |
| `Ctrl/Cmd+Shift+D` / `Ctrl/Cmd+Shift+E` | 终端向右 / 向下分屏 |
| `Ctrl/Cmd+Shift+W` | 关闭焦点终端 pane |
| `Ctrl/Cmd+Shift+Enter` | 放大 / 还原焦点终端 pane（浮卡为最大化） |
| `Ctrl/Cmd+Ctrl+Enter` | 浮动 / 停靠焦点终端 pane（macOS ⌃⌘↩，其他平台 `Ctrl+Enter`） |
| `Ctrl/Cmd+Shift+V` | 切换 Markdown 预览 |
| `Ctrl/Cmd+,` | 打开设置 |

macOS 上 `Ctrl/Cmd` 表示 ⌘，其他平台按 `Ctrl`；两段式组合键以空格分隔。

## 文档

| 文档 | 内容 |
|---|---|
| [architecture.md](architecture.md) | 进程与包结构、窗口与状态、后端、数据流 |
| [modules.md](modules.md) | 分层、模块归属与依赖门禁 |
| [features.md](features.md) | 各工作面的行为与边界 |
| [ui.md](ui.md) | 布局、设计语言、组件与可访问性 |
| [session.md](session.md) | `session.json` 的 schema、恢复与失败策略 |
| [quality.md](quality.md) | 测试与 CI、界面证据、缺陷分级 |
| [roadmap.md](roadmap.md) | 定位、现状、近期方向与非目标 |

## 参与贡献

开发与提交要求见 [CONTRIBUTING.md](../../CONTRIBUTING.md)；安全问题按
[SECURITY.md](../../SECURITY.md) 私下报告；许可与第三方声明见
[LEGAL.md](../../LEGAL.md)。