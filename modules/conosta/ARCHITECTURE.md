# Windows console-host 设计谱系 —— 以及 basco 在 ConPTY 领域怎么挖性能

本文对比四种 Windows "console host" 实现：内置 **conhost**、Microsoft Terminal 的 **OpenConsole**、优化过的单线程 **corehost**、以及 basco 的进程内 **Pipeless**（现类型 `pipelessSession` + `pipelessDriver`）。然后梳理 Windows ConPTY 设计空间里能挖的性能杠杆，以及每个 host 能不能下嘴。本文是 `docs/basco-roadmap.md`（动机/计划）的伴生文档，配合本包内 `pipelessSession`/`pipelessDriver` 代码读。

> **状态：Pipeless 路径已可运行**——非 sidecar 模式（即 in-proc conhost 引擎 `pipelessDriver`）现在在 Win11 上正常跑通端到端 shell，说明 in-process ConPTY 大方向没问题；sidecar（`sidecar.go` spawn `corehost.exe`）仍是兼容/稳妥的并存路径。**两者是正交设计**（spawned conhost vs 进程内 conhost），不是取代关系。corehost 是 Pipeless 的参考实现，sidecar 是同一个 corehost 作为子进程跑的样子。

---

## 1. 四个 host 速览

| | **conhost.exe**（内置） | **OpenConsole** | **corehost** | **Pipeless**（basco `pipelessSession`） |
|---|---|---|---|---|
| 谱系 | OS console host，per-session，CSRSS/ConDrv 时代 | MS Terminal 的开源重写；**ConPTY 是在这加的** | OpenConsole 谱系的单线程清整优化（`上游 orehost 仓`） | corehost ConPTY runtime 的 Go 移植，**跑在 host 进程里，不是子进程** |
| 进程拓扑 | conhost 是 ConDrv per-session 拉起的**独立进程** | 独立进程；`--headless --server H --signal S` 是 ConPTY 变体 | 独立进程（3 模式：classic-conhost / defterm-COM-handoff / ConPTY `--headless`） | **没有独立 conhost**：引擎在 basco 进程内以 goroutine 形式跑 |
| conhost↔frontend 的线 | CSRSS/condrv 内核边界（不是 VT——直接 console API + 屏幕读） | **一对 VT 管道**（input+output pipe）+ OpenConsole 与 terminal app 之间，外加一根 **signal pipe** | 跟 OpenConsole 同一套三管道（libconpty 开的） | **没了**——三管道被三个 Go channel (`chanTransport` 的 `out`/`in`/`sig`) 替代，conhost goroutine 与 basco 自己的 frontend/renderer 直接对话 |
| 每轮 IOCTL 次数 | n/a（CSRSS RPC） | conhost 把 completion piggy-back 进下一次 `IOCTL_READ_IO` 的 lpInBuffer——**1 IOCTL/轮** | **1 IOCTL/轮**（io_loop 双缓冲 `msgA/msgB` + 把 `prev_done->complete` 顺车带过去） | **1 IOCTL/轮**（两块堆上 `ioMsg` 轮换，所有 body 回复都顺车 `readIO(prev)`；parked 回复仍显式 completeIO，批 25） |
| 同步模型 | CSRSS 内核中介 | 线程池 + console state 加锁 | **单主线程、零锁**——一个状态机（corehost 的招牌属性） | 3 goroutine（reader / dispatcher / ctrl worker — input 与 signal 都进 dispatcher select）+ manual-reset `InputAvailableEvent` + chans |
| VT 输出批量化 | n/a | 逐行 render + flush | 64 KiB `vt_output_buffer` 阈值 + 在 IO 边界 + idle tick flush | **64 KiB sink 批量 + `batchPool` 槽位回收（Read 拷出后归还）**；ioMsg body→batch 的 copy 仍在（单 ioMsg 缓冲） |
| 启动成本 | ConDrv 拉 conhost | `CreatePseudoConsole` spawn conhost.exe + 开 3 管道 | libconpty spawn corehost.exe + 3 管道 + inherit-handle-list dance | **零**——basco 自己就是 conhost；唯一子进程是 shell 本身（pwsh/cmd） |

