# HugeSCM 配置文件说明

本文档详细说明 HugeSCM 支持的配置项和环境变量。

## 一、配置层级

HugeSCM 的配置系统支持三个层级（优先级从低到高）：

| 层级 | 位置 | 说明 |
|------|------|------|
| System | `<prefix>/etc/zeta.toml` | 系统级配置，所有用户共享（可通过 `ZETA_CONFIG_SYSTEM` 环境变量覆盖） |
| Global | `~/.zeta.toml` | 用户级配置，当前用户所有仓库共享 |
| Local | `.zeta/zeta.toml` | 仓库级配置，仅当前仓库有效 |

**优先级规则**：高优先级配置覆盖低优先级配置。

## 二、配置命令

### 2.1 查看配置

```bash
# 查看所有配置
zeta config --list

# 查看特定配置项
zeta config user.name
zeta config core.accelerator

# 查看特定层级的配置
zeta config --global --list
zeta config --local --list
```

### 2.2 设置配置

```bash
# 设置全局配置
zeta config --global user.name "Your Name"
zeta config --global user.email "your@email.com"

# 设置仓库级配置
zeta config core.accelerator direct

# 添加配置项（多值）
zeta config --add core.sparse "src/core"
```

### 2.3 删除配置

```bash
# 删除配置项
zeta config --unset core.accelerator

# 删除所有匹配的配置
zeta config --unset-all core.sparse
```

### 2.4 重命名配置

```bash
# 重命名配置节
zeta config --rename-section old.name new.name
```

## 三、配置文件格式

配置文件采用 TOML 格式：

```toml
# 用户信息
[user]
name = "Your Name"
email = "your@email.com"

# 核心配置
[core]
remote = "https://zeta.example.io/group/repo"
accelerator = "direct"
concurrenttransfers = 10

# 分片配置
[fragment]
threshold = "1GB"
size = "4GB"
enable_cdc = true

# HTTP 配置
[http]
sslVerify = true
```

## 四、核心配置项

### 4.1 用户信息

| 配置项 | 环境变量 | 说明 | 示例 |
|--------|----------|------|------|
| `user.name` | `ZETA_AUTHOR_NAME` | 作者名 | `"John Doe"` |
| | `ZETA_COMMITTER_NAME` | 提交者名 | `"John Doe"` |
| `user.email` | `ZETA_AUTHOR_EMAIL` | 作者邮箱 | `"john@example.com"` |
| | `ZETA_COMMITTER_EMAIL` | 提交者邮箱 | `"john@example.com"` |
| | `ZETA_AUTHOR_DATE` | 作者签名时间 | `"2024-01-01T00:00:00"` |
| | `ZETA_COMMITTER_DATE` | 提交时间 | `"2024-01-01T00:00:00"` |

### 4.2 存储库配置

| 配置项 | 环境变量 | 说明 | 默认值 |
|--------|----------|------|--------|
| `core.remote` | | 远程存储库地址 | - |
| `core.sparse` | | 稀疏检出目录列表 | `[]` |
| `core.sharingRoot` | `ZETA_CORE_SHARING_ROOT` | Blob 共享存储根目录 | - |
| `core.optimizeStrategy` | `ZETA_CORE_OPTIMIZE_STRATEGY` | 空间管理策略 | - |

### 4.3 传输配置

| 配置项 | 环境变量 | 说明 | 默认值 |
|--------|----------|------|--------|
| `core.accelerator` | `ZETA_CORE_ACCELERATOR` | 下载加速器 | - |
| `core.concurrenttransfers` | `ZETA_CORE_CONCURRENT_TRANSFERS` | 并发下载数（1-50） | - |
| | `ZETA_CORE_PROMISOR` | 按需下载标志 | `true` |

### 4.4 编辑器配置

| 配置项 | 环境变量 | 说明 | 备注 |
|--------|----------|------|------|
| `core.editor` | `ZETA_EDITOR` | 提交信息编辑器 | 兼容 `GIT_EDITOR`、`EDITOR` |

## 五、HTTP 配置

### 5.1 SSL 配置

| 配置项 | 环境变量 | 说明 | 默认值 |
|--------|----------|------|--------|
| `http.sslVerify` | `ZETA_SSL_NO_VERIFY` | SSL 验证 | `true` |

注意：`ZETA_SSL_NO_VERIFY=true` 与 `http.sslVerify=false` 效果相同。

### 5.2 HTTP 头配置

| 配置项 | 说明 |
|--------|------|
| `http.extraHeader` | 设置 HTTP 附加头 |

```bash
# 设置附加 HTTP 头
zeta config http.extraHeader "X-Custom-Header: value"

# 设置 Authorization 跳过权限预验证
zeta config http.extraHeader "Authorization: Bearer token"
```

## 六、传输层配置

