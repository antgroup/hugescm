# 会话恢复

Serow 用 `~/.config/zeta/serow/session.json`（遵循 `XDG_CONFIG_HOME`）记住工作区，让下次启动回到离开时的样子。

## 1. 范围

保存：仓库、视图、列表列宽度、选中项、文件 tab、提交草稿、展开目录、列表
滚动、活动编辑器光标、终端布局与各 pane 的 scrollback、未保存 draft。
终端布局与 scrollback 按仓库保存（最多 16 个仓库）；重启后当前仓库的终端
直接恢复，其它访问过的仓库在其下次打开时恢复。终端进程本身不保存。

不保存：终端进程；对话框、浮层、通知等临时界面；窗口几何（由 mygo 的
`window-state.json` 负责）；多仓库窗口（`tabs` 数组保留形状，只恢复第一条）。

## 2. 存储与边界

缩进 JSON，整数 `version`，未知字段忽略，较新版本保留已知字段。权限
`0600`；语义变化后 500 ms 防抖写入，退出时同步落盘；临时文件 + `rename`。
JSON 损坏时改名为 `.bak` 并从空会话启动；其他读取错误保留原文件。

| 边界 | 值 |
|---|---|
| 工作区 tab / 每个 tab 的打开文件 | 32 / 24 |
| 展开目录 / 最近仓库 | 128 / 20 |
| 列表列宽度 | 240–360 DIP |
| History 搜索框 / 搜索历史 | 200 字符 / 20 条 |
| 单个 draft / 整份 draft | 2 MiB / 8 MiB |
| 终端 pane / 嵌套深度 | 4 / 3 |

## 3. 文件格式

```jsonc
{
  "version": 2,
  "active": 0,
  "recentRepos": ["/Users/me/dev/serow"],
  "searchHistory": ["needle"],

  "termTabs": 1, "termTab": 0, "termOpen": true, "termH": 260,
  "termCollapsed": false, "termZoomed": false, "sideCollapsed": false,
  // axis: columns（并排）/ rows（上下）；ratio 为第一个子节点的 10–90%
  "termPanes": {"axis": "columns", "ratio": 50, "first": {}, "second": {}},
  "termFocus": 0,
  // 每个访问过的仓库一份布局；当前仓库同时保留上面的 termPanes 供旧版读取
  "termRepos": {
    "/Users/me/dev/serow": {"panes": {"axis": "columns", "ratio": 50, "first": {}, "second": {}}, "focus": 0},
    "/Users/me/dev/other": {"panes": {}, "focus": 0}
  },

  "tabs": [{
    "path": "/Users/me/dev/serow",
    "view": "Changes",
    "sidebarW": 292,
    "commitDraft": "",

    "selFile": "cmd/serow/main.go",
    "selStaged": "", "selCommit": "3ae6b9e", "selStash": "stash@{0}",
    "diffStaged": false, "filesSel": "cmd/serow", "blame": true,

    "changesFlat": false, "changesSort": 0,
    "changesOpen": ["cmd", "cmd/serow"],
    "filesOpen": ["cmd", "docs"],
    "changesScroll": 0, "filesScroll": 120,
    "historyScroll": 0, "graphScroll": 0, "stashesScroll": 0,
    "historyFilter": "",

    "filesDraft": "…", "filesDraftBase": "sha256…",

    "openFiles": [
      {"kind": "code", "path": "cmd/serow/main.go",
       "cursorLine": 42, "cursorCol": 8, "scrollY": 320,
       "draft": "…", "draftBase": "sha256…"},
      {"kind": "diff", "path": "README.md",
       "group": true, "groupPrefix": "docs"},
      {"kind": "code", "path": "/usr/local/go/src/fmt/print.go",
       "external": true}
    ],
    "activeFile": 0
  }],

  // 旧版读取器的兼容镜像；新记录以 tabs[active] 为准
  "view": "Changes", "sidebarW": 292,
  "selFile": "cmd/serow/main.go", "selStaged": "",
  "selCommit": "3ae6b9e", "selStash": "stash@{0}",
  "commitDraft": "", "diffStaged": false
}
```

- `kind` 为 `code` / `diff` / `preview`；`rev` 已退役，读取时丢弃。
- `external` 标记仓库外文件（标准库、模块缓存），以只读 tab 打开；`group` +
  `groupPrefix` 标记整组比较面。
- 只有活动阅读器带 `cursorLine` / `cursorCol` / `scrollY`；其他 tab 只恢复
  为 tab。`draft` 只在脏 code tab 出现，`filesDraft` 由 `filesSel` 定位。
- draft 文本等于磁盘副本时丢弃；顶层镜像只在没有 `tabs` 的旧会话里读取。

## 4. 恢复顺序

1. 解析并 clamp；损坏的 JSON 移到 `.bak`，旧形状夹到当前边界。
2. 先读终端历史，再读会话；终端历史独立，会话坏了也能回放。历史文件按
   仓库分键；旧版单树文件归会话仓库。
3. 打开仓库；命令行显式路径优先，不被会话替换（`loadSessionFor(explicit)`）。
4. 应用视图、宽度、草稿、选中项、展开目录与文件 tab；立即绘制。
5. 列表数据到达时应用一次滚动位置，`restorePending` 防止首帧 0 高度把偏移
   夹成 0。
6. 阅读器首次创建 `editor.State` 时应用光标与滚动，消费后不重复应用。
7. 仓库 / 文件 / 目录不存在时静默丢弃；非法视图回退 Changes，非法活动文件
   回退最近的 tab 或空。

## 5. 失败策略

| 失败 | 行为 |
|---|---|
| 文件不可读 | 保留文件，从空会话启动 |
| JSON 损坏 | 改名 `.bak`，从空会话启动 |
| 仓库不存在 | 丢弃记录，进入欢迎态 |
| 打开的文件不存在 | 丢弃 tab；带脏 draft 则保留，保存时重建 |
| 目录不存在 | 丢弃该条目 |
| 光标越界 / 视图未知 | clamp；回退 Changes |
| 写入失败 | 保留上一份文件，下个节拍或退出时重试 |

## 6. 验收

- 两个文件、滚动的 History、折叠目录与文件中部光标，重启后全部一致。
- 访问过的两个仓库各开一个终端：重启后当前仓库的 scrollback 立即回来，
  另一个仓库打开时回到它自己的布局与 scrollback。
- 脏 code tab 与脏 Files 阅读器强杀后重启回到脏态；保存写回，Discard 保留
  磁盘副本。
- 两次启动间删除打开的文件：tab 消失，其余照常；脏 draft 仍恢复并可重建。
- `session.json` 为 `0600`，buffer 文本受 `MaxDraftBytes` / `MaxDraftTotal`
  约束。