## 2. 各差异的根因

**conhost.exe（内置）。** OS 给 console-windowed 进程配的 console *server*。前 ConPTY 时代：每个 console app 一个 per-session `conhost`，通过 condrv 绑定；terminal 就是 conhost 窗口本身——没有 frontend/conhost 分割，所以 "conhost↔frontend 的线" 就是 CSRSS/condrv 内核边界，没有 VT 管道（app 调 WriteConsole，conhost 直接画到窗口）。最重的 host：per-session 进程 + 每 API 一次 CSRSS RPC。

**OpenConsole。** MS 的重写版，发布为 `OpenConsole.exe`（或较新 build 的内置 `conhost.exe`）。ConPTY（`--headless --server --signal`）是后加的，让一个现代 terminal app（WT、basco 的 sidecar、任何用 `CreatePseudoConsole` 的）能在独立窗口里 host console：conhost 跑 console-API 引擎 + VT serializer，terminal 从 output pipe 读 VT + 往 input pipe 写 keystroke-VT。MS 的 `winconpty.dll` 是客户端 shim：开 `\Device\ConDrv\Server` + `\Reference` + 3 管道 + spawn conhost child。**所有今天的 ConPTY terminal（包括 basco 的 sidecar）跑的就是这套设计。**

**corehost**（`上游 orehost 仓`）。OpenConsole 谱系的单线程清整 + 优化。3 模式（README）：(a) classic-conhost ConDrv 拉起；(b) defterm `IConsoleHandoff`/`ITerminalHandoff3` COM 委派；(c) ConPTY `--headless`，由 `libconpty.dll` 的 `ConptyCreatePseudoConsole` 拉起（`BuildConhostCommandLine` → `--textMeasurement graphemes`）。拓扑上跟 OpenConsole 一样是 spawned conhost——但**它的 perf 属性是参考系**：单主线程无锁、piggy-back completion（1 IOCTL/轮）、双缓冲 `msgA/msgB`（0 alloc/轮）、64 KiB 批量化 `vt_output_buffer`、16 ms idle slice + signal sideband 同循环 poll。README 是本文锚点。

**Pipeless（basco `pipelessSession` + `pipelessDriver`）。** 既不是 OS host 也不是 spawned conhost。它是 MS #13000 spec 定义的 *in-process ConPTY*，用纯 Go 在 basco 进程内实现：basco 自己开 `\Device\ConDrv\Server` + `\Reference`（`OpenConDrvHandle`，跟 sidecar 现在共用的同一 helper），在 goroutine 里跑 ConDrv io-loop（`pipelessDriver.Run`），通过 `api_handlers.go` dispatch L1/L2 console-API 消息（corehost `api_handlers.hpp` 的部分移植），持有自己的 `screenbuf` + `console_state`，双面说 VT（出 `vtparse`/`vtdispatch`，入 `vtinput`），并且——决定性的一步——把 conhost↔frontend 的管道换成 `chanTransport`，三根 Go channel。conhost 进程没了；frontend（basco 的渲染器）跟 conhost 引擎共享一个进程；conhost↔frontend 那根所有别的 host（OpenConsole 和 corehost 也算）都得过的 VT 管道，被 dissolve 成一个内存 channel 接力。**别人都拿不到的赢面：单二进制、无 IPC、terminal renderer 跟 conhost 引擎同进程。**

## 3. 概念命名：Pipeless（已定稿）

代码里今天叫 `pipelessDriver` / `chanTransport` 的东西，概念上就是 MS #13000 意义的 **in-process ConPTY**。借 `wireless`/`serverless`/`headless` 的命名谱系（拿被去掉的那个东西命名），叫 **Pipeless**——关键是把"Pipeless 去掉的是哪根管"讲厚：

