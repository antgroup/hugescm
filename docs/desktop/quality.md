# 质量

改动要有证据：自动化断言、像素 / 交互证据、实机验证至少其一；界面改动没有
证据不合入。

## 1. 门禁

[`serow.yml`](../../.github/workflows/serow.yml) 在 `cmd/serow`、`internal`、
`modules`、`pkg`、依赖文件或工作流变化时运行：

| 任务 | 内容 |
|---|---|
| fmt | `gofmt -l .` |
| vet | `go vet ./cmd/serow/ ./internal/... ./pkg/zeta/... ./modules/strengthen/ ./modules/vt/...` |
| lint | `golangci-lint`，配置见 [`.golangci.yml`](../../.golangci.yml) |
| test | 同范围 `go test -timeout=30m` |
| skip | `tools/skipaudit` 汇总 `go test -json` 的跳过并卡分类（§1.1） |
| race | 同范围 `-race -timeout=40m`，只在 push 与手动触发时 |
| build | `go build ./cmd/serow`，Ubuntu / macOS / Windows |

本地：

```sh
make test        # 全量
make test-race   # 竞态
make arch        # 模块与依赖门禁
make skip-audit  # 跳过分类（绿了也要说清没跑什么）
```

Linux 上测试需要 pango、cairo、Noto CJK 与 emoji 字体；缺少时像素探针失败
而不是跳过。

## 1.1 跳过分类

绿了不等于跑了。CI 的 test job 把 `go test -json` 落盘，再由
[`tools/skipaudit`](../../tools/skipaudit) 按类汇总；`make skip-audit` 是同一
条路的本机入口。

| 类 | 含义 | 例 |
|---|---|---|
| `env` | 本机缺工具、平台能力或夹具，条件探测后跳过 | git、gopls、bash、`/dev/shm`、blob.png |
| `tier` | 分档或按需开启，不是本轮的覆盖目标 | `-short`、png capture、`SEROW_GOLDEN` |
| `conditional` | 前提未成立，测试主动让路；日志必须带着前提的实际值 | 终端几何、滚动历史、pty 未就绪 |
| `gap` | 已知缺陷下停用的合同，必须挂账并数到零 | patchview footer 两条 |
| `unclassified` | 未归类 | 新增即失败 |

门禁：`unclassified` 一律失败（新跳过必须归类）；`gap` 超过基线
（CI 与 make 默认 `-max-gap=0`）也失败，即不允许再用 `known issue` 关掉
合同。`env` / `tier` 跳过必须建立在探测之上，不允许无条件跳过；
`conditional` 跳过要打印让路的实测值，便于判断是不是回归。


## 2. 界面证据

- `ui.Tester` 走真实布局、输入与绘制。
- `SEROW_SHOTS=1` 把帧写到 `bin/serow/`；只跑相关测试，截图前让动画落定。
- Golden：设置面、图形泳道、卡片壳与终端画布按 `testdata/golden/<GOOS>/`
  比对；静帧来自 `ui.Tester`，动画帧来自 `ui.Recorder`（经 `plugins/render`）。
  字体随宿主不同，默认运行跳过；`SEROW_GOLDEN=1 go test ./internal/serow -run 'Golden'`
  比对，差异落 `.got.png`；`SEROW_GOLDEN=1 MYGO_UPDATE_GOLDEN=1 go test ...` 重写基线。
  换行/字体环境变化后先重写再比对。
- 双主题对比度有自动断言。
- 可访问名称：主工作面、设置五区、浮层与对话框有门禁
  （`a11y_audit_test.go`、`a11y_overlays_test.go`），交互控件无名即失败。
- 朗读顺序：同层可交互控件在可访问树中的顺序必须与几何顺序一致
  （`a11y_order_test.go`）；列表行与吸顶分组头归列表读，不在该规则内。
- 公告：加载失败横幅与折叠侧栏的状态卡错误是 `RoleAlert`，出现即读、同一
  文本只读一次（`a11y_announce_test.go`）；toast 由 mygo 播报并有自身断言。
- `SEROW_PERF=1` 打开大仓基准；改热路径时对比前后。
- LSP 测试需要 `gopls`，缺失时跳过。

## 3. 实机

发布前至少在 Linux 与 macOS 上按下面的清单逐项过一遍。每次发布在 PR 或发布单
里附一张表：日期、宿主（OS / 架构 / 显示缩放）、提交号、模式、逐项结果与失败
链接；任一项失败按 §4 定级，S1 / S2 阻断发布。Windows 未纳入发布验证；若要纳入，
先按同样清单补 conosta 真机项。

### 3.1 启动与窗口

- [ ] `serow` 打开工作台：一窗一仓、最近仓库、会话恢复、布局与尺寸恢复。
- [ ] `serow --editor`、`serow --terminal`、`serow --diagnostics`、`--diagnostics --json`
  各形态都能启动；重复调用 `--diagnostics` 聚焦已运行实例。
- [ ] 高分屏（100% / 150% / 200%）、深浅主题切换、窗口缩放 / 最大化 / 最小化
  后布局与字体不漂。

### 3.2 工作台与审阅

