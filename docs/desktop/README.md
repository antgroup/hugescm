# Crane

> **实验性软件。** 界面、配置格式与行为仍可能随版本变化，暂不承诺向后兼容。

Crane 是 HugeSCM（内部代号 zeta）与 git 仓库的提交与审阅工作台：一个窗口里
看改动、读代码、查历史、管 stash、跑终端。重点是 **diff 与提交质量**，以及
**大仓库下依然流畅**。远端操作、合并、变基与代码评审不在范围内。

## 状态与平台

| 项目 | 状态 |
|---|---|
| 仓库类型 | HugeSCM（zeta 后端，进程内）与 git（CLI 后端） |
| Linux | 开发与 CI 主力平台 |
| macOS | 支持；`make crane-package` 产出未签名的 `Crane.app` |
| Windows | 代码路径存在，尚未作为发布目标验证 |
| 许可 | Apache-2.0，见 [LICENSE](../../LICENSE) |

## 构建与运行

Go 版本以 [go.mod](../../go.mod) 为准（当前 `go 1.27.3`）。

```sh
go run ./cmd/crane [仓库路径]

make crane            # bin/crane/crane
make crane-package    # dist/crane-<version>-<os>-<arch>.tar.gz
```

可选依赖：`git`（git 后端）、`ripgrep`（搜索与替换）、`gopls`（Go 的补全、
定义、hover、诊断与格式化）。缺失时界面给出提示，不影响其他功能。

## 启动形态

| 命令 | 形态 |
|---|---|
| `crane [<仓库>]` | 完整工作台；省略路径时打开当前目录 |
| `crane <文件>` / `crane --editor [<文件>]` | 编辑器；仓库内保留 LSP / diff / blame，仓库外为简单编辑器 |
| `crane --doctor <仓库>` | 仓库体检窗口 |
| `crane --doctor --json <仓库>` | 不开窗口，向 stdout 输出报告 |
| `crane --terminal [<目录>]` | 终端窗口；`--shell`、`--profile`、`--cwd` 覆盖启动参数 |

`--doctor` 默认把请求交给已运行实例后立即返回；`--wait` 阻塞到窗口关闭，
`--quiet` 抑制 stderr 的启动提示。无图形环境时使用 `--doctor --json`。

## 文件位置

| 文件 | 说明 |
|---|---|
| `<config>/zeta/crane.toml` | 外观、终端、键位与 profiles；手写注释会保留 |
| `<user-data>/session.json` | 最近仓库、视图、文件 tab、草稿、终端布局 |
| `<user-data>/window-state.json` | 窗口位置、尺寸、最大化与全屏（mygo 管理） |

首次启动写入带注释的默认 `crane.toml`。字段与边界见 [会话恢复](session.md)。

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