> **Pipeless** —— conhost↔frontend 管道被去掉，是因为 conhost 引擎跟 terminal frontend 共享一个进程。每一个曾经是"OS 管道 + 内核 serialize + 进程边界"的接缝，都变成进程内 channel：conhost↔frontend 的 **VT output 管道**（`out` chan）、**键入 input 管道**（`in` chan）、**signal 管道**（`sig` chan）。conhost↔ConDrv 那条边界保留（那是 shell 的 console-API 走的 kernel API，不可拆）；conhost↔frontend 那条边界没了——而这正是别的 host 都没去掉的部分。

这一改让 "Pipeless" 从"chanTransport 这个 trick 很巧妙"升级为 **"conserver 跟 renderer 之间的进程边界被 dissolve 掉；Pipeless = in-process ConPTY"** —— 即 MS #13000 spec 在 basco 里的具体实现，而不是 spawn 一个子进程凑。

**类型名**：`pipelessSession`（门面）与 `pipelessDriver`（引擎），构造为 `newPipelessSession` / `newPipelessDriver`；`Open(&Options{…, Pipeless: true})` 选择该后端。

## 4. Pipeless 架构 review（当前 `pipelessSession`/`pipelessDriver` 实现）

```
basco 进程  ┌──────────────────────────────────────────────────────────┐
(单二进制)  │ PseudoConsole 门面 (pipelessSession) Read/Write/Resize/Close     │
            │   ▲ chanTransport: out / in / sig chan (cap 8) + stop ▼   │
            │   │                                                      │
            │ outputSink    inputQueue ← runInputPump ← Write (vtinput)  │
            │ (mirror →     ▲ SetEvent(InputAvailable, manual-reset)    │
            │  vtdispatch)  │                                          │
            │   ▲           │   runSignalThread ← Resize/Clear (sig)     │
            │   └────────────┼──────────────────────────────────────┐    │
            │                └── pipelessDriver.Run (io-loop goroutine) │   │
            │        readIO → dispatch(CONNECT/CREATE/RAW_W/RAW_R/     │   │
            │                RAW_FLUSH/USER_DEFINED→L1/L2/DISCONNECT) │   │
            │                         → completeIO                     │   │
            └─────────────────────────┬───────────────────────────────┘   │
                                      ▼ \Device\ConDrv\Server              │
────────────────────────────────────────────────────────────────────────────
                  kernel: ConDrv（shell 的 console-API 走这条）
```

**3 个 goroutine：** `ioReader` 独占阻塞的 `IOCTL_READ_IO`（一次只发一个，分发期间绝不重叠，所以 `readInput`/`writeOutput` 不会和它并发）；`pipelessDriver.Run` 是 dispatcher，用 select 同时收 reader 的消息结果、`transport.input` 的键入字节、`transport.signals` 的 Resize/Clear、`shellDone` 与 `stop`，先 flush 再按需发下一次读；`ctrlQueue` 单 worker 串行投递 console control（`user32!ConsoleControl` 可能阻塞数秒，dispatcher 只入队）。`setServerInfo` 仍给 ConDrv 注册 manual-reset `InputAvailableEvent`（驱动侧语义），但 dispatcher 不再等待它——parked `RAW_READ`/`ReadConsole` 是状态而不是阻塞等待，输入/信号/退出任一事件到达即服务。

**`conDrvComm`（comm.go）—— IOCTL seam。** `readIO(prev, msg)` 把上一轮 completion 作为 `lpInBuffer`；io-loop 用两块**堆上** `ioMsg`（bufA/bufB，避免栈移动让 body 指针失效）轮换：本轮分发 msg、下一轮 readIO 填 next，成功后 swap。所有 `Write.Data` 指向 `msg.body` 的回复（CONNECT、ReadConsole、API 读）都能 piggy-back → **1 IOCTL/轮**（`io_loop.hpp:104 read_io_try` 同形）；parked read 的回复仍走显式 `completeIO`。body 跨调用指向 body 的前提是下一轮写另一块缓冲。

