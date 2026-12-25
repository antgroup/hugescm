# 功能

各工作面的用户可见行为与边界。实现见 [架构](architecture.md)，视觉规则见
[界面](ui.md)。

## 1. 启动与工作区

- 打开命令行路径；省略路径时恢复上次会话的仓库（无会话则进入欢迎页），
  不把当前目录隐式当作仓库（`serow .` 显式打开当前目录）。无仓库时欢迎页：
  `Open repository…` 目录选择器、`Initialize repository…` 与 `Clone
  repository…`，以及最近仓库列表。四种窗口形态见
  [README](README.md#启动形态)。非终端启动（Finder / Dock）解析登录 shell
  环境变量；macOS 的 `open-file`（拖入目录或文件）与无窗口 Dock 激活会打开
  或补齐窗口。
- 仓库菜单（状态栏仓库名）页脚同样提供 Choose directory… / Initialize
  repository… / Clone repository…。Initialize 对话框选择文件夹与仓库类型
  （Git / zeta，按能力位显示），空目录进入 `unborn HEAD`；Clone 对话框输入
  URL、目标文件夹与仓库类型（Git / zeta），目标非空或远端错误内联提示，
  成功后打开新仓库；zeta 克隆走进程内 `zeta.New`，文件与远端配置落盘。字段
  为空或路径已有仓库时内联报错。打开子目录路径仍按最近根模型打开其所在仓库，
  最近仓库记仓库根。
- 一窗一仓：打开另一个仓库会替换当前仓库，最近仓库保留入口；同进程可开多个
  窗口（每窗一仓）：终端菜单开终端窗口、Diagnostics 面板开诊断窗口、文件
  tab 右键开编辑器窗口、仓库菜单或 `Ctrl/Cmd+Shift+N` 开工作台窗口。
- 多窗口共享进程级配置、外观、键位、设置窗与按仓库的 LSP server；首窗持有
  会话，后续工作台窗口不读写主窗口 session/草稿/终端 history。设置窗绑定到
  打开它的窗口，关闭该窗口时一并关闭。CLI 后续启动交给运行中实例：带路径的
  `serow <仓库>` 默认新开工作台窗口（`--reuse-window` 交给已有窗口切仓库）；
  `--new-window` 强制新窗，`serow <文件>` / `--terminal` 始终新窗；无路径的
  重复启动只聚焦已有工作台。
- 关闭窗口或换仓前，有未保存缓冲区时询问 Save / Discard / Cancel。
- 会话恢复仓库、视图、选中项、文件 tab、提交草稿、终端布局、列表滚动与
  侧栏宽度。详见 [会话恢复](session.md)。
- 后端为 zeta（进程内）或 git（CLI）；不支持的能力不显示假按钮。

## 2. Files

### 2.1 文件树

- 浏览工作树，目录惰性展开；sparse-checkout 排除的路径弱化显示，仍可打开。
- 点击文件打开或激活 tab，点击目录只展开；图标按扩展名归槽。
- 文件操作：右键新建文件 / 文件夹；`F2` 重命名；菜单 Duplicate / Move…；
  `Ctrl/Cmd+C/X/V` 剪切、复制、粘贴；`Ctrl/Cmd+Backspace` 删除。
- 多选：`Ctrl/Cmd` 切换单行并打开/激活该文件（VS Code 的开法），`Shift`
  扩展，`Ctrl/Cmd+A` 全选；右键菜单对整组生效，重命名 / 移动 / 复制只对
  单行出现。选中目录覆盖其子项。
- 删除必须确认；支持回收站的平台优先移入回收站，否则明确提示永久删除。
  操作在后台执行，失败如实上报。
- 有未保存 buffer 的路径阻止重命名 / 移动 / 复制 / 删除。
- 操作后 tab、选择与滚动跟随新路径；被删除文件的 tab 关闭。
- 右键还提供复制路径 / 相对路径、在文件管理器中显示、在终端打开、`Add to
  .gitignore`；有改动的文件提供 Open Changes。Add to .gitignore 对单路径追加
  根 `.gitignore` 规则（目录带尾 `/`，已存在同规则不重复），写入后刷新状态与
  文件树。

### 2.2 阅读器

- 文本读取工作树优先，缺失时回退 HEAD 或索引；带有与基线的变更条。
- 语法高亮由编辑器语言识别驱动；未知扩展名按纯文本。
- Files 阅读器可直接编辑，离开文件前自动写回工作树（写失败走错误横幅）；
  这是它与需显式保存的 code tab 的主要区别。
- 行号、选区、复制行、查找与跳行由编辑器提供。
- Blame：状态卡的 Blame 开关打开后，整份文件按终端 `git blame` 的样式在
  行首左列逐行显示短 hash、作者与日期（固定列宽，代码整体对齐右移）；
  未提交行显示 `0000000 · Uncommitted`。编辑后重新映射，未改行保留归属。
  开关随 tab 保存，在不可标注的面（如预览、diff）仍可关闭。大文件
  （> 2 MB）、媒体、二进制、截断内容与 Markdown 预览不显示。
- 文本上限 10 MB，超限只给横幅；二进制不按文本渲染。
- Markdown 打开时只建源码 tab；tab 行尾的 Preview 开关按需打开预览，
  `Ctrl/Cmd+Shift+V` 等价。预览读源码 buffer，源码关闭后回退阅读器文档。
  外链仅 http/https/mailto 交给系统，`file://` 与自定义协议不打开；站内相对
  链接在阅读器内跳转。
- 文件历史入口在状态卡文档区（时钟图标）：提交列表 → 详情卡 → 该文件的窄
  diff。首屏 200 条，跟随 rename，边界同 `git log --follow`。

### 2.3 媒体

- 非图片二进制走 hex：16 字节 / 行，8 + 8 分组，offset / hex / ASCII 三栏，
  五类着色；上限 10 MB，超限显示前 10 MB 并注明截断。
- 栅格图片（png / jpeg / gif / webp / bmp / tiff）只缩不放、居中预览；上限
  5 MiB 与 32 Mi 像素，超限或解码失败回退 hex 并注明原因。
- SVG 按文本打开；diff 面保持二进制横幅。

## 3. 编辑器与 LSP

### 3.1 编辑器

- 文件 tab 分 `code`、`diff`、`preview` 三种。
- 独立编辑器形态无 rail 与状态栏，顶部是文件 chip 条；关闭最后一个 tab 即
  关窗。Markdown tab 行尾有 Preview 开关。
- 不带文件启动时开未命名缓冲区，首次保存询问路径。
- 仓库内文件与工作台 code tab 同能力（LSP / diff / blame / 基线）；仓库外
  文件为简单编辑器，没有 LSP / diff / blame。
- 工作树文件可编辑，修订内容只读；保存写回工作树并刷新状态。
- 未保存修改显示脏点，关闭脏 tab 前必须确认；保存期间继续键入的内容不会被
  算作已写盘。
- 保存校验磁盘基线。外部改动时弹出 File changed on disk
  （Cancel / Reload from disk / Overwrite），只有 Overwrite 才写回。
- 窗口重新获得焦点时：干净 buffer 自动重载；脏 buffer 弹冲突框；文件被删除
  时提示，下次保存按新文件处理。
- 崩溃恢复：脏 code tab 与 Files 阅读器 buffer 随会话保存为 draft（单个
  2 MiB、整份 8 MiB），重启后以脏 tab 恢复并保留基线。保存或 Discard 清掉。
- 编辑器自带查找与跳行；括号按嵌套深度着色，折叠标记常显，滚动时当前作用域
  标题吸顶（hex 转储不吸顶）；Appearance 的 Code 卡可开启 Minimap，在编辑器
  右侧显示语法着色缩略图（点击 / 拖动跳转）；`appearance.minimap` 默认关。

### 3.2 LSP（Go）

以下能力由本机 `gopls` 提供；缺失时相关入口提示安装。

| 能力 | 快捷键 | 行为 |
|---|---|---|
| Go to Symbol | `Ctrl/Cmd+Shift+O` | 当前 Go 文件符号，模糊过滤；未保存改动参与解析；> 512 KiB 或超时如实提示 |
| Workspace Symbol | `Ctrl/Cmd+T` | 全仓符号，显示文件与种类；空查询只提示输入 |
| Go to Definition | `F12` / `Ctrl/Cmd+点击` | 唯一目标直接打开，多目标浮层选择；仓库外目标以只读 external tab 打开 |
| Find References | `Shift+F12` | 结果浮层，选择后打开并定位 |
| Hover | 悬停 / `Cmd+K Cmd+I` | 类型、签名与文档；Markdown 渲染，plaintext 原样 |
| Format Document | `Shift+Alt+F` | 合成一次可撤销的整份替换，保留光标；未保存改动参与 |
| Completion | 输入 / `Ctrl+Space` | 标签、类型、图标、文档与 snippet；过期结果丢弃；不列自动 import 条目 |
| Signature help | 输入 `(` / `,` | 调用参数浮层锚在 caret 下，当前参数用强调色；`Esc`、移出该行、点击或 `)` 关闭 |
| Code actions | `Ctrl/Cmd+.` | 服务端 quick fix / refactor 菜单锚在 caret 下，可过滤；只应用只改当前文件的编辑，多文件、命令与资源操作不列出 |
| Rename | `F2` | 提示新名称，应用服务端 WorkspaceEdit；只写仓库内文件，脏目标拒绝，打开且干净的编辑器跟随新文本 |
| Diagnostics | 自动 | 编辑后增量同步，下划线 / 滚动条与状态栏计数；只统计错误与警告 |
| Semantic tokens | 自动 | 服务端语义 token 覆盖词法着色（类型 / 函数 / 变量等）；未知类型保留词法配色 |

文件超过 512 KiB 时 LSP 请求被拒绝并提示。编辑器 split 未实现。

## 4. 搜索与替换

- `Ctrl/Cmd+Shift+F` 打开搜索浮层；终端 pane 持键时同一组合键查找终端
  scrollback。查询变化取消上一轮扫描。
- 后端是 ripgrep，未安装时提示。
- 开关：`Aa` 区分大小写（关闭时 smart case）、`Alt+W` 整词、`Alt+R` 正则
  （RE2，非法时就地报错）。
- include / exclude 为逗号分隔的 ripgrep glob；花括号与字符类里的逗号不
  拆分；查询历史 20 条。
- 结果按 `文件:行` 列出并高亮，显示上限 200 行，封顶时标注；点击打开并定位。
- 替换先按同一规则重新计数并确认，规则在计数时冻结；确认后一次写盘。只搜
  磁盘文本，目标有未保存修改时拒绝并点名文件。
- 单条结果可单独替换；> 8 MiB 的文件只搜不写；替换上限 5000 条。
- 替换失败给出路径与错误；已写文件保留，剩余文件不再继续。

## 5. Changes 与提交

- 列表按目录分组；勾选即暂存，取消即撤出。计数与提交按钮同源，全选在列表头。
- 过滤是路径子串，只影响显示，不改变勾选语义。
- 点击行打开 diff，展示侧由该行是否已暂存决定。
- Discard 必须确认且不可撤销；已暂存行同时回退索引与工作树；已暂存的新文件
  连工作树一起删除；git 的暂存 rename 回退新旧两个路径。
- 未跟踪行右键提供 `Add to .gitignore`，多选时提供
  `Add N files to .gitignore` 对选中的未跟踪行逐条追加规则（已跟踪行不显示）；
  写入后刷新 Changes 列表与 Files 树。
- 行级暂存：在 diff 中选中行范围写入索引，删除段与新增段按位置配对。
- 提交只提交已暂存集合；集合为空时禁用；失败保留草稿与勾选态。
- 提交框上方提供 `Options` 菜单：`Allow empty commit`、`Sign commit (-S)`、
  `Skip hooks (--no-verify)`（Sign / Skip hooks 仅 git 后端显示）；已启用项以
  摘要显示在框上方。Allow empty 为一次性，提交后复位；清树时列表头提供
  `Commit options` 入口打开同一菜单，启用 Allow empty 后 composer 出现并可
  提交空提交；普通提交默认运行 git hooks。提交与 amend 在非交互环境运行
  （不弹终端提示、不拉起编辑器），并带超时保护：超时报错点名 hook 或签名可能
  在等待输入，不会卡住 composer。
- 仓库配置了 `commit.template` 时，打开仓库后模板文本预填为空草稿（相对路径
  相对仓库根，支持 `~`；zeta 无模板）。
- Amend 回填上次信息并替换 HEAD；HEAD 已变化时拒绝。
- Undo 软回退上次提交，改动回到工作区并保持已暂存；首次提交不提供。
- 提交草稿随会话保存。

## 6. Diff

- 每个 diff 面拿两侧文本渲染，不解析 patch；stash 是例外。
- 双行号、hunk、增删计数与行底色；统一 / 分屏切换。
- 头部提供 Stage / Unstage，切换后重新取 diff。
- 比较侧三态：Worktree（索引 → 工作树）、Staged（HEAD → 索引）、All
  （HEAD → 工作树）。tab 默认跟随行的暂存态，头部选择器可固定；All 不提供
  行级暂存。
- 头部 `Diff options` 菜单（窄窗隐藏）：`Ignore whitespace` 按忽略 ASCII 空白
  重新比较；`Expand unchanged` / `Collapse unchanged` 展开或折叠全部未变行。
- 冲突文件以 diff 打开时（Files 的 Open Changes 或分组 diff），`<<<<<<<`
  冲突块在两侧按 warning 色标旗，与普通新增行区分；解决入口仍是合并编辑器。
- 工作树侧单文件 diff 可点击或 Shift 选择行号范围：头部 `Discard selected
  lines…` 未选中时禁用，确认后只回退选中行的改动并刷新 diff（确认框写明不可
  撤销）；旧侧（索引）行也可选，恢复被删或旧内容。仅 Worktree 比较面提供；
  Staged / All、分组 review、提交 / 比较 diff 不提供（staged 先 Unstage）。
  打开的干净 code tab 与 Files 阅读器 buffer 随写回刷新基线；脏 buffer 拒绝
  并提示先保存或关闭。
- 变更概览由 DiffView 自带垂直滚动条的变更标记承担（新增 / 删除 / 修改
  分色）；点击或拖动轨道导航，查找 / 跳行条与之共用同一 diff 表面。
- 大文件走虚拟列表；超限与二进制显示横幅。

## 7. History、Graph 与 Stashes

- History：subject、相对时间、短 hash 与 ref chips；首屏 200 条，滚动续页。
- 详情卡显示作者、时间、完整 message 与文件 stat；点文件行打开窄 diff。
- 搜索按 message、author 与 hash 前缀，History 与 Graph 共用。
- Graph：按提交序分泳道，父边贝塞尔连接，merge-back 不越线；行语义同
  History；分支走 lane / accent，tag 走 meta，HEAD tip 用小型大写标注。
- Stashes：显示序号、来源分支与 message，进视图自动选首条；Apply / Pop /
  Drop，Drop 必须确认；可从 Changes 头部 stash 菜单创建（后端支持时）：默认
  `Stash all changes (including untracked)`，Git 与 zeta 均另有 `Stash staged
  changes only`、`Stash with message…`（空消息内联报错）与 `Drop all stashes…`
  （确认）；Stashes 头部在有 stash 时也提供 `Drop all stashes`。zeta 的仅暂存
  路径要求相关路径没有额外工作树改动（否则拒绝），带消息的 stash 记录为
  `On <branch>: <message>`，恢复时重新暂存并清理新增文件。
- 以上空态只显示事实，不放假按钮。

### 7.1 远端与引用

- 状态卡的 sync 入口提供 Fetch / Pull / Sync / Push（无 upstream 时文案为
  `Publish Branch`）；运行中显示 spinner 与取消，同一仓库同时只跑一个远端动作。
- Fetch 更新远端跟踪引用：git 取全部 remote 并 prune；zeta 按单远端语义只取
  当前分支。Pull 跟随仓库策略（git 的 `pull.rebase` / `pull.ff`；zeta 原生为
  can-ff 快进、分叉时 merge）；分叉不自动改写历史。工作树有改动时先询问
  「暂存并拉取」/「暂存并同步」，stash 保留给用户。Sync 先 Pull 再 Push；
  Pull 冲突时停住，不执行 Push，直接进入冲突解决流程（见 §7.2）。
- 冲突时 Pull 停止，工作树保留冲突标记，客户端直接进入解决流程（见 §7.2）。
- 分支选择器列出本地分支、远端分支与 tag：远端行检出为跟踪分支；分支行右键
  可重命名/删除、`Copy branch name`、`Set Upstream…`（子菜单选远端跟踪分支；
  `CanSetUpstream` 为 false 的 zeta 不显示）、分支与 tag 行右键还可比较；tag
  行右键另有 `Copy tag name`，tag 只在 HEAD 新建轻量 tag，删除必须确认。
- Push 当前分支；无 upstream 时菜单显示 `Publish Branch`，发布到 origin
  （或首个 remote）并建立跟踪，成功 toast `Branch published`（zeta Push 同时
  写 origin tracking ref）。`Push tags` 把所有本地 tag 推到当前分支跟踪的远端
  （否则 origin / 首个 remote）；被拒时提示 push rejected。force push 与远端
  删除只在终端做。后端另提供单 remote 的 `FetchRemote` 与显式 remote/branch
  的 `PushToRemote` / `PullFromRemote`（zeta 仅支持单 origin 与当前分支，其余
  如实拒绝）。
- sync 菜单的 `Manage remotes…` 在支持远端管理的后端显示（git 与 zeta）：列出
  名称与 URL，行内提供 Fetch（单 remote fetch + prune）与 Edit URL（行内输入框
  预填原 URL，Save / Cancel；空 URL 内联报错，成功后更新 remote URL 并刷新
  列表）；名称 + URL 内联校验添加（空值与重名报错留在框内），移除前确认并
  提示远端跟踪分支与跟踪配置一并移除。git 读改写 git remote 配置；zeta 单
  remote 模型仅允许 origin（空仓库或已有 origin 时可添加 / 编辑，移除清
  `core.remote` 与 origin tracking refs，其他名称如实拒绝）。添加 / 移除后
  远端分支列表与 tracking 读数刷新。

### 7.2 冲突解决

- Merge / Rebase / Cherry-pick / Revert 进行中时，侧栏顶部常驻状态卡：操作名、
  未解决数量，以及 Review / Continue / Abort；Continue 在全部解决且无未保存
  编辑前禁用，Abort 必须确认。
- 冲突文件打开为 Merge Editor：上方 INCOMING / CURRENT 两个只读侧栏，冲突行
  按侧着色并随焦点加强；下方 RESULT 是工作树的可编辑结果，标记行保留但用中性
  底纹成组。工具条对焦点冲突提供 Accept current / Accept incoming / Accept
  both，上一处 / 下一处与结果头部的冲突编号可直接定位；两侧栏头各有 Accept。
- RESULT 上方的冲突编号即焦点，Accept 作用于它；Reset result 以可撤销编辑恢复
  打开时的标记文本。Complete merge 写入当前缓冲区并暂存该文件，仍有标记块时
  禁用；二进制或删除/修改类冲突没有标记块，Accept 落到整文件。
- diff3 风格（`merge.conflictStyle=diff3`）的基线块在 RESULT 中以中性底纹显示，
  不作为接受目标。
- Continue 提交当前操作（合并提交使用默认消息）；Abort 回滚工作树与索引，
  并重载所有本会话解决过的打开文件。
- 冲突未解决时 commit 与批量暂存被禁用，避免把标记文本静默提交。
- Continue/Abort 依赖后端状态：git 覆盖 merge/rebase/cherry-pick/revert；zeta
  覆盖 merge/rebase，以及记录了命令的新 replay 元数据。旧 replay 元数据只能
  中止，继续操作留给终端。

### 7.3 引用对比

- History / Graph 提交行、分支选择器中的分支行与 tag 行右键提供
  `Compare with…`（选另一本地 / 远端分支、tag 或最近提交作 base）与
  `Compare with Working Tree`；分支与 tag 行另有 `Compare with merge base`
  （`merge-base(HEAD, 行)` 作 base），无共同祖先时给出提示。
- 比较打开独立 tab，标签与头部显示 `base ← head`（如 `main ← feature`）；
  工作树一侧显示 `Working Tree`，merge-base 一侧显示 `Merge base <短 hash>`。
- 列表逐文件给出状态字母（A/M/D/R）、rename 旧路径与增删行数；点行进入只读
  diff（统一 / 分屏、变更概览、hunk 导航、忽略空白、展开 / 折叠未变行），头部
  有返回比较、文件位置与上一 / 下一文件。
- 后端为 git 与 zeta 均实现；工作树对比按 `git diff <rev>` 语义不列 untracked
  文件（已暂存的新增仍在索引里，保留）。比较 tab 随会话恢复两侧引用、标签与
  选中文件。


### 7.4 提交上的引用动作

- History 与 Graph 的提交行右键菜单提供 `Checkout commit`、`Create branch
  here…`、`Create tag here…`、`Copy commit hash` 与 `Copy commit message`
  （完整 subject 与 body）。
- `Create branch here…` / `Create tag here…` 打开命名对话框（Enter 提交，空
  名内联报错，后端命名或重名错误走错误横幅），引用基于该提交写入；branch
  对话框带 `Switch to the new branch` 复选（默认不切，不移动工作树）；勾选后
  若工作树脏先走 stash 确认，确认后 stash → 建 branch → 检出，取消不创建。
  tag 默认为轻量标签；勾选 `Annotated tag` 后出现消息字段，消息为空就地报
  `Enter a tag message.`，非空则以附注标签写入并带该消息。
- `Checkout commit` 检出为 detached HEAD（状态卡的 `detached <短 hash>`）；
  工作树脏时走同一 stash 确认（标题 `Checkout commit`），取消保持原状。

### 7.5 发起合并与回滚

- 分支选择器非当前分支行右键提供 `Merge into Current Branch` /
  `Rebase Current Branch onto This`；History / Graph 提交行右键提供
  `Cherry-pick commit` / `Revert commit`。
- 进行中已有 merge / rebase / cherry-pick / revert 时拒绝并提示先完成当前
  操作；detached HEAD 或 unborn 分支提示先检出分支；存在未保存的冲突编辑时
  提示先保存或关闭。工作树脏时确认 `Stash and <op>`（取消保持原状），确认后
  先 stash（`auto-stash before <op>`）再执行，stash 保留供恢复。
- 成功刷新状态 / 历史 / 引用 / 分支并 toast `<op> completed`；冲突停住并
  toast `<op> stopped with conflicts`，直接进入 §7.2 的冲突解决流程，Continue
  不弹交互式 message 编辑器（merge 使用默认消息）。
- 双后端均支持四操作：git 走 `merge --no-edit` / `rebase` / `cherry-pick` /
  `revert --no-edit`，非空闲状态与冲突统一归类为冲突 / 进行中错误；zeta 走
  进程内 `Worktree.Merge/Rebase/CherryPick/Revert`（修复了 replay 更新基线
  使用 picking commit 作为旧引用的缺陷）。

## 8. Diagnostics

- rail 的 Diagnostics 视图，只读检查，动作面在报告之后确认。
- HugeSCM 六项：大文件、`.zeta` 膨胀、进行中残留、untracked 聚集目录、提交
  身份、远端。git 多一项 LFS 配置诊断。
- 每项给出 ok / warn / info、事实、证据与建议；单项失败不拖垮报告。
- 进入视图按需跑一次，可手动重新诊断。
- `serow --diagnostics` 开独立窗口（bubble map + Checks 面板；顶部标题栏
  显示「仓库诊断」与仓库路径，窗口标题同样带路径），默认 fire-and-forget，
  重复调用聚焦已运行实例。`--diagnostics --json` 输出 `checks[].status` 与
  `findings[].severity`，也是无图形环境的兜底。
- 动作按发现类型出现：GC（zeta）、追加 `.gitignore`、`fetch --all --prune`
  （git）、中止残留（git，能力位为真时）。

## 9. 终端

- 内嵌 pty，默认关闭；打开后保活 shell，关闭面板不杀进程。
- 终端按仓库隔离：切换仓库时旧 shell 保活并隐藏，切回时恢复；新仓库的
  pane 在其仓库根起 shell。布局与 scrollback 随会话按仓库保存，重启后恢复。
- 独立终端形态：全幅窗口加 session tab 条；`+` / `Ctrl/Cmd+Shift+T` 新建，
  右邻 chevron 打开终端菜单，`Ctrl+Tab` 切换，`×` 或中键点击标签关闭，拖动标签
  重排（顺序随会话保存），双击标签重命名（Enter / 失焦提交，Esc 取消；清空恢复
  自动名；自定义名覆盖 OSC 0/2 标题并随会话保存），最后一个关闭即关窗。
- 终端菜单：工作台面板头部的 `+` 与终端形态 tab 条 chevron 共用同一菜单——
  新建终端标签 / 按 profile 新建、新建终端窗口、向右 / 向下分屏、按 profile
  分屏、选择默认 profile（写入 `default_profile`）、任务入口与跳转终端设置。
  新建终端窗口在同一进程内开新终端窗口，在当前目录启动，可带当前默认 profile。
- Profile 自动发现：配置无 `[[terminal.profiles]]` 时探测本机 shell（Unix
  zsh / bash / fish / sh，Windows pwsh / powershell / cmd、Git Bash、WSL）；
  保存设置后才写盘。`--profile`、`--shell`、`--cwd` 可覆盖。每个 profile 可配
  `icon`（persona 图形名）与 `color`（`#rgb/#rrggbb`，用于 tab tile 与 pane 头
  图标；前台程序仍保留自己的 persona）；profile 编辑器与列表同步两者。
- 分屏最多 4 个 pane：头部 ghost 钮、终端菜单或 `Ctrl/Cmd+Shift+D/E` 分割，
  `Ctrl/Cmd+Alt+方向键` 移焦点，`Ctrl/Cmd+Shift+W` 关闭焦点 pane；新 pane 的
  起始目录由 `split_cwd` 决定（默认继承当前目录，`initial` 取 shell 启动目录，
  `repo` 取仓库根）；分隔条
  可拖，每侧至少 96 DIP。分屏内每个 pane 头带放大钮（或
  `Ctrl/Cmd+Shift+Enter`，或双击 pane 头空白处），把该 pane 铺满分屏区再还原；
  放大态下分屏钮退役，再分屏即退出放大。
- 终端呼吸线：每个 pane 纸内底部留 8px 终端底色呼吸线（网格不贴底）；
  终端形态的分屏外沿左右 / 底 8px、`--terminal` 顶部借 session strip 余量
  对齐同一视觉呼吸，pane 间缝 8px；非最大化浮卡内左右留 8px、底部留
  8 + 8px（浮动内边距 + 纸内呼吸线），最大化浮卡只留纸内 8px。
- 终端形态（`--terminal` 与工作台底部终端面板）支持浮动窗格（float pane）：
  pane 头的浮动钮或 `Cmd+Ctrl+Enter`（macOS ⌃⌘↩，PC `Ctrl+Enter`）把焦点
  pane 抬成居中浮卡，原 tiled 区自动重排；每次浮动生成独立浮卡（多卡按创建
  顺序错开 24px 叠放，聚焦或点击的卡片置顶），至少保留一个 docked pane；单
  pane 时没有浮动钮、快捷键也不生效；浮卡可拖头部移动、拖四边 / 四角缩放，
  双击头部或最大化钮铺满内容区再还原，最大化后头部只留还原 / 最小化 / 查找 /
  关闭；最小化钮把该浮卡折成头条，再点还原或最大化即展开；卡内继续分屏、查找
  与关闭，Dock 钮或再按快捷键把该卡停靠回原分割位置；浮起、停靠、最大化与
  折叠走短过渡（浮起/停靠以原 pane 座位为起止），窗口缩小时卡片与存储位置
  实时夹回窗内，小窗下可缩到小于 360×220 的最小尺寸以适配窗口；浮卡栈随
  session tab 保留。工作台面板的浮卡覆盖整个工作台窗口，随终端面板的收起 /
  折叠隐藏、随仓库切换按仓库停放保留，并随仓库终端布局一起进入会话恢复。
- pane 头的操作钮（分屏、浮动、最大化、查找、关闭）只在焦点或悬停的 pane
  显示；悬停为灰圆底，锁定态（浮动 / 最大化 / 查找开启）为 accent 图标加浅
  accent 圆底；tooltip 在动词名后带当前快捷键。
- 关闭一个 pane 结束其 shell；最后一个 pane 的 × 与面板级 × 只收起面板。
  隐藏面板时 shell 继续运行，重开按原树重挂。
- 焦点 pane 有强焦点边，非焦点光标变暗。
- 前台 persona：tab 图标与 pane 标题跟随前台程序（Claude Code、Codex、Node、
  Python、Vim、Git、Docker 等），退出回到 shell；分屏 tab 最多叠 3 个 tile。
  tab 标题优先 OSC 0/2，其次前台程序，最后 `Terminal N`。
- 终端主题独立：光标形状 / 闪烁、字号、行高、连字、粗体色、scrollback。
- 记忆终端会话：设置 Startup 区的 `Remember terminal sessions`（或
  `[terminal] remember_sessions = true`）开启后，`--terminal` 形态退出时把
  tab 标签、分屏布局、活动 tab 与各 pane 的显示回放写入
  `terminal-session.json`（与 session.json 同目录），下次启动恢复；浮卡按停靠
  位置折回分屏树；关闭开关时保持单 tab 全新启动，工作台 session.json 不受
  影响。
- 查找：头部按钮或 `Ctrl/Cmd+Shift+F`（pane 持键时）打开非模态浮层，不改变
  pty 网格；`Enter` / `↓` 下一个，`↑` 上一个，`Esc` 关闭；命中只染背景。
- 链接仅 http/https/mailto 交给系统；OSC 52 写入需确认，读取返回系统剪贴板；
  支持 kitty 图片、OSC 9/99 通知、OSC 66 文本块与拖放。
- 被动 shell 集成能力：只旁路观察已存在的 OSC 7 / 133 / 633（不改写输出、
  不向 shell 发送输入、不注入脚本），维护有上限的目录历史、命令边界、退出码
  与完整命令（仅 nonce 匹配的 633;E 标记为可信）；命令非零退出在 pane 头显示
  `exit N`。终端菜单提供 `Copy last command`、`Copy last output`（133;C–133;D
  之间剥除转义后的回放文本，1 MiB 上限，超限隐藏不静默截断）、`Recent commands`
  选择器（去重、最新在前、非零退出标注，点击复制）、显式 `Run last command`
  （仅点击时把上一条完整命令加回车写入 pty）与 `Recent directories` 选择器
  （终端形态开该目录的新 tab；工作台面板可拆分时右侧分屏，否则开新终端窗口）。
  画布左缘在提示符行画细 rail（非零退出变红），提示符滚出视口时顶部吸顶显示
  当前命令标题（失败命令附 `exit N`）；`Ctrl/Cmd+Shift+Up/Down` 在命令起始行
  间跳转，越过最后一条命令回到实时底部；这些只改绘制，不改网格内容。不会
  自动改用户 rc 或启动参数。
- 复制粘贴：macOS ⌘C / ⌘V / ⌘A；PC `Ctrl+Shift+C/V/A`；Windows 另支持
  `Ctrl+V` 与有选区时的 `Ctrl+C`；X11 支持 `Ctrl+Insert` / `Shift+Insert`。
- 子进程环境带 `TERM_PROGRAM=serow`、`TERM_PROGRAM_VERSION`，保持
  `TERM=xterm-256color`、`COLORTERM=truecolor`。CJK 列对齐，IME 不漂移。
- 恢复面板开关、高度与 scrollback；回放只保留颜色 / SGR，不重放 OSC/CSI。

### 9.1 任务

- 发现：读取仓库的 `.vscode/tasks.json`（JSONC，`version: 2.0.0`；支持 `label`、
  `type`（`shell` / `process`）、`command`、`args`、`options.cwd / env / shell`、
  `group`（`build` / `test`，对象可带 `isDefault`）），并自动补充 Go（存在
  `go.mod` 时的 `go: build / test / vet`）、Makefile 目标（`make: <target>`）
  与 `package.json` scripts（`npm: <script>`）；显式配置的同名任务优先。
- 变量：`${workspaceFolder}`、`${workspaceFolderBasename}`、`${file}`、
  `${relativeFile}`、`${relativeFileDirname}`、`${fileDirname}`、
  `${fileBasename}`、`${fileBasenameNoExtension}`、`${fileExtname}`、
  `${env:NAME}`、`${pathSeparator}`；未知 `${...}` 原样保留，不破坏 shell 参数
  展开。
- 终端菜单新增 `Run Task` 子菜单、`Run Build Task` / `Run Test Task`（默认
  build / test 任务）以及有运行时出现的 `Show Running Tasks` / `Terminate Task`。
- 任务默认在工作台底部终端面板以**分屏 pane** 运行：自动展开面板（退出折叠 /
  放大），在焦点 tiled pane 右侧分出一半宽度的任务 pane，原先的 shell 保留；
  pane 达到上限（4）或非完整工作台形态（编辑器 / 终端 / 任务窗口）时回退为
  **同进程独立任务终端窗口**（标题 `Task: <label> — Serow`，tab 以任务标签命名，
  不写入普通终端会话）。
- 任务 pane / 任务窗口在命令结束后保留输出并显示 `EXITED`，仍可选择 / 复制；
  头部重载钮与菜单的 `Restart Task` 原位重跑，`Terminate Task` / pane 关闭结束
  任务；工作台任务 pane 属临时叶，不进入 `session.json` 与 terminal-history。
- 运行中的任务按进程共享（`Host` 注册表），终端菜单 `Show Running Tasks` 聚焦
  对应 pane / 窗口，`Terminate Task` 结束任务。
- 依赖：`dependsOn`（字符串或数组）与 `dependsOrder`（默认 `parallel`，可选
  `sequence`）递归展开，依赖先于主任务执行并等待退出；缺失任务、循环依赖、
  非法顺序在发起时报错；任一依赖非零退出时主任务不运行并 toast `Task failed`。
  执行计划按帧推进，面板达到上限时依赖与主任务按既有规则回退到任务窗口。
- 问题匹配：`problemMatcher` 支持内置 `$go` / `$tsc` / `$eslint`、tasks.json
  顶层 `problemMatcher` 自定义定义与任务内联对象 / 数组；支持多 pattern 顺序
  匹配、命名或数字捕获组（字段同名命名组自动绑定）、`fileLocation`
  （`autoDetect` / `relative` / `absolute` 与 `${workspaceFolder}` 基准）、
  owner / source / severity / code / message；输出先剥 ANSI 与 CR 后按行扫描
  并去重。带 matcher 的任务 pane 在终端菜单出现 `Task Problems (N)` 子菜单，
  条目显示 `路径:行:列  message`，点击打开文件并跳到捕获位置；重启任务清空
  该 pane 的问题集。
- 未知任务类型、非法 `dependsOn` / `dependsOrder`、未知 matcher 或非法正则 /
  捕获组在加载 `.vscode/tasks.json` 时报错。

## 10. 设置与导航

- 设置窗五区：Appearance、Terminal、Keyboard、Startup、About；版式对齐
  kosca（宽侧栏 + 图标、岛式内容区、页标题、44 px 行）；改动即时生效。
- Appearance：Interface / Code 两张卡管字体族与字号；Interface 走 HIG 阶梯
  （10 / 11 / 12 / 13 / 15 / 17，默认 13），Code 自由（8–32，默认 11）；
  另有全局缩放、语言（auto / en / zh-CN）、进程读数、代码缩略图与 Glass
  窗口材质开关。
- Terminal：字体族 / 字号 / 行高 / 连字 / 粗体色（Auto / bright / 自定义
  `#hex`）与 Codepoint Map（码点范围 → 回退字族的模态编辑器，写入
  `[[terminal.codepoint_map]]`）；光标形状与闪烁；主题下拉、Follow System
  （关闭后按主题极性或固定明暗）、Light Theme Optimization 与即时主题预览。
- Keyboard：按 Global / Files / Editor / Terminal 列出动作；点击输入新组合，
  留空禁用，冲突就地报错；`Ctrl/Cmd+/` 显示 cheat sheet；绑定写入 `[keymap]`。
- Startup：Shell、启动目录策略、拆分起始目录（当前目录 / 启动目录 / 仓库根）、
  scrollback、Clipboard (OSC 52) 策略（off / read / write / rw，默认仅写）、
  Remember terminal sessions、Program Resume（OSC 7577：每 PTY token、记录
  持久化与重启恢复）、Window 列 / 行、默认 profile 与 profiles（列表显示
  icon/color，编辑器可设）；需重启的项会明确提示。
- 配置写回只改设置拥有的键，保留注释、空行与未知键；profile 集合变化时重写
  `[[terminal.profiles]]`，码点映射变化时重写 `[[terminal.codepoint_map]]`。
- Command Center（`Ctrl/Cmd+P`）按 RECENTS / FILES 模糊打开文件；输入 `>` 前缀
  切换为命令面板，`Ctrl/Cmd+Shift+P` 直接打开。命令列表按分组 caps 排列，覆盖
  当前窗口已注册的键位动作（每行显示当前解析后的快捷键，未绑定显示
  `Unassigned`，rebind 后跟随）与上下文动作（视图切换、git / stash / remote、
  终端、任务、仓库生命周期）；会话内最近使用的命令置于顶部；无仓库时隐藏仓库
  动作，后端能力位不支持的动词同样隐藏；Enter 触发，Esc 关闭，退格去掉 `>`
  回到文件列表。
- 状态卡分支入口打开分支选择器：最近提交排序、可过滤、可新建；脏树时提供
  stash 后切换与取消。
- 面包屑显示当前文档目录，目录段可点击切到 Files 并展开；长路径折叠为 `…`。

## 11. 边界

- 远端操作只做 fetch / pull / push、tag 推送、upstream 设置与 remote 管理；
  UI 不提供对指定 remote / branch 的独立 Pull / Push 选择器（后端已有对应
  动词，Remotes 行可单 remote fetch）；force push、远端引用删除、PR 与代码
  评审不在范围。merge / rebase / cherry-pick / revert 可由 UI 发起（§7.5），
  但不提供交互式 merge message 编辑器；Pull / Sync 触发的合并或变基与这些
  操作留下的冲突统一进入解决、Continue 与 Abort。zeta 不提供 commit 签名 /
  跳过 hooks（`pkg/zeta` 尚无密钥环读取路径，能力位为 false）。
- 冲突不会被静默提交：未解决时 commit 与批量暂存被禁用。
- 文案有英文与简体中文，`language = auto / en / zh-CN`；未收录文案回退英文，
  后端明细按后端语言显示。
- 可访问性：控件提供可访问名称与角色标注；自动审计门禁（名称、朗读
  顺序、公告）与真机读屏人工复核未做。
- status 在 git 与 zeta 两个后端都支持 watcher 增量刷新（`StatusPaths`）；
  其他 loader 没有统一进度 / 取消。大仓基准与冷启动目标未验证。
- 界面自动化测试目前是组件级 `ui.Tester` 测试；全窗口像素、golden 与
  可访问性自动门禁未恢复（见 quality.md §2），实机清单见 quality.md §3。
- 发布只做 tarball：Linux 附 `.desktop` 与图标，macOS 为未签名 `Serow.app`
  （含 `.icns` 图标）；签名、公证与更新器未做。Windows 未纳入发布验证。