# 架构

Crane 是一个单二进制、纯 Go 的原生桌面应用。窗口由 mygo 绘制，
仓库读写经过一套双实现的后端接口，UI 与机制代码分居
`internal/crane` 与更底层的 `internal/*`。

## 1. 进程与目录

```
cmd/crane/                 入口（package main）：只调用 crane.Main()
internal/crane/            UI 与应用协调（package crane）
internal/crane/tokens/     颜色主题与尺寸表（Theme/Metrics）
internal/crane/chrome/     共享 widget（行状态语法、图标、卡面、浮层）
internal/crane/views/      共享视图面（Changes、文件历史、diff、commit 卡）
internal/crane/files/      文件数据层（阅读器 doc、hex dump、变更合并）
internal/crane/bubble/     Doctor 气泡图的纯几何
internal/crane/git/        仓库后端（zeta/git 双实现、doctor 引擎）
internal/crane/lsp/        gopls 的 stdio JSON-RPC 客户端（symbols / definition / hover / diagnostics）
internal/crane/term/       PTY 传输与终端绘制机制（kitty 图形、overlay、链接命中）
internal/config/      用户配置的 TOML schema 与归一
internal/diff/        文本配对、行级 splice、对齐
internal/icons/       扩展名 → 图标槽
internal/keys/        mygo 键 → vt 键
internal/palette/     终端主题与调色板
internal/session/     会话 JSON schema 与边界
internal/sprite/      过程化单元格光栅（box/block/braille/powerline）
internal/tree/        文件树扁平化模型
modules/              终端引擎、git 原语、图形与上层 zeta 能力
```

依赖方向是单向的：`internal/*` 只依赖标准库、第三方与 `modules/*`，
不反向依赖 `internal/crane`；`cmd/crane` 只依赖 `internal/crane`。
`internal/crane` 的子包按 `tokens ← chrome ← views ← crane` 分层；
git/term/files/bubble 不依赖 UI 层。`internal/crane/git` 与
`internal/crane/term` 不持有应用状态；UI 元素（`ui.Element` /
`ui.Painter`）只存在于 `internal/crane` 与 `chrome`/`views`；更底层的
`internal` 暴露的是值、解析与纯计算。

## 2. 窗口模型

一个窗口对应一个仓库。布局固定为四块：

```
rail（图标栏）│ 列表列（副边栏）│ 工作区（文件 tab 条 + 编辑卡）
                                                    │
              终端面板（可折叠，底部）              │
              状态卡（底部 30px）                   │
```

- **rail**：Files / Changes / History / Stashes / Graph / Doctor 六个视图，
  只切换副边栏的面板，不换主区。
- **副边栏**：当前视图的列表与筛选；宽度可拖、随会话记忆。
- **工作区**：文件 tab 条 + 当前 tab 的内容。tab 有三种：
  `code`（编辑器/阅读器）、`diff`（一个文件的一侧或两侧）、`commit`
  （历史或 graph 的提交详情卡）。开已开的 tab 等于激活它。
- **终端面板**：默认关闭；打开后保活 shell，只恢复开关与高度。
- **状态卡**：分支选择器、变更计数、上游箭头、当前文档目录面包屑、
  行归属开关与终端开关。

仓库 tab 条已退役；多仓通过“最近仓库”切换表达。会话中的 tab 记录
仍按数组读取，只取第一条，以兼容旧文件。

## 3. 状态模型

`App` 是单实例，按域嵌入五组状态：

| 域 | 内容 |
|---|---|
| `terminalState` | 终端面板开关/高度/缩放、shell 实例与主题、通知 |
| `workspaceState` | 仓库 tab（至多一个）、各视图的选中与缓存、分支与同步 |
| `settingsState` | 配置、设置窗、字体/主题/缩放、profiles |
| `overlayState` | 确认框、分支/最近仓库/Command Center、各类临时开关 |
| `unsavedState` | 关窗/换仓的未保存门、保存全部与退出结果 |

跨域共享的部分（窗口、`uiServices`、错误横幅、剪贴板回调）留在
`App` 本体。`workspaceTab` 持有单个仓库的数据：后端实例、文件 tab 集、
树/阅读器/历史/文件历史/doctor 的缓存与 busy 位。

`workspaceTab` 把各领域数据收进嵌入的 seam，调用点仍用短字段名：
`filesState`（树、阅读器、文件 tab 条）、`repoState`（状态/diff/
history/stash/commit/同步）、`composerState`（草稿与 amend）、
`doctorState`、`fileHistoryState`、`commandCenterState`。seam 只分组
归属；`workspaceTab.mu` 仍是一把共享锁，因为一帧常同时读多个域。