**`chanTransport` —— Pipeless 的线。** `out`/`in`/`sig` chan（cap 128/64/8）+ `stop` 门铃，teardown 时先关 `stop`，让呛住的 frontend 不能死锁 io-loop（io-loop 仍能 reach `readIO → DISCONNECT`）。两个 review 点：
- **背压**：`select { case out<-c: case <-stop: }` 意味着 frontend 呛住（chan 满）会**阻塞** `outputSink.flush` → io-loop 卡在 flush，到不了 `readIO` 直到 frontend 把 chan 排空。这是有意的流控；out cap 128 × 64 KiB batch 是延迟上界。
- **batch 归属**：`flush` 把 batch 交给 chan 后立刻从 `batchPool` 借空槽；`Read` 拷出后 `releaseBatch` 归还（超长帧的 leftover 也是拷贝，归还安全）。ioMsg 双缓冲（批 25）已让 body 指针跨轮有效，但 body→batch 的 copy 仍保留：chan 是异步交付，前端可能还没拷走就轮到该缓冲复用。

**`outputSink` —— 64 KiB 批量 flush。** corehost 的 `vt_output_buffer` 攒到 64 KiB 阈值 + 在 IO 边界 + idle tick flush；Pipeless 的 `outputSink` 同样攒批，阈值 + io-loop 每轮顶部 `flush()`。batch 槽位（64 KiB + 16 KiB slack）由 `batchPool` 复用，稳态下不再为每个 batch 重新 grow。

**引擎 scrollback（批 24）。** `screenbuf.History` 在整屏滚动时把离屏行连同 `RowState`（行 flags + OSC 133 exit code）交给 sink；DECSTBM 区滚动和 RI 不记，ED3 只清 history，RIS 清，reflow 顶部溢出也进 history。`conosta.historyStore` 是 1000 行有界环，`HistorySession` 给宿主快照。序列化器只在离屏行自上一帧后**未被修改**时才用 LF 表达滚动（`ScrollDirty`）；一旦批内新写的行被滚出，LF 只能让终端推它手里的批前旧行，整批回退 raw——这是 terminal 侧 scrollback 与引擎 history 一致的前提。

**跟 OpenConsole `ApiSorter.cpp:38-124`（dep/Console/conmsgl1-3.h 为 ABI 源）的覆盖差距。** Pipeless 实现 8/10 L1 + 21/22 L2（`api_handlers.go`；WriteConsoleInput + Read/WriteConsoleOutput + 两 OutputString + Scroll + SetWindowInfo 2026-12-10 接入；余 GenerateCtrlEvent——user32 ConsoleControl 通道待真机）+ 2 個 L3 narrow（GetConsoleWindow/GetConsoleProcessList），响应的 deprecate 位（L1-7 NotifyLastClose / L1-9 MapBitmap、L3 大部分 CONSOLE_API_DEPRECATED 位）以 statusNotImplemented / statusIllegalFunction 回面。剩 L2：GenerateConsoleCtrlEvent、Scroll、SetWindowInfo、Read/WriteConsoleOutput*4…… corehost `api_handlers.hpp` 有 ~56 个 handler）。这些 gap 是 **roadmap 不是墓地**——pipelessDriver 是 in-process ConPTY 产品本身（`winconpty-design.md` 的立项目标），corehost 是补 gap 的参考。grapheme 文本测量同理：corehost 有 `char_width.hpp` + `libunicode` UAX#29 + VS16-emoji-wide + 2-col clamp；Pipeless 没有——**但 basco 的渲染器**（`canvas-terminal.js` drawRow + `getViewportGrapheme`，见 grapheme port）就在同一个进程内，已经做 grapheme-cluster + emoji 宽度，所以宽度侧可以**经进程内边界共享**——corehost 穿不过那条边界。这就是 §5 lever 2 的同进程红利。

