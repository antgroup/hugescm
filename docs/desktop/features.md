# 功能

本文描述各工作面的当前行为与边界。行为以代码为准；这里记录用户可见
的承诺与已知缺口。

## 1. 仓库与工作区

- 启动时打开参数路径或当前目录；无仓库时进入欢迎页，可从最近仓库
  或目录选择器打开。
- 一窗一仓：打开另一个仓库会替换当前仓库。最近仓库列表保留入口。
  窗口关闭或换仓前，若存在未保存的编辑器缓冲区，先询问 Save / Discard /
  Cancel；只有用户明确选择后才丢弃。
- 仓库 tab 条已退役；文件 tab 条承担“打开多个文件”的职责。
- 会话恢复：仓库、当前视图、各视图选中项、文件 tab（种类/路径/顺序/
  激活）、提交草稿、终端开关与高度、侧栏宽度。
- 后端有两种：zeta（进程内）与 git（CLI）。视图只调用后端真实实现
  的动词；能力差异不做假按钮。

## 2. Files：文件树与阅读器

### 2.1 文件树

- 浏览 **HEAD 提交的快照**，不是工作区；工作区改动走 Changes/diff。
- 目录惰性展开：首次展开才向后端请求该目录，不整树遍历。
- sparse-checkout 排除的路径以弱化样式标出，仍可打开（内容在提交里）。
- 文件图标按扩展名归槽（代码、文档、Markdown、图片、压缩包、兜底）。
- 行点击文件即打开/激活对应文件 tab；目录行点击只展开。
- 右键可复制路径或相对路径。

### 2.2 阅读器

- 文本读取工作树优先；工作树缺失时回退 HEAD 或索引。阅读面带
  DiffBase 变更条，能看出与基线的差异。
- 语法高亮由编辑器的语言识别驱动；未知扩展名按纯文本显示。
- 阅读器内未保存的编辑在离开该文件（点别的树行、跟随 Markdown 链接、
  切到文件 tab，或点同一行打开 tab）前自动写回工作树；写失败走错误横幅。
- 行号、只读选区、复制行、查找、跳行由编辑器提供。
- 行归属（Blame）：状态卡的 Blame 开关打开后，光标行尾显示该行最后
  修改的提交（作者 · 相对时间 · subject）；未提交的行显示
  `Uncommitted`。开关随 tab 会话保存；大文件（>2MB）、媒体、二进制、
  截断与 Markdown 预览面不显示开关。刷新（含 HEAD 短暂未知的窗口）
  保留已落地的注释；读取失败进入短暂冷却后重试，不缓存空结果。zeta 后端按 `(HEAD, path)` 缓存
  整文件归属，git 后端按行查询并把当前 buffer 喂给 `git blame`。
- 文本上限 10MB：超限不渲染半截内容，只给横幅；二进制不按文本
  渲染，错误如实上报。
- Markdown 打开时同时建立源码与预览两个 tab，默认激活源码并聚焦
  编辑器；预览实时读取源码 buffer。
- 文件历史入口在阅读器头部：列出触及该文件的提交，选中看详情卡，
  再一跳看该提交里该文件的窄 diff。历史抬头 200 条；不追踪 rename。

### 2.3 媒体

- 非图片二进制走 hex：16 字节/行，8+8 分组，offset/hex/ASCII 三栏；
  字节按五类着色；上限 10MB，超限显示前 10MB 并注明截断。
- 栅格图片（png/jpeg/gif/webp/bmp/tiff）直接预览；只缩不放，小图
  按原始尺寸居中；透明通道叠在纸面上，不做棋盘格。
- 图片上限 5MiB 与 32Mi 像素；超限或解码失败回退 hex 并注明原因。
- SVG 按文本源码打开，不做栅格化。diff 面保持二进制横幅，不预览媒体。

## 3. 编辑器

- 文件以 tab 打开：`code`（阅读/编辑）、`diff`、`preview` 三种。
- 工作树文件可编辑；修订内容只读。保存写回工作树，并刷新状态。
- 未保存修改显示 muted 脏点；关闭脏 tab 前必须确认。保存期间继续键入
  的内容保持未保存状态，不会被算作已写盘。
- 保存校验磁盘基线：文件在载入后被外部改动时，写入停止并弹出
  File changed on disk 对话框（Cancel / Reload from disk / Overwrite）；
  Overwrite 才写回，Reload 取磁盘副本并清掉脏点。保存全部遇到冲突时
  停止该批并在对话框里处理，不静默覆盖。
- 窗口重新获得焦点时检查当前 code tab：干净 buffer 自动重载磁盘副本；
  脏 buffer 弹同一冲突对话框；磁盘文件被删除时提示且下次保存按新文件
  处理。