- [ ] Files 树浏览、展开、文件操作（新建 / 重命名 / 复制 / 移动 / 删除）与
  回收站回退；多选键鼠操作。
- [ ] Changes 勾选暂存、行级暂存、Discard、commit / amend / undo；空态、冲突态
  与批量操作。
- [ ] Diff 统一 / 分屏布局、三态比较、overview 与 hunk 导航、`Diff options`
  的忽略空白与展开 / 折叠未变行。
- [ ] History / Graph 分页与搜索、Graph 泳道与 ref 标签、Stashes 全操作。
- [ ] 引用对比：提交行与分支 / tag 行菜单进入 `Compare with…` / Working Tree /
  merge base，列表状态与计数正确，点文件看只读 diff 与上一 / 下一文件。
- [ ] 行范围 Discard：工作树单文件 diff 行号选择（含 Shift 范围）→ `Discard
  selected lines…` 启用，确认框写明不可撤销；确认后只回退选中行；Staged /
  All / 分组 / 提交面没有该动作；干净编辑器 buffer 刷新、脏 buffer 被拒绝。
- [ ] 提交行右键：Checkout commit（detached、状态卡短 hash、脏树 stash 确认与
  取消）、Create branch here…（默认不动树；勾选 Switch 后脏树确认 → 建分支并
  切换；取消不创建）、Create tag here…（基于该提交）、复制 hash 与完整 message。
- [ ] 搜索与替换（正则、整词、大小写、glob）、全局搜索进会话。
- [ ] Diagnostics 独立窗与 `--json` 报告、动作按钮。
- [ ] 远端 fetch / pull / push、分支与 tag 管理、merge / rebase / cherry-pick /
  revert 冲突解决与 Continue / Abort。
- [ ] 远端管理与 Push tags：sync 菜单在有能力的后端显示 `Push tags` / `Manage
  remotes…`（git 与 zeta 单 origin）；Remotes 对话框列出名称与 URL，空值与重名
  内联报错，添加后远端列表与配置落盘；移除必须确认且取消不动配置；
  `Push tags` 把本地 tag 推到跟踪远端（被拒时明确报错）。
- [ ] UI 发起 merge / rebase / cherry-pick / revert：分支行右键 merge / rebase，
  提交行右键 cherry-pick / revert；进行中 / detached / 脏树确认 / 未保存冲突
  编辑门正确；成功后刷新，冲突进入冲突横幅并可 Continue / Abort；双后端。
- [ ] 远端精细动作：sync 菜单有 `Sync`（先 Pull 后 Push；冲突停住不推并进入
  冲突流程）、无 upstream 时 `Push` 变 `Publish Branch` 并建立跟踪；Remotes
  行内 `Fetch` 与 `Edit URL`（空值内联、Save 写回 git 配置）；分支行右键
  `Set Upstream…` 子菜单选远端分支（zeta 隐藏）；Pull/Sync 脏树先询问 stash。
- [ ] 仓库生命周期：欢迎页与仓库菜单显示 `Initialize repository…` /
  `Clone repository…`（能力位为空时不显示）；Initialize 空仓填入文件夹并可选
  Git / zeta 后以 unborn HEAD 打开；Clone 本地 bare remote（Git / zeta 类型）
  到新文件夹后打开，空字段 / 非空目标 / 远端错误内联且对话框留在原处；打开
  子目录路径仍打开其所在仓库根。
- [ ] 提交选项与 stash 小项：提交框 `Options` 菜单切换 Allow empty / Sign
  commit (-S) / Skip hooks (--no-verify)（zeta 隐藏后两项），清树时头部
  `Commit options` 可开启空提交并拉起 composer，提交后 Allow empty 复位；
  `commit.template` 打开仓库后预填空草稿；stash 菜单区分默认（含未跟踪）/ 仅
  暂存 / 带消息（空消息内联）/ drop all（确认；Stashes 头部也可触发）；Files
  单行右键 `Add to .gitignore` 写规则并刷新；分支 / tag 行右键复制名称；
  Changes 未跟踪行右键 `Add to .gitignore`，多选为 `Add N files to .gitignore`
  （已跟踪行不显示，规则逐条追加后刷新列表）；`Create tag here…` 勾选
  `Annotated tag` 后消息为空内联报错，非空生成带消息的 tag 对象，不勾选仍为
  轻量标签；配置阻塞的 pre-commit hook 时提交超时报错且 composer 恢复可用。

### 3.3 编辑与文件

- [ ] 编辑器输入、选择、复制粘贴、撤销、保存、脏点；IME 与 CJK 对齐；括号
  按深度着色、折叠标记、sticky scope 标题；Minimap 开关、点击 / 拖动跳转。
- [ ] 文件外部变更：聚焦检查重载干净缓冲区、脏缓冲区弹保存冲突三钮。
- [ ] Markdown 源码 / 预览切换与键盘；图片 / 二进制 / hex 查看。
- [ ] Go LSP：补全、签名帮助、hover、定义 / 引用、rename、code actions、
  诊断 / 语义高亮与格式化；未安装 gopls 时提示如实。

### 3.4 终端与浮动窗格