## 5. Windows ConPTY 领域的性能杠杆（按量级排序）

每条：**什么** / 谁能下嘴 / 对 Pipeless 的具体收益。

### Lever 1 —— 消掉 conhost↔frontend 管道 · Pipeless only（结构性赢面）
**什么**：conhost↔frontend VT 管道（output+input+signal 三根）的开销 = 一个内核 pipe object + 每方向每帧 `WriteFile`/`ReadFile` 一对 + 进程边界。Pipeless 用 `chanTransport` 替之（slice header 零拷贝交接，conhost↔frontend 这条线上零内核 transition）。
**谁能**：仅 Pipeless——OpenConsole、corehost 都持有真 conhost 子进程 + 真管道。
**对 Pipeless**：每个 conhost→frontend VT frame 一次 chan send，不是 WriteFile+ReadFile 一对。**最大的结构性杠杆、任何 spawned-host 设计都无法复制。**（注：现状已落地，`chanTransport` 已替代三管道。）

### Lever 2 —— renderer 跟 conhost 同进程 · Pipeless only（前沿）
**什么**：每个 spawned-host 都得 serialize console-state 成 VT 字节 → flush out-pipe → terminal parse VT → renderer 画。Pipeless + 渲染器一个进程，conhost→VT→render 就是一次进程内 channel + 一次直画——当 conhost 与 renderer 共享 cell-grid 时，VT serialize/parse 这层在热路径上完全消失。
**谁能**：仅 Pipeless。
**对 Pipeless**：conhost→renderer 这一跳可以**整段绕过 VT 编解码**，直接从 conhost 持有的进程内 `screenbuf` 画。perf + 语义双赢（无往返损失；cursor/attr 永远精确同步）。这是 Embedded-ConHost 的满血形态、别的 host 拿不到。同项目：`winconpty-design.md` Vision V5 把 conhost state bridge 到 basco 渲染器。

**实施多轮 roadmap（cross-domain frontend rearch）**——这是跨 conpty `internal/conpty` + basco frontend (`internal/frontend/` 的 renderer `canvas-terminal.js` + WS-protocol-contract) 的工作，不能一 turn 可成；落 plan 作下一步可接的 to-do：
1. **Go-side snap API**：`screenbuf.Snapshot()` 返 {Char,Attr} 阵列（暴露 cell-grid 给 external 读 — ABI 定型）。
2. **WS proto 加 frame type**：`MessageBinary` 头部加 type-tag（现 VT-bytes / 加 `cell-snapshot`）；opt-in via frontend handshake 探针（`support direct-cell-grid`）。
3. **Frontend 侧**：`canvas-terminal.js`（手写、随包进 basco assets）加 "direct cell-grid mode" renderer 路径——吃 snapshot 直画 cell-grid 而不 feeding 通 vt parser。
4. **Go-side 短路**：snapshot 出口（cell-grid 取自 conhost 的 `screenbuf` mirror）路径上**skip `out` chan 的 VT serialize**（VT encode 在热路径上下线——§5.2 的真 perf win）。
5. **Diff/snapshot hybrid**：全-grid snap 对 cursor-move 一类 small mutation 太贵——VT-delta path + 时刻-强制-grid-realign hybrid。
6. **Performance-measure**：burst-on-burst fps + frame-latency 对比 baseline (VT) 的 lift —— number 立出来 justify the rearch.
**需**：basco 前端 renderer 源码知识（grapheme port 那一域），WS-protocol-contract 扩展——牛角面比 conpty-package 内的几 lever 大。**deferred**（multi-turn，不属本 conpty-perf sepo 线）。