所有会被多个 goroutine 触碰的字段由 `workspaceTab.mu` 或 `App.mu`
保护；UI 线程只读快照（`stagedSnapshot`、`diffSnapshot`、
`readerSnapshot` 等），不直接持有可变数据。

## 4. 后端抽象

`repoBackend` 是视图与仓库之间的唯一接口，有 zeta（进程内）与 git
（CLI）两套实现。视图只调用后端真实支持的动词；能力位
（`CanAmend`、`CanUndo`、`CanStashCreate`、`CanStashDrop`、
`CanDoctorAbort`）只决定按钮是否出现，不替代动词实现。

主要动词分组：

| 组 | 动词 |
|---|---|
| 仓库 | `Kind`、`Root`、`Branch`、`BranchList`、`BranchTips`、`UpstreamStatus` |
| 状态 | `Status`、`Stage`、`Unstage`、`StageLines`、`Discard`、`WriteFile`、`WriteFileChecked` |
| 读取 | `ReadBlob`、`ReadBlobAt`、`ReadRawAt`、`TreeDir`、`TreeHead` |
| 历史 | `Commits`、`FileCommits`、`CommitFiles`、`RefDecorations`、`BlameLine` |
| 写提交 | `CommitStaged`、`AmendLast`、`UndoLast` |
| stash | `Stashes`、`StashDiff`、`StashApply`、`StashDrop`、`StashCreate` |
| 分支 | `CheckoutBranch`、`CreateBranch` |
| 体检 | `Doctor`、`DoctorGC`、`DoctorIgnore`、`DoctorFetch`、`DoctorAbort` |

新增动词时同步四处：接口、zeta 实现、git 实现、双后端测试。
语义差异要写进实现注释与能力矩阵，不允许静默降级。

## 5. 数据流与线程

后端 IO 永远不在帧里跑。视图在需要数据时启动 loader goroutine，
loader 完成后在锁内比较“目标键”（aim key）再发布结果；目标已变则
丢弃。UI 帧只读快照。

```
UI 帧 ──aim──▶ loader goroutine ──backend verb──▶ 仓库
   ▲                                  │
   └──────── invalidate ◀── 发布快照 ──┘
```

- **busy 位**防止同一目标重复加载；**失败键**允许用户重开时重试。
- History/Graph、Files 树与 Changes 列表都用 `ui.List` 虚拟列表；
  History 200 条一页，滚到尾部续页；搜索按 message/author/hash 过滤，
  跳过数计的是匹配行，与未过滤的历史同序。
- `closed` 原子位让关闭中的 tab 的 loader 安静退出。
- `refreshAll` 在 HEAD 移动后统一清缓存并重跑状态/历史/stash/同步。
- 会话写入是防抖的；退出钩子同步落盘，避免丢草稿与 tab 状态。

## 6. 编辑器与 diff

阅读器、编辑器与 diff 都建立在 mygo 的 `editor` 之上：

- **阅读器**：`editor.View`，只读；语言由 `editor.LanguageFor(path)`
  决定，缺语言即纯文本。文本读取工作树优先，缺失时回退 HEAD/索引；
  `DiffBase` 让阅读器带出与基线的变更条。
- **编辑器**：code tab 持有各自的 `editor.State`；保存走 `Save` 动词，
  保存后刷新状态并把版本号记为已保存版本。脏点、关闭前确认、查找
  与跳行由编辑器状态驱动。
- **diff**：`editor.DiffView` 接收两侧文本（`ReadBlobAt` 的 pair），
  而不是解析 patch；支持统一/分屏。stash 的 patch 是唯一按 patch
  解析的例外。
- **行级暂存**：从 diff 的 del/ins 行范围生成 `StageLines` 调用；
  配对启发式（删除段与新增段按位置配对）是正确性的关键。

## 7. 配置与会话

- **配置** `crane.toml`：由 `internal/config` 持有 schema、
  默认值与 clamp；损坏文件只记录日志并回落默认值。设置窗的修改
  即时生效并写回。
- **会话** `session.json`：由 `internal/session` 持有 schema 与边界；
  保存仓库路径、视图、选中项、文件 tab（kind/path/顺序/激活索引）、
  草稿、终端开关与高度、侧栏宽度。未知值一律 clamp 回合法状态。
- 两者都只由 App 装配；UI 不直接解析 JSON/TOML。

## 8. 扩展点

- **新视图**：在 `viewKind` 末尾追加（保证旧会话序号不漂移），补
  `viewNames`、rail 槽、副边栏分支与主区兜底。
- **新设置页**：在设置导航追加分区，内容复用卡片/行控件。
- **新后端动词**：见 §4 的四处同步；不要在视图里拼命令。
- **新内部机制**：先判断是否纯计算；是则进 `internal/` 并随迁单测，
  否则留在 main 的领域文件。