# 功能

各工作面的用户可见行为与边界。实现见 [架构](architecture.md)，视觉规则见
[界面](ui.md)。

## 1. 启动与工作区

- 打开命令行路径或当前目录；无仓库时进入欢迎页，可从最近仓库或目录选择器
  打开。四种窗口形态见 [README](README.md#启动形态)。
- 一窗一仓：打开另一个仓库会替换当前仓库，最近仓库保留入口。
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
- 多选：`Ctrl/Cmd` 切换单行，`Shift` 扩展，`Ctrl/Cmd+A` 全选；右键菜单对
  整组生效，重命名 / 移动 / 复制只对单行出现。选中目录覆盖其子项。
- 删除必须确认；支持回收站的平台优先移入回收站，否则明确提示永久删除。
  操作在后台执行，失败如实上报。
- 有未保存 buffer 的路径阻止重命名 / 移动 / 复制 / 删除。
- 操作后 tab、选择与滚动跟随新路径；被删除文件的 tab 关闭。
- 右键还提供复制路径 / 相对路径、在文件管理器中显示、在终端打开；有改动的
  文件提供 Open Changes。

### 2.2 阅读器

- 文本读取工作树优先，缺失时回退 HEAD 或索引；带有与基线的变更条。
- 语法高亮由编辑器语言识别驱动；未知扩展名按纯文本。
- Files 阅读器可直接编辑，离开文件前自动写回工作树（写失败走错误横幅）；
  这是它与需显式保存的 code tab 的主要区别。
- 行号、选区、复制行、查找与跳行由编辑器提供。
- Blame：状态卡的 Blame 开关打开后，光标行尾显示作者 · 相对时间 · subject；
  未提交行显示 `Uncommitted`。开关随 tab 保存。大文件（> 2 MB）、媒体、
  二进制、截断内容与 Markdown 预览不显示。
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
- 编辑器自带查找与跳行。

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
| Diagnostics | 自动 | 编辑后增量同步，下划线 / 滚动条与状态栏计数；只统计错误与警告 |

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
- 行级暂存：在 diff 中选中行范围写入索引，删除段与新增段按位置配对。
- 提交只提交已暂存集合；集合为空时禁用；失败保留草稿与勾选态。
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
- 大文件走虚拟列表；超限与二进制显示横幅。

## 7. History、Graph 与 Stashes

- History：subject、相对时间、短 hash 与 ref chips；首屏 200 条，滚动续页。
- 详情卡显示作者、时间、完整 message 与文件 stat；点文件行打开窄 diff。
- 搜索按 message、author 与 hash 前缀，History 与 Graph 共用。
- Graph：按提交序分泳道，父边贝塞尔连接，merge-back 不越线；行语义同
  History；分支走 lane / accent，tag 走 meta，HEAD tip 用小型大写标注。
- Stashes：显示序号、来源分支与 message，进视图自动选首条；Apply / Pop /
  Drop，Drop 必须确认；可从 Changes 头部创建（后端支持时）。
- 以上空态只显示事实，不放假按钮。

## 8. Doctor

- rail 的 Doctor 视图，只读检查，动作面在报告之后确认。
- HugeSCM 六项：大文件、`.zeta` 膨胀、进行中残留、untracked 聚集目录、提交
  身份、远端。git 多一项 LFS 配置体检。
- 每项给出 ok / warn / info、事实、证据与建议；单项失败不拖垮报告。
- 进入视图按需跑一次，可手动重新体检。
- `crane --doctor` 开独立窗口（bubble map + Checks 面板），默认
  fire-and-forget，就绪后 stderr 打一行 `Opened Crane Doctor for <路径>`；
  重复调用聚焦已运行实例。`--doctor --json` 输出 `checks[].status` 与
  `findings[].severity`，也是无图形环境的兜底。
- 动作按发现类型出现：GC（zeta）、追加 `.gitignore`、`fetch --all --prune`
  （git）、中止残留（git，能力位为真时）。

## 9. 终端

- 内嵌 pty，默认关闭；打开后保活 shell，关闭面板不杀进程。
- 独立终端形态：全幅窗口加 session tab 条；`+` / `Ctrl/Cmd+Shift+T` 新建，
  `Ctrl+Tab` 切换，`×` 关闭，最后一个关闭即关窗。头部只保留分屏与查找。
- Profile 自动发现：配置无 `[[terminal.profiles]]` 时探测本机 shell（Unix
  zsh / bash / fish / sh，Windows pwsh / powershell / cmd、Git Bash、WSL）；
  保存设置后才写盘。`--profile`、`--shell`、`--cwd` 可覆盖。
- 分屏最多 4 个 pane：头部 ghost 钮或 `Ctrl/Cmd+Shift+D/E` 分割，
  `Ctrl/Cmd+Alt+方向键` 移焦点，`Ctrl/Cmd+Shift+W` 关闭焦点 pane；分隔条
  可拖，每侧至少 96 DIP。
- 关闭一个 pane 结束其 shell；最后一个 pane 的 × 与面板级 × 只收起面板。
  隐藏面板时 shell 继续运行，重开按原树重挂。
- 焦点 pane 有强焦点边，非焦点光标变暗；悬停时右上角浮出 ×。
- 前台 persona：tab 图标与 pane 标题跟随前台程序（Claude Code、Codex、Node、
  Python、Vim、Git、Docker 等），退出回到 shell；分屏 tab 最多叠 3 个 tile。
  tab 标题优先 OSC 0/2，其次前台程序，最后 `Terminal N`。
- 终端主题独立：光标形状 / 闪烁、字号、行高、连字、粗体色、scrollback。
- 查找：头部按钮或 `Ctrl/Cmd+Shift+F`（pane 持键时）打开非模态浮层，不改变
  pty 网格；`Enter` / `↓` 下一个，`↑` 上一个，`Esc` 关闭；命中只染背景。
- 链接仅 http/https/mailto 交给系统；OSC 52 写入需确认，读取返回系统剪贴板；
  支持 kitty 图片、OSC 9/99 通知、OSC 66 文本块与拖放。
- 复制粘贴：macOS ⌘C / ⌘V / ⌘A；PC `Ctrl+Shift+C/V/A`；Windows 另支持
  `Ctrl+V` 与有选区时的 `Ctrl+C`；X11 支持 `Ctrl+Insert` / `Shift+Insert`。
- 子进程环境带 `TERM_PROGRAM=crane`、`TERM_PROGRAM_VERSION`，保持
  `TERM=xterm-256color`、`COLORTERM=truecolor`。CJK 列对齐，IME 不漂移。
- 恢复面板开关、高度与 scrollback；回放只保留颜色 / SGR，不重放 OSC/CSI。

## 10. 设置与导航

- 设置窗五区：Appearance、Terminal、Keyboard、Startup、About。
- Appearance：Interface / Code 两张卡管字体族与字号；Interface 走 HIG 阶梯
  （10 / 11 / 12 / 13 / 15 / 17，默认 13），Code 自由（8–32，默认 11）；
  另有全局缩放、语言（auto / en / zh-CN）与进程读数开关。卡片列最大 560 px
  并居中。
- Terminal：主题、光标、字体、行高、连字、scrollback、shell；需重启的项会
  明确提示。
- Keyboard：按 Global / Files / Editor / Terminal 列出动作；点击输入新组合，
  留空禁用，冲突就地报错；`Ctrl/Cmd+/` 显示 cheat sheet；绑定写入 `[keymap]`。
- Startup：启动目录策略、默认 profile 与 profiles。
- 配置写回只改设置拥有的键，保留注释、空行与未知键；profile 集合变化时才
  重写 `[[terminal.profiles]]`。
- Command Center（`Ctrl/Cmd+P`）按 RECENTS / FILES 模糊打开文件。
- 状态卡分支入口打开分支选择器：最近提交排序、可过滤、可新建；脏树时提供
  stash 后切换与取消。
- 面包屑显示当前文档目录，目录段可点击切到 Files 并展开；长路径折叠为 `…`。

## 11. 边界

- 远端操作（fetch / pull / push / publish）与代码评审不在范围。
- 合并、变基与冲突解决不是一等公民；冲突文件不会被静默提交。
- 文案有英文与简体中文，`language = auto / en / zh-CN`；未收录文案回退英文，
  后端明细按后端语言显示。
- a11y 覆盖主要流程与可访问名称；读屏朗读顺序与公告未系统审计。
- status 只有 git 后端增量刷新；其他 loader 没有统一进度 / 取消。大仓基准
  与冷启动目标未验证。
- 全图 golden 只对设置面告警；实机清单未制度化。
- 发布只做 tarball：Linux 附 `.desktop` 与图标，macOS 为未签名 `Crane.app`
  （无 `.icns`）；签名、公证与更新器未做。Windows 未纳入发布验证。