### Lever 3 —— piggy-back completion 进 `IOCTL_READ_IO` · corehost 已有；Pipeless 现成接  ✅（本轮已落地）
**什么**：corehost 把上一轮 completion 作为下一次 `IOCTL_READ_IO` 的 lpInBuffer——一次 IOCTL 既"收下条消息"又"完成上一条"。**Pipeless 已移植同形**（`comm.go` readIO(prev) + `driver.go` submit 闭包按 `Write.Data` 拆分；单 ioMsg 安全前提是 body-bearing 完成同步 submit——成立）。语义基准：`ConDrvDeviceComm.cpp:53-66`。
**谁能**：corehost；OpenConsole 有 contract；Pipeless 直译即可（`io_loop.hpp:104`）。
**对 Pipeless**：内循环 kernel ioctl 数砍半 + 解锁 double-buffer kill（lever 4 配套）。

### Lever 4 —— ioMsg 双缓冲（0 alloc/轮）· corehost 已有；可移植  ✅（已落地）
**什么**：corehost 的 `msgA`/`msgB` toggle 让刚 complete 的 message buffer 留给下轮 piggy-back read——无 per-round alloc。Pipeless 现在也用两块堆上 `ioMsg` 轮换，body 回复可 piggy-back。
**谁能**：corehost。
**对 Pipeless**：双缓冲解决了「带 body 的 completion 不能 piggy-back」；但 **body→batch 的 copy 仍在**：chan 是 io-loop 与前端 Read 之间异步交付，前端可能还没拷走 body，io-loop 已经轮换回该缓冲。要免这层 copy 需要前端归还 body（slot ownership）或同线程渲染。

### Lever 5 —— 64 KiB 批量化 VT output · corehost；可移植  ✅（已落地）
**什么**：corehost `vt_output_buffer` 攒到 64 KiB，IO 边界 + idle tick flush。Pipeless 的 `outputSink` 同样攒批：64 KiB 阈值 + io-loop 每轮顶部 flush，batch 由槽位池回收。
**谁能**：corehost；Pipeless 已移植（buffered out-sink + 64 KiB flush + IO 边界）。
**对 Pipeless**：burst-heavy repaint 下 chan 唤醒次数 + alloc 数双降（bench 444 KB/op → 5 KB/op）。

### Lever 6 —— 单线程无锁状态机 · corehost；收敛候选（非免费）  ✅（Go I/O 模型：reader + select dispatcher）
**什么**：corehost 循环把所有 console-state mutation 串过单线程；`console_state`/`screen_buffer`/`input_buffer` 全不加锁。Pipeless 的 console-state 现在也只由 dispatcher 一个 goroutine 改；阻塞的 `readIO` 由 `ioReader` 独占，信号/输入/退出都进同一个 select。
**谁能**：corehost by design；OpenConsole 加锁（更差）。
**对 Pipeless**：已按 Go 的 I/O 模型收敛（阻塞 syscall 进专用 goroutine，状态机用 select），不再有 signal 线程；保留 `InputAvailableEvent` 只为 ConDrv 驱动侧语义。

### Lever 7 —— 不 spawn conhost 子进程 · Pipeless only（冷启 + footprint）
**什么**：`CreatePseudoConsole`（+ corehost 的 libconpty）每个 PTY tab 都 spawn 一个 conhost 进程——`CreateProcessW` + inh-list 继承 + 一整套 fresh working set。Pipeless 零 conhost fork：唯一子进程是 shell 本身。
**谁能**：仅 Pipeless。
**对 Pipeless**：冷启延迟 + 每 tab 内存 footprint 少一个进程 + 它整套 conhost baseline；随 pane 数线性受益。（现状已落地。）

### 测量钩子（让杠杆有数）
每个 lever 前后，在 Win11 VM 上量（inproc 路径跑得通 → 这些数能采）：每轮 IOCTL 数（目标 2→1）、每轮 alloc 字节（热路径目标 →0）、shell `WriteConsoleW` 到 basco 渲染器画一帧的往返延迟、`cat /etc/bigfile` 下 fps。corehost 的 `perf_diag.hpp` + 16 ms slice 是参考线；Go pprof trace io-loop goroutine 是本地探针。

## 6. 大方向已确认（不是 make-or-break）