| 配置项 | 环境变量 | 说明 | 默认值 |
|--------|----------|------|--------|
| `transport.maxEntries` | `ZETA_TRANSPORT_MAX_ENTRIES` | Batch 下载对象数量限制 | - |
| `transport.largeSize` | `ZETA_TRANSPORT_LARGE_SIZE` | 大文件大小阈值 | `5M` |
| `transport.externalProxy` | `ZETA_TRANSPORT_EXTERNAL_PROXY` | Direct 下载外部代理 | - |

## 七、Diff 和 Merge 配置

### 7.1 Diff 配置

| 配置项 | 说明 | 可选值 |
|--------|------|--------|
| `diff.algorithm` | Diff 算法 | `histogram`、`onp`、`myers`、`patience`、`minimal` |

```bash
# 设置 diff 算法
zeta config diff.algorithm histogram
```

### 7.2 Merge 配置

| 配置项 | 说明 | 可选值 |
|--------|------|--------|
| `merge.conflictStyle` | 冲突标记样式 | `merge`、`diff3`、`zdiff3` |

| 环境变量 | 说明 |
|----------|------|
| `ZETA_MERGE_TEXT_DRIVER` | 文本合并工具，可设置为 `git` 使用 git merge-file |

```bash
# 设置冲突样式
zeta config merge.conflictStyle diff3

# 使用 git 作为合并工具
export ZETA_MERGE_TEXT_DRIVER=git
```

## 八、终端配置

| 环境变量 | 说明 |
|----------|------|
| `ZETA_PAGER` / `PAGER` | 终端分页工具，默认搜索 `less` |
| `ZETA_TERMINAL_PROMPT` | 设为 `false` 禁用终端交互 |

```bash
# 禁用分页
export PAGER=""

# 禁用终端交互
export ZETA_TERMINAL_PROMPT=false
```

## 九、分片配置

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `fragment.threshold` | Size | `1GB` | 文件大小阈值，小于此值不分片 |
| `fragment.size` | Size | `1GB` | 目标分片大小（固定分片和 CDC 分片共用） |
| `fragment.enable_cdc` | Boolean | `false` | 启用 CDC 分片 |

### 9.1 Size 格式

支持以下单位（均为 1024 进制）：

- `K`/`KB` — 1024 字节
- `M`/`MB` — 1024² 字节
- `G`/`GB` — 1024³ 字节
- `T`/`TB` — 1024⁴ 字节

大小写不敏感，`1g`、`1G`、`1gb`、`1GB` 均等价。

```toml
[fragment]
threshold = "512m"
size = "1g"
enable_cdc = true
```

### 9.2 配置层级合并

Boolean 类型支持配置层级合并：

```go
// 高优先级配置覆盖低优先级配置
func (b *Boolean) Merge(other *Boolean) {
    if other.val != BOOLEAN_UNSET {
        b.val = other.val
    }
}
```

## 十、下载加速器配置

| 加速器 | 说明 | 适用场景 |
|--------|------|----------|
| `direct` | 直接从 OSS 签名 URL 下载 | AI 场景，高速内网 |
| `dragonfly` | 使用 Dragonfly P2P 加速 | 大规模分布式环境 |
| `aria2` | 使用 aria2c 多线程下载 | 个人开发环境 |

```bash
# 设置加速器
zeta config --global core.accelerator direct

# 设置 Dragonfly 路径
export ZETA_EXTENSION_DRAGONFLY_GET=/path/to/dfget

# 设置 aria2 路径
export ZETA_EXTENSION_ARIA2C=/path/to/aria2c
```

## 十一、完整配置示例

### 11.1 全局配置示例 (`~/.zeta.toml`)

```toml
[user]
name = "John Doe"
email = "john@example.com"

[core]
accelerator = "direct"
concurrenttransfers = 10
editor = "vim"

[http]
sslVerify = true

[diff]
algorithm = "histogram"

[merge]
conflictStyle = "diff3"

[fragment]
enable_cdc = true
threshold = "1GB"
size = "1GB"
```

### 11.2 仓库配置示例 (`.zeta/zeta.toml`)

```toml
[core]
remote = "https://zeta.example.io/group/repo"
sparse = ["src/core", "src/utils"]
compression-algo = "zstd"
```

## 十二、配置速查表

