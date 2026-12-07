# 代码结构

分层、模块归属与依赖规则。`make arch` 运行检查；改规则时同步修改本文与
`internal/crane/arch_test.go`。

## 1. 分层

```
L4  app         internal/crane
L3  view        internal/crane/ui/<domain>、views、chrome
L2  mechanism   internal/crane/term
L1  mechanism   internal/crane/{git,files,lsp,bubble,search,worktree,watch,sysmon}
L0  contract    internal/crane/{tokens,i18n,keymap}
```

依赖只能向下：L0 → L1 → L2 → L3 → L4。`internal/crane` 之外的 `internal/*`
不得 import `internal/crane`；`cmd/crane` 只 import 应用层。包白名单见
`arch_test.go` 的 `packageEdges`。

## 2. 应用层模块

每个生产文件恰好属于一个模块，归属清单在 `arch_test.go` 的 `appModules`。

| 模块 | 职责 |
|---|---|
| `shell` | 入口、窗口、启动形态、单实例、外链 |
| `state` | `App` / `workspaceTab` 状态、快照、会话 |
| `vcs` | 后端接线、status / diff / 历史 / stash 加载器、提交、分支、blame |
| `editor` | 文件 tab、保存、冲突、草稿、LSP、导航 |
| `files` | 工作树、文件操作、阅读器 / hex、文件历史 |
| `changes` | 改动列表、composer、diff、暂存、最近提交 |
| `lanes` | History / Graph / Stash 列表 |
| `terminal` | 面板、分屏、会话 tab、scrollback、persona |
| `settings` | 配置、设置窗、字体 / 主题 / 缩放 / 键位 |
| `doctor` | 体检、动作面、`--doctor --json` |
| `overlays` | Command Center、选择器、搜索、符号 |
| `chrome` | rail、tab、面包屑、卡背 |

视图包在 `internal/crane/ui/<domain>`，通过 `<domain>_wire.go` 接线；不持有
`*App`，只通过 `Chrome` / `Host` 取得主题、尺寸、数据与动词。

## 3. 规则

- 每个可变状态只有一个写入模块；跨模块只读快照。
- `ui.Element` / `ui.Painter` 只出现在视图层、`term` 绘制层与应用层。
- 生产文件 ≤ 800 行，测试文件 ≤ 1500 行；超限进棘轮，只减不增。
- 不使用 `*_alias.go`；`*_wire.go` 是唯一例外且必须登记。
- 文件按域命名，测试按行为命名；不为测试导出内部符号。

## 4. 改动定位

| 要改的东西 | 落点 |
|---|---|
| 用户行为 | 对应领域模块；跨命令动线进 `vcs` 或 `editor` |
| 新视图 | `viewKind` 末尾、`viewNames`、rail、列表列与主区 |
| 新设置项 | `internal/config` schema + 设置窗分区 |
| 新仓库动词 | `RepoBackend`、两套实现、双后端测试 |
| 新纯计算 | `internal/*`，随迁单测 |