- 崩溃恢复 / hot exit：脏 code tab 与 Files reader buffer 随 session
  保存为 draft（单 buffer 2MiB、整份 8MiB 上限），重启后以脏 tab
  恢复并保留编辑时的磁盘基线；保存仍会触发外部改动冲突。正常保存或
  Discard 会清掉草案。
- 编辑器自带查找与跳行；Markdown 的 source 打开即获得键盘焦点，
  preview 实时读取 source 的 buffer。
- Go to Symbol（Cmd/Ctrl+Shift+O）：对当前 Go 源文件通过 gopls 的
  `textDocument/documentSymbol` 列出符号；输入框模糊过滤，Enter 跳到
  声明的行/列。符号请求带上编辑器 buffer，未保存的改动也参与解析。
  未安装 gopls 时面板给出安装提示；其他语言暂不提供符号源；文件超过
  512 KiB 或语言服务器超时都如实说明，不显示空面板冒充结果。
- Workspace Symbol（Cmd/Ctrl+T）：通过 gopls `workspace/symbol` 搜索
  整个仓库；行内同时显示文件名与符号种类，Enter 打开目标文件并跳转。
  空查询只提示输入，不倾倒全仓符号。
- Go to Definition（F12 或 Cmd/Ctrl+点击）：通过
  `textDocument/definition` 跳转；唯一目标直接打开，多目标进入同一
  浮层选择。目标在当前仓库内时打开文件 tab；标准库/模块缓存等仓库外
  目标以只读外部 tab 打开，可继续跟随其中的定义与 hover，但不参与
  diff/blame/诊断。目标 tab 已存在但未激活时先把该 tab 切到前台。
- Hover（指针悬停或 Cmd/Ctrl+K Cmd/Ctrl+I）：通过
  `textDocument/hover` 显示类型/签名/文档；请求带当前 buffer 版本，
  文本已变时丢弃过期结果。gopls 的 Markdown 内容按 Markdown 渲染
  （标题、强调、带语言的代码块），plaintext 仍按纯文本显示。
- Diagnostics：活动 code tab 的 Go 文件保持一个常驻 LSP 文档，
  编辑后 250ms 发送增量 didChange；gopls 的 `publishDiagnostics` 落到
  编辑器下划线/滚动条和状态栏 `N errors · M warnings` 计数。切 tab 或
  离开可见编辑面时关闭文档并清掉该编辑器的诊断；只统计错误/警告。
- 编辑器 split（并排两个编辑面）未实现，保留为远期方向。

## 4. Changes：暂存与提交

- Changes 列表按目录分组；勾选即暂存，取消勾选即撤出暂存。
- 计数 `N of M selected` 与提交按钮的 N 同源；全选/全不选在列表头。
- 文件过滤是路径子串；过滤只影响显示，不改变勾选语义。
- 行点击打开 diff tab；diff 的侧由该行是否已暂存决定。
- Discard 必须经过确认框；不可撤销要在文案里说明。已暂存行的 Discard
  同时回退索引与工作树；已暂存的新文件连工作树文件一起删除；git 的
  暂存 rename 按新/旧两个路径一起回退。
- 行级暂存：在 diff 中选中行范围即可写入索引；删除/新增段按位置
  配对。没有可用范围的表面不显示假按钮。
- 提交只提交已暂存集合；空集合时按钮禁用。失败保留草稿与勾选态。
- Amend：回填上次提交信息，提交后替换 HEAD；HEAD 已变化时拒绝并
  提示重新进入。
- Undo：软回退上次提交，改动回到工作区并保持已暂存；草稿为空时
  回填被撤提交的信息；首次提交不提供 Undo。
- 提交草稿随会话保存，重开仍在。

## 5. Diff

- 每个 diff 面拿两侧文本渲染，不解析 patch；stash 的 patch 是例外。
- 双行号、hunk、增删计数、行底色；统一/分屏可切换。
- 头部提供 Stage/Unstage；切换后按新的暂存态重新取 diff。
- 比较侧三态：Worktree（index→工作树）、Staged（HEAD→index）、
  All（HEAD→工作树）。tab 默认随行的暂存态自动跟随；点击头部的侧
  选择器按 Worktree → Staged → All 循环并固定。All 面不提供行级
  暂存（没有单一的 index 侧可写）。
- 大文件走虚拟列表；文本超限与二进制给横幅，不画乱码。

## 6. History、Graph、Stashes

### 6.1 History

- 提交列表显示 subject、相对时间、短 hash 与 ref chips；当前实现
  抬头 200 条。
- 选中提交显示详情卡：作者、时间、完整 message、文件 stat 行；
  点文件行打开该提交的窄 diff。
- 提交搜索与无上限增量加载尚未实现。

### 6.2 Graph

- 泳道图按提交序分配车道，父边用贝塞尔连接；merge-back 也按方向
  路由，不出现越线。
