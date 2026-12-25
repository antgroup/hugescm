# 路线图

## 1. 定位

**面向 HugeSCM 与大型仓库的、终端优先的提交与审阅工作台。**

打开即看改动，diff 是主角，终端不离场；代码阅读与编辑围绕提交动线集成，不
另做通用 IDE。

- 主要用户：十万到百万文件级仓库中的工程师，熟悉终端，重视提交质量与速度。
- 核心任务：确认改了什么、只提交该提交的、写一条能过的 message、写错能改
  能撤，然后回终端跑测试。
- 与通用客户端的差异：zeta 原生、大仓不卡、终端同窗、diff 空间大。

## 2. 现状

| 域 | 状态 |
|---|---|
| 工作区 | 同进程多窗口、每窗一仓、最近仓库、初始化 / 克隆仓库、会话恢复、文件 tab |
| Files | 工作树树、文件操作（回收站优先）、多选、hex / 图片、语法高亮、文件历史、blame |
| 编辑器 | 可编辑 tab、保存与冲突、关闭确认、崩溃恢复、Markdown 源码与预览、Go LSP |
| Changes / Diff | 勾选即暂存、行级暂存、行范围 Discard、未跟踪行 / 多选 Add to .gitignore、commit（空提交 / 签名 / 跳过 hooks / 模板 / 非交互与超时保护）/ amend / undo；统一 / 分屏与三态比较 |
| History / Graph / Stashes | 分页与搜索、详情卡、单提交 diff、泳道、ref 语义色；引用对比（任意 ref / 工作树 / merge-base）；提交处 checkout / 建 branch / tag / 复制；stash 全量 / 仅暂存 / 带消息 / drop all（双后端） |
| 远端与引用 | Fetch（全部 remote + prune）/ 单 remote Fetch / Pull / Sync / Push 或 Publish Branch / Push tags；remote 列表、增删与 URL 编辑（git 与 zeta 单 origin）；Set Upstream；远端分支检出、分支重命名 / 删除、tag 新建（轻量 / 附注）/ 删除；UI 发起 merge / rebase / cherry-pick / revert 与冲突解决 / Continue / Abort（双后端） |
| 搜索 / Diagnostics | ripgrep 搜索替换（glob / 正则）；zeta 六项、git 七项诊断与动作 |
| 终端 | pty、4 pane 分屏、查找、主题、链接、剪贴板、图片、通知、拖放；被动 shell 集成（历史 / 输出 / 目录、提示行 guide、sticky 命令标题、命令导航）；tasks.json / Go / Make / npm 任务终端（dependsOn / problemMatcher 与 Task Problems 跳转） |
| 设置 / 导航 | 五区设置、系统字体、缩放、profiles、可配置键位、中英界面；Command Center / 命令面板与分支选择器 |
| 发布 | `make serow-package` 产出 tarball；Linux 附 `.desktop`；macOS 为未签名 `Serow.app`（含 `.icns`） |

## 3. 近期方向

1. **大仓性能**：真实基准仓与可回归指标、冷启动测量、统一 loader 进度 /
   取消。
2. **发布底座**：macOS 签名 / 公证、更新器、Windows 实机验证。
3. **可访问性**：控件已有可访问名称与角色标注；自动审计门禁（名称、朗读
   顺序、公告）尚待恢复（现状见 [quality.md](quality.md) §2），剩余浮层
   焦点管理与真机读屏人工复核。
4. **测试与文档**：`t.Skip` 分类已落地（`make skip-audit` 与 CI 门禁，见
   [quality.md](quality.md) §1.1）；实机清单已入 [quality.md](quality.md) §3；
   剩余：文档随代码同步。

## 4. 非目标

远端只保留 fetch / pull / push；不做 force push、远端引用删除、publish / PR、
代码评审、AI message 或 review、插件体系、工作区多根、跨窗口共享状态与
拖拽标签、编辑器 split、多 worktree（zeta 设计期即决定不做，git worktree
由终端兜底）。
从 UI 发起 merge / rebase / cherry-pick / revert 已放行（冲突直接进合并编辑器，
不提供交互式 merge message 编辑器）；zeta 的 commit 签名不在范围（无密钥环
读取路径，能力位保持 false）。

## 5. 冻结决策

| 决策 | 说明 |
|---|---|
| 只提交已暂存集合 | 勾选与提交永远是同一份状态 |
| 无死控件、无假数据 | 接不上的控件不出现，移除优先于禁用 |
| 一窗一仓、文件级 tab | 多仓用最近仓库切换；仓库 tab 已退役 |
| 卡片是工作面 | 两级封顶，卡内纸承载内容 |
| 字体与颜色可替换 | 默认系统字体；结构是本体，色值随主题 |

## 6. 开放问题

1. 大仓基准选哪个仓库，性能目标如何写死？
2. 发布签名与更新器采用什么基础设施？
3. Windows 是否进入正式支持矩阵，条件是什么？

## 7. 节奏

每个版本一个目标；验收看无头断言、PNG 证据与实机验证。新界面先写清规格
（布局、状态、空态、错误态、键盘路径）再写码。每批跑全量测试，性能回归
> 10% 阻断。