inproc 模式（`pipelessDriver`/Pipeless）现已在 Win11 上端到端跑通——这正面回答了之前内心最大的那个问号："Win11 ConDrv 会不会接受一个非 ConDrv-launched 宿主进程的 `setServerInfo`/`readIO`"。**答案：会。** in-process attach 成形，Pipeless 的 conhost 引擎就是 basco 进程本身，shell 的 console-API 由它接。所以 §5 所有 perf 杠杆**全部 in-play、不再 gated 于任何突破性研究**——都是"动手就做"的工程改进。

（早先 `comm.go:105-109`/`driver.go:103-105` 注释里的 errno-1 "Incorrect function" 是 InvestigateTrack-3 阶段写的怀疑注释——`readIO` 把它路到 `readRetry`（throttle + 续跑）而非杀循环，本就是 transient-tolerant 路径，不是硬墙。实测在 Win11 跑通，那个怀疑项就此了结。）

接下来只剩"选哪个杠杆先做"。corehost 的 `defterm` COM-handoff 模式（README:101/113）——一个 non-conhost 进程合法持 `\Server` 句柄的现行先例——仍是后续若要碰更深的 attach 变体（比如 `IConsoleHandoff` 集成、deep defterm 场景）时的参考入口，但当前 in-proc 跑通的 attach 已是 production 形态，无需等它。

## 7. Roadmap（Pipeless）

1. **改名** ✅（本轮已落地）：`drvConsole` → `pipelessConsole`（+ `newDrvConsole` → `newPipelessConsole`），概念名 → 代码库，ARCHITECTURE.md 中文定稿。
2. **Lever 3 §5.3 piggy-back** ✅（已落地）：内循环 IOCTL 砍半；批 25 起 ioMsg 双缓冲让 body 回复也 piggy-back（1 IOCTL/轮）；chan-slot-ownership 由 `batchPool` 落地（Read 拷出后归还），body→batch copy 仍因异步 chan 保留。
3. **Lever 5 批量化 VT 输出** ✅（已落地）：64 KiB sink + 槽位池 + IO 边界 flush。
4. **L2 lever 2 前沿**：conhost↔渲染器共享 cell-grid，VT 编解码从热路径下线。
5. **L1/L2/L3 覆盖补全**：对照 `corehost/api_handlers.hpp` 补 20 L3 + 13 L2 stub，让真 shell 整套 console-API 在进程内被服务。
6. **grapheme 测量**：经同进程渲染器共享（不 port `char_width.hpp` + libunicode）。
7. **Lever 6 收敛** ✅：阻塞读进 `ioReader`，dispatcher 用 select 收消息/输入/signal/退出；console-state 单 goroutine 所有。
8. **Lever 2 deep**：renderer 直接画 conhost 的 screenbuf（零 VT 编解码）——终极形态。

## 8. 参考

- `docs/basco-roadmap.md`：Pipeless 动机 + 分期计划（姊妹文档，配套读）。
- `上游 orehost 仓`：corehost 3 模式 + #13000 锚点 + 单线程 ConPTY runtime。
- `上游 orehost 仓{io_loop.hpp, message_router.hpp, api_router.hpp, api_handlers.hpp, pipe_bridge.hpp, output_buffer.hpp, pending_io_state.hpp, screen_buffer_row.hpp, char_width.hpp, signal.cpp}`：Pipeless 移植的参考实现。
- `上游 orehost 仓`：`OpenConDrvHandle` / `CreatePseudoConsoleImpl` / `BuildConhostCommandLine`（sidecar 复用的 spawn 路径 + 跨两个 backend 共用的 handle-open helper）。
- MS #13000 In-process ConPTY spec（corehost README:12 又引用）。
- grapheme renderer port + [[basco-winconpty-input-fix]]：basco grapheme renderer（进程内宽度测量搭档）+ inproc saga 一段——本文把它正名为"已跑通的铺路、不是死结"。
