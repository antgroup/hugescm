# 架构

面向修改 Serow 的贡献者。用户行为见 [功能](features.md)，模块规则见
[代码结构](modules.md)。

## 1. 单二进制与包结构

Serow 是纯 Go 单二进制，窗口与排版由 mygo 绘制，无 Web 运行时，不加载远程
资源。

```
cmd/serow/                 入口：解析命令行，调用 serow.Main()
internal/serow/            应用层：窗口、视图、状态、加载器、动作
internal/serow/ui/<domain> 视图包：diagnostics/editor/files/overlays/settings/terminal
internal/serow/views/      跨视图复用的面：changes/diff/doc/filehist/tabs
internal/serow/chrome/     跨视图 widget：行状态、图标、卡面、浮层
internal/serow/tokens/     颜色、尺寸、字体 token
internal/serow/i18n/       文案目录（英文键 + zh-CN）
internal/serow/keymap/     动作目录、chord 语法、覆盖解析
internal/serow/files/      阅读器文档、hex、变更合并
internal/serow/git/        zeta / git 双后端与 Diagnostics 引擎
internal/serow/term/       PTY 传输与终端绘制
internal/serow/tasks/      任务模型：tasks.json / providers / 变量展开 / shell 引用
internal/serow/worktree/   工作树索引与文件操作
internal/serow/{search,lsp,watch,sysmon,bubble}
internal/config/           serow.toml schema、默认值、归一
internal/session/          session.json schema 与边界
internal/{diff,icons,keys,palette,sprite,tree}/
modules/                   终端引擎、git 原语、图形与 zeta 能力
```

依赖只能向下：contract → mechanism → view → app。`internal/serow` 之外的
`internal/*` 不得 import `internal/serow`；`cmd/serow` 只 import 应用层。
完整白名单与规则见 [代码结构](modules.md)，`internal/serow/arch_test.go` 是
可执行门禁。

## 2. 窗口模型

一个窗口对应一个仓库。完整工作台：

```
rail（40）│ 列表列（240–360）│ 工作区（文件 tab 条 39 + 编辑卡）
                                    │
                              终端面板（可折叠）
                              状态卡（30）
```

- rail 切换 Files / Changes / History / Stashes / Graph / Diagnostics，只换列表列。
- 工作区的文件 tab 分 `code`（编辑或阅读）、`diff`、`preview`（Markdown
  预览）三种；打开已存在的 tab 等于激活。
- 终端面板保活 shell；会话保存开关、高度、pane 树、焦点与 scrollback。
- 状态卡承载分支、变更计数、上游、面包屑、blame 与终端开关。
- `--editor` / `--terminal` / `--diagnostics` 是同一二进制的另外三种窗口，跳过
  rail 与状态卡。整个进程单实例：后续命令行交给运行中的实例，在同一进程中
  按 `Host` + 每窗 `App` 开窗；`--new-window` 让工作台/诊断也开新窗口。
- `Host` 持进程共享状态：配置与外观、设置窗、键位、最近仓库、程序恢复、
  诊断 handler 与窗口注册表；每个 `App` 是窗口级上下文，持自己的仓库/
  workspaceTab、文件 tab、终端树、overlay、快捷键路由、`ui.View` 与
  `mainWin`。`Host.refreshSettingWindows` 把共享设置变化广播到所有窗口并
  刷新运行中的终端与设置页；LSP Manager 按 `(root, command)` 各保一个 server。
- 第二个完整工作台窗口是临时会话窗口：不恢复/写入 `session.json`、草稿与
  终端 history，不参与程序 resume，窗口几何按仓库哈希独立存 mygo window
  state；首个完整工作台（即使由其他形态先行启动）持有会话。设置窗是进程内
  单例并绑到打开它的窗口，该窗口关闭时一并关闭。
- 任务默认在工作台底部终端面板分出一个临时任务 pane（`termPane.task`），
  面板满或非完整工作台时回退到共享 Host 上的临时任务终端窗口
  （`bootPlan.task` 把任务 spec 放进首个 pane）。pane 退出后保留输出
  （`term.View.KeepOutput`）；任务 pane 不写入会话与 terminal-history；
  任务注册表挂在 `Host`。

## 3. 状态

`App` 按域嵌入：`terminalState`、`workspaceState`、`taskState`、`settingsState`、
`overlayState`、`unsavedState`、`fileOpsState`、`keymapState`。窗口、
`uiServices`、错误横幅与剪贴板回调留在 `App` 本体。