- [ ] pty 输入输出、粘贴、复制（各平台快捷键）、IME、滚动回放、链接只放行
  http/https/mailto、OSC 52 询问、图片与拖放。
- [ ] 分屏（最多 4 pane）、焦点移动、分隔条拖动、查找、pane 放大 / 还原
  （放大钮、快捷键与 pane 头空白双击）。
- [ ] 终端 session tab：`×` 与中键关闭、拖动重排、双击重命名（Enter / 失焦
  提交、Esc 取消、清空恢复自动名，自定义名覆盖 OSC 标题并进入会话恢复）。
- [ ] 终端文本拖选：悬停或鼠标上报释放时陈旧拖选不残留。
- [ ] 浮动窗格：pane 头浮动钮与快捷键（macOS `⌃⌘↩`，其他平台 `Ctrl+Enter`）；
  多卡按 z 序叠放与置顶、头部拖动、八向缩放、最大化 / 还原、最小化 / 展开、
  停靠回原方向与比例；窗口缩小时卡片与位置夹回窗内。
- [ ] 单 pane 时隐藏浮动钮且快捷键 no-op；关闭 pane / tab 后 shell 与浮卡回收
  正确。
- [ ] 工作台底部终端面板的浮卡覆盖工作台、随面板收起 / 折叠隐藏、切仓库时
  按仓库停放恢复，并进入会话恢复。
- [ ] `[terminal] remember_sessions`：开关切换与重启后 tab / 分屏 / 活动 tab /
  回放恢复，浮卡按停靠位置折回，工作台 `session.json` 不受影响。
- [ ] 终端 profile 自动发现与 `--profile` / `--shell` / `--cwd` 覆盖。
- [ ] 任务：终端菜单 Run Task / Build / Test 从 tasks.json 与 Go / Make / npm
  发现任务；工作台内进底部终端面板分屏（满则任务窗口），退出后保留输出与
  Restart / Terminate、运行任务列表；任务 pane 不进会话恢复；dependsOn
  顺序 / 并行与失败阻塞、problemMatcher 扫描与 Task Problems 菜单跳转；
  未知 matcher / 非法正则 / 循环依赖报错。
- [ ] 被动 shell 集成菜单：复制上一条命令 / 输出、最近命令选择器（复制、非零
  退出标注）、显式运行上一条命令、最近目录选择器（新 tab / 工作台分屏）；
  只旁路观察，不改 rc、不自动发输入。
- [ ] 命令标记：提示符行左缘 rail（失败命令红色）、提示符滚出顶部后的 sticky
  命令标题与 `exit N`；`Ctrl/Cmd+Shift+Up/Down` 在命令起始行间跳转并回到
  实时底部；网格文字与选中 / 搜索行为不变。

### 3.5 浮层与键盘

- [ ] Command Center、分支选择器、最近仓库、搜索、Go to Symbol 的打开 / 过滤 /
  回车 / Esc，且页面重建后浮层与焦点保持。
- [ ] 命令面板：`Ctrl/Cmd+Shift+P` 与 `>` 前缀、过滤 / Enter 触发、当前快捷键
  提示随 rebind 更新、无仓库隐藏 repo 动词、能力位过滤与 Esc 关闭。
- [ ] 快捷键默认表与 `[keymap]` 自定义、冲突提示、cheat sheet；设置窗键盘区。
- [ ] 纯键盘走完一条主链路（开仓 → 选文件 → diff → 暂存 → commit）。

### 3.6 会话与恢复

- [ ] 重启恢复工作台会话、文件 tab、编辑器光标与脏缓冲区（hot exit）。
- [ ] 崩溃恢复：未保存草稿与终端回放边界（8 MiB 预算）如实处理，不丢不串。
- [ ] 仓库切换、关闭窗口时未保存缓冲区的一级确认（保存 / 丢弃 / 取消）。

### 3.7 打包产物

- [ ] `make serow-package` 产物解包后可启动；Linux `.desktop` 与图标可用；
  macOS `Serow.app`（未签名路径）可启动；版本号与 `VERSION` / 构建信息一致。
- [ ] 产物不依赖构建目录、不夹带 `bin/`、`dist/`、`testdata` 之外的未跟踪文件。

## 4. 缺陷分级

| 级别 | 定义 | 响应 |
|---|---|---|
| S1 | 数据丢失、崩溃、错误提交 | 立即修，阻断发布 |
| S2 | 任务无法完成或严重误导 | 当前版本内修，阻断合并 |
| S3 | 视觉 / 文案 / 布局偏差 | 下个版本 |
| S4 | 打磨项 | backlog |

修复 bug 配可复现断言；像素修复配探针或 PNG。

## 5. 已知缺口

- 实机清单已制度化（§3），逐项证据仍靠人工记录并在发布单留档。
- 冷启动 < 1.5 s 与大仓指标未验证。
- 跳过已按 `env` / `tier` / `conditional` / `gap` 分类并进门禁（§1.1）；
  `gap` 基线为 0，patchview footer 的两条合同已修复并重新启用。
- 读屏朗读顺序与公告有自动门禁（§2）；真机读屏人工复核未做。
- Windows 终端未作为发布目标验证。