| 配置 | 环境变量 | 说明 |
|:-----|:---------|:-----|
| `core.sharingRoot` | `ZETA_CORE_SHARING_ROOT` | Blob 共享存储根目录 |
| `core.sparse` | | 稀疏检出目录配置 |
| `core.remote` | | 远程存储库地址 |
| `user.name` | `ZETA_AUTHOR_NAME` / `ZETA_COMMITTER_NAME` | 用户名 |
| `user.email` | `ZETA_AUTHOR_EMAIL` / `ZETA_COMMITTER_EMAIL` | 用户邮箱 |
| | `ZETA_AUTHOR_DATE` / `ZETA_COMMITTER_DATE` | 签名时间 |
| `core.accelerator` | `ZETA_CORE_ACCELERATOR` | 下载加速器 |
| `core.optimizeStrategy` | `ZETA_CORE_OPTIMIZE_STRATEGY` | 空间管理策略 |
| `core.concurrenttransfers` | `ZETA_CORE_CONCURRENT_TRANSFERS` | 并发下载数 |
| | `ZETA_CORE_PROMISOR` | 按需下载标志 |
| `core.editor` | `ZETA_EDITOR` / `GIT_EDITOR` / `EDITOR` | 编辑器 |
| | `ZETA_MERGE_TEXT_DRIVER` | 文本合并工具 |
| | `ZETA_SSL_NO_VERIFY` | 禁用 SSL 验证 |
| `http.sslVerify` | | SSL 验证（与上相反） |
| `http.extraHeader` | | HTTP 附加头 |
| `transport.maxEntries` | `ZETA_TRANSPORT_MAX_ENTRIES` | Batch 下载限制 |
| `transport.largeSize` | `ZETA_TRANSPORT_LARGE_SIZE` | 大文件阈值 |
| `transport.externalProxy` | `ZETA_TRANSPORT_EXTERNAL_PROXY` | 外部代理 |
| `diff.algorithm` | | Diff 算法 |
| `merge.conflictStyle` | | 冲突样式 |
| | `ZETA_PAGER` / `PAGER` | 分页工具 |
| | `ZETA_TERMINAL_PROMPT` | 终端交互 |

## 十三、相关文档

| 文档 | 说明 |
|------|------|
| [design.md](design.md) | 设计哲学 |
| [sparse-checkout.md](sparse-checkout.md) | 稀疏检出 |
| [cdc.md](cdc.md) | CDC 分片配置 |
## 十四、桌面端（Serow）

`Serow` 的**用户偏好**存于 TOML 配置文件（首次启动自动生成，含默认值与注释）：

| 平台 | 路径 |
|------|------|
| Linux | `$XDG_CONFIG_HOME/zeta/serow.toml`（缺省 `~/.config/…`） |
| macOS | `~/Library/Application Support/zeta/serow.toml` |
| Windows | `%AppData%\zeta\serow.toml` |

```toml
[appearance]
# "" = 系统字族；否则为已安装的字体族名。
ui_font = ""
code_font = ""
# UI 字号（pt）：Apple HIG 阶梯 10/11/12/13/15/17，默认 Body 13；
# 手改的非阶梯值吸附到最近一档（并列向上）。
ui_size = 13
# 代码字号（pt）：8–32 的自由数值，默认 11；不走 HIG 阶梯。
code_size = 11
# 编辑器右侧的代码缩略图；默认关闭。
minimap = false
# 100 = 设计尺寸；75..200、5% 一档，整体缩放窗口（文字/图标/几何）。
zoom = 100

[terminal]
# beam | block | underline — 终端光标形状，改动即时应用到已开 shell
#（设置面板与手改文件皆然）；程序内 DECSCUSR/OSC 50 仍可在运行时覆盖。
cursor = "beam"
# 光标闪烁（false 恒亮）。
blink = false
# 主题名 = internal/palette/themes/*.toml 的文件名茎（当前：default、
# catppuccin-latte、catppuccin-mocha、dracula、gruvbox-dark、nord、
# one-dark、one-light、rex-light、solarized-dark、solarized-light、
# tokyo-night）。未知词回落 default。
theme = "default"
# 8–32 — 终端字号（pt），像素随 Retina 缩放。
font_size = 11
# serow 浅色主题优化开关（WCAG 4.5:1 对比 pass、柔和选区洗色、
# truecolor 前景对比提升）；false 则逐字节使用主题原色。深色主题
# 两种取值结果相同。
light_opt = true
```

说明：

- 该文件是**偏好**（口味），与 `session.json`（状态：多仓 tab、选择、面板几何）分立；删掉配置文件即回到默认值。
- 未知光标词一律回落 `beam`，未知主题词一律回落 `default`；文件被手改出语法错误时应用照常启动，错误打进日志。
- `background` 与 `selection` 两槽额外收 `#rrggbbaa` 形（serow 的卡片填充 alpha（rex-light），选区 wash 的自带 alpha）；其余槽严格 `#rrggbb`。
- 设置面有两个入口（rail 齿轮 + 终端面板标题行齿轮），共用同一张表；字号改动即时重建 cell 度量并重排整个网格。
- 改动（设置面板或手改文件后重启）即时应用到已开的 shell：形状走 surface 的 `SetCursorShape`（DECSCUSR 覆盖面不变），主题落在视图实例 + runs 缓存清空重绘。

## [terminal] theme

The terminal surface's palette (anything unknown answers `default`; a change applies live to shells that are already running — the theme lands on each TermView instance and the runs cache re-derives every row). The presets are **embedded assets**: one TOML per theme in `internal/palette/themes/` (serow study §1's asset form — label + background/foreground/cursor/cursorAccent/selection + the 16 ansi slots, all required; a file missing any slot is dropped whole, never a half palette), loaded by the palette package via go:embed. The catalog (and this doc's names) ride the file stems; the loader applies the pane's own translucency (cursor 0.45, selection 0.35).