`workspaceTab` 持有一个仓库的数据，按域嵌入 seam：`filesState`、
`changesState`、`repoState`、`composerState`、`diagnosticsTabState`、
`fileHistoryState`、`laneState`、`blameState`。seam 只分组归属；
`workspaceTab.mu` 仍是共享锁，因为一帧常同时读多个域。

跨 goroutine 字段由 `App.mu` 或 `workspaceTab.mu` 保护；UI 线程只读快照
（`stagedSnapshot`、`diffSnapshot`、`readerSnapshot` 等）。

## 4. 仓库后端

`git.RepoBackend` 是视图与仓库之间的唯一接口，有 zeta（进程内）与 git
（CLI）两套实现。视图只调用后端真实支持的动词；能力位只决定按钮是否出现。

| 组 | 主要动词 |
|---|---|
| 仓库 | `Kind`、`Root`、`Branch`、`BranchList`、`BranchTips`、`UpstreamStatus` |
| 状态 | `Status`、`Stage`、`Unstage`、`StageLines`、`RevertLines`、`Discard`、`WriteFileChecked` |
| 读取 | `ReadBlob`、`ReadBlobAt`、`ReadRawAt`、`TreeDir`、`TreeHead` |
| 历史 | `Commits`、`FileCommits`、`CommitFiles`、`CompareFiles`、`MergeBase`、`RefDecorations`、`BlameLine` |
| 提交 | `CommitStaged`、`AmendLast`、`UndoLast` |
| stash | `Stashes`、`StashDiff`、`StashApply`、`StashDrop`、`StashCreate` |
| 分支 | `CheckoutBranch`、`CreateBranch`、`CreateBranchAt`、`CheckoutRef` |
| 仓库诊断 | `Diagnostics`、`DiagnosticGC`、`DiagnosticIgnore`、`DiagnosticFetch`、`DiagnosticAbort` |

新增动词同步接口、两套实现与双后端测试。语义差异写进注释与能力矩阵，不静默
降级。watcher 的增量刷新还要求可选的 `StatusPaths`（按根相对路径裁剪状态）；
未实现的后端回退全量 `Status`。打开仓库时同时探测两种后端，嵌套根取更深者，
同目录 zeta 优先。

## 5. 数据流

后端 IO 不在帧里跑。视图启动 loader goroutine，完成后在锁内比较目标键
（aim key）再发布结果；目标已变则丢弃。

```
UI 帧 ──aim──▶ loader ──backend verb──▶ 仓库
   ▲                        │
   └──── invalidate ◀── 快照 ┘
```

- busy 位防重复加载；失败键允许重开时重试；`closed` 位让关闭中的 tab 退出。
- History / Graph、Files 树、Changes 列表使用 `ui.List` 虚拟列表；History
  分页续载。
- HEAD 移动后 `refreshAll` 清缓存并重跑状态、历史、stash 与同步。
- 会话写入防抖，退出钩子同步落盘。

## 6. 编辑器与 diff

- **阅读器**：`editor.View`，工作树优先，缺失时回退 HEAD 或索引；
  `DiffBase` 带出基线变更条。
- **编辑器**：code tab 各持 `editor.State`；保存后刷新状态并记下已保存版本。
- **diff**：`editor.DiffView` 接收两侧文本，不解析 patch；stash 是唯一按
  patch 解析的例外。
- **行级暂存**：由 diff 的删除 / 新增行范围生成 `StageLines`；删除段与新增
  段按位置配对。

## 7. 配置与会话

- `serow.toml` 由 `internal/config` 持有 schema、默认值与 clamp；损坏时回落
  默认值。写回只改设置拥有的键，保留注释与未知键，值经 TOML 编码器序列化。
- `session.json` 由 `internal/session` 持有 schema 与边界，未知值 clamp 回
  合法状态；细节见 [会话恢复](session.md)。
- 两者只由应用层装配，视图不直接解析 JSON / TOML。

## 8. 扩展点

- 新视图：`viewKind` 末尾追加，补 `viewNames`、rail、列表列与主区。
- 新设置页：设置导航追加分区，复用卡片与行控件。
- 新后端动词：同步接口、两套实现与测试。
- 新机制：纯计算进 `internal/` 并随迁单测，否则留在应用层领域文件。
- 新视图包：在 `packageEdges` 与 `appModules` 登记。