# 质量

改动要有证据：自动化断言、像素 / 交互证据、实机验证至少其一；界面改动没有
证据不合入。

## 1. 门禁

[`crane.yml`](../../.github/workflows/crane.yml) 在 `cmd/crane`、`internal`、
`modules`、`pkg`、依赖文件或工作流变化时运行：

| 任务 | 内容 |
|---|---|
| fmt | `gofmt -l .` |
| vet | `go vet ./cmd/crane/ ./internal/... ./pkg/zeta/... ./modules/strengthen/ ./modules/vt/...` |
| lint | `golangci-lint`，配置见 [`.golangci.yml`](../../.golangci.yml) |
| test | 同范围 `go test -timeout=30m` |
| race | 同范围 `-race -timeout=40m`，只在 push 与手动触发时 |
| build | `go build ./cmd/crane`，Ubuntu / macOS / Windows |

本地：

```sh
make test        # 全量
make test-race   # 竞态
make arch        # 模块与依赖门禁
```

Linux 上测试需要 pango、cairo、Noto CJK 与 emoji 字体；缺少时像素探针失败
而不是跳过。

## 2. 界面证据

- `ui.Tester` 走真实布局、输入与绘制。
- `CRANE_SHOTS=1` 把帧写到 `bin/crane/`；只跑相关测试，截图前让动画落定。
- Golden：设置面的 Appearance / Keyboard、深浅两套主题与
  `testdata/golden/` 比较；差异只告警并落 diff PNG，`-update-golden` 重写。
- 双主题对比度与可访问名称有自动断言。
- `CRANE_PERF=1` 打开大仓基准；改热路径时对比前后。
- LSP 测试需要 `gopls`，缺失时跳过。

## 3. 实机

发布前至少在 Linux 与 macOS 上检查：工作台、编辑器、终端、Doctor 与
`--doctor --json` 各形态，终端（pty、粘贴、IME、
分屏、链接、重启）、高分屏与主题切换、文件操作与保存冲突、会话与崩溃恢复、
浮层与键盘路由、打包产物能直接启动。Windows 未纳入发布验证。

## 4. 缺陷分级

| 级别 | 定义 | 响应 |
|---|---|---|
| S1 | 数据丢失、崩溃、错误提交 | 立即修，阻断发布 |
| S2 | 任务无法完成或严重误导 | 当前版本内修，阻断合并 |
| S3 | 视觉 / 文案 / 布局偏差 | 下个版本 |
| S4 | 打磨项 | backlog |

修复 bug 配可复现断言；像素修复配探针或 PNG。

## 5. 已知缺口

- 实机清单未制度化，S1 / S2 证据仍靠人工。
- 冷启动 < 1.5 s 与大仓指标未验证。
- 部分测试按环境 `t.Skip`，需要通过 / 跳过未分类。
- 读屏朗读顺序与公告未审计。
- Windows 终端未作为发布目标验证。