- 行与 History 同语义：选中看详情卡，可打开单提交 diff。
- 分支/tag 的语义着色与 HEAD 指针强调尚未实现，ref chips 只做标注。

### 6.3 Stashes

- 列表显示 stash 序号、来源分支与 message；选中看 patch。
- Apply / Pop / Drop；Drop 必须确认，且不可撤销。
- 可从 Changes 头部创建 stash（后端支持时显示）。
- 空态只显示事实，不放假按钮。

## 7. Doctor：仓库体检

- 入口是 rail 的 Doctor 视图。检查本身只读，动作面在报告之后单独确认。
- HugeSCM 仓六项：大文件（HEAD 快照）、`.zeta` 膨胀、进行中残留、
  untracked 聚集目录、提交身份、远端。
- git 仓多一项 LFS 配置体检：全吞模式、范围扩大化、LFS 不可用、
  声明零命中。
- 每项给出状态（ok/warn/info）、事实标题、证据与建议；单项失败
  不拖垮整份报告。
- 进入视图时按需跑一次；“重新体检”手动触发。
- 动作面按发现类型出现，执行前确认：`GC`（zeta）、把忽略目录
  追加进 `.gitignore`、`fetch --all --prune`（git）、中止残留状态
  （git，`CanDoctorAbort` 为真时）。后端不支持的动作不出现。

## 8. 终端

- 内嵌 pty，默认关闭；打开后保活 shell，关闭面板不杀进程。
- 面板可拖高、可全屏；shell 退出显示状态并提供重启。
- 终端主题独立于应用主题；支持光标形状、闪烁、字号、行高、
  连字、粗体色、scrollback。
- 搜索、链接（OSC 8）、剪贴板（OSC 52，写入需确认）、图片
  （kitty 协议）、通知（OSC 9/99）、文本块（OSC 66）与拖放。
- 复制粘贴：macOS `⌘C/⌘V/⌘A`；PC `Ctrl+Shift+C/V/A`；Windows 另支持
  `Ctrl+V` 与有选区时的 `Ctrl+C`（无选区仍把中断交给 shell）；X11 的
  `Ctrl+Insert` / `Shift+Insert` 同样可用。Edit 菜单与右键菜单走同一
  条命令路径。
- 子进程环境带 `TERM_PROGRAM=crane` 与 `TERM_PROGRAM_VERSION`，并保持
  `TERM=xterm-256color`、`COLORTERM=truecolor`；父终端的同名变量会被
  覆盖而不是重复继承。
- 宽字符与 CJK 列对齐；IME 候选框不漂移。
- 恢复面板开关与高度，并回放上一次的 scrollback；回放保留前景/背景
  颜色与 SGR 属性，只接受换行与白名单 SGR，不重放 OSC/CSI 等控制序列。
- OSC 52 写入走一次确认；读取查询返回系统剪贴板。

## 9. 设置、外观与导航

- 设置窗左导航四区：Appearance、Terminal、Startup、About；
  profiles 在 Startup 内管理。
- Appearance：Interface / Code 两张卡，各自管字体族与字号；Interface
  走 Apple HIG 阶梯（10/11/12/13/15/17，默认 Body 13），Code 为自由
  数值（8–32，默认 11）；Interface 另含全局缩放；修改即时生效。卡片列
  最大 560px 并在面板内居中，宽窗口不把标签与控件拉向两端。
- Terminal：终端主题、光标、字体、行高、连字、scrollback、shell；
  需要重启 shell 的项会明确提示。
- Startup：启动目录策略、默认 profile、profile 的 shell/参数/环境。
- 配置写回 TOML；写回会重写文件，注释不保留（已知限制）。
- Command Center（Ctrl+P）以 RECENTS / FILES 两个分区模糊打开文件；
  后台遍历目录，不阻塞帧。
- 状态卡的分支入口打开分支选择器：本地分支按最近提交排序、可过滤、
  可键盘选择、可新建；工作树脏时提供“stash 后切换”与取消。
- 状态卡在分支右侧显示当前文档的目录面包屑（`src › crane › diff.go`）。
  目录段可点击：切到 Files 视图并展开该目录及其祖先；长路径折叠前
  两段为 `…`。
- 文件 tab 支持 Ctrl+Tab 环切换、Ctrl+W（macOS `⌘W`）关闭、Ctrl+S（macOS `⌘S`）保存。

## 10. 已知边界

- 远端操作（fetch/pull/push/publish）与代码评审不在范围内。
- 合并/变基/冲突解决不在一等公民范围内；冲突文件至少不会被当成
  普通改动静默提交。
- History 仍限 200 条，无搜索、无增量加载。
- Graph 尚未表达分支/合并语义。
- 无 golden 基线；CI 尚未运行 `go test`；真机清单未制度化。
- 配置写回不保留注释。
- 文案目前为英文；本地化未实现。
- Windows/Linux 的 pty 分支存在但未作为发布目标验证。