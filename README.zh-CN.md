# HugeSCM - 基于云的下一代版本控制系统

[![license badge](https://img.shields.io/github/license/antgroup/hugescm.svg)](LICENSE)
[![Master Branch Status](https://github.com/antgroup/hugescm/workflows/CI/badge.svg)](https://github.com/antgroup/hugescm/actions)
[![Latest Release Downloads](https://img.shields.io/github/downloads/antgroup/hugescm/latest/total.svg)](https://github.com/antgroup/hugescm/releases/latest)
[![Total Downloads](https://img.shields.io/github/downloads/antgroup/hugescm/total.svg)](https://github.com/antgroup/hugescm/releases)
[![Version](https://img.shields.io/github/v/release/antgroup/hugescm)](https://github.com/antgroup/hugescm/releases/latest)

[English](./README.md)

## 概述

HugeSCM（内部代号 zeta）是一种云原生版本控制系统，专为大规模存储库设计。通过将元数据与文件数据分离，克服了 Git 和 SVN 等传统版本控制系统的存储和传输限制。特别适合 AI 模型开发、游戏开发和单一大库场景。

主要特性：

+ **数据分离**：元数据存储在分布式数据库中，文件内容存储在对象存储中
+ **高效协议**：优化传输减少带宽和时间成本
+ **Fragment 对象**：高效处理大型二进制文件（AI 模型、依赖等）

基于 Git 的设计原则，但没有其历史约束。

## 使用场景

### AI 模型开发
- 存储 checkpoint 文件（几十到几百 GB）
- 模型版本管理和增量更新
- 多团队协作

### 游戏开发
- 大型二进制资源管理
- 美术资源版本控制

### 数据集存储
- 大规模数据集版本管理
- 数据标注协作

## 文档

### 设计与架构

| 文档 | 描述 |
|------|------|
| [设计哲学](./docs/design.md) | HugeSCM 核心设计理念、架构概述、与 Git 的差异 |
| [对象格式](./docs/object-format.md) | Blob、Tree、Commit、Fragments 等对象的二进制格式 |
| [打包格式](./docs/pack-format.md) | 对象打包机制和索引格式 |
| [传输协议](./docs/protocol.md) | HTTP/SSH 协议、授权、元数据和文件传输 |
| [版本协商](./docs/version-negotiation.md) | 基线管理、checkout、pull、push 工作流 |

### 配置参考

| 文档 | 描述 |
|------|------|
| [配置文件](./docs/config.md) | 支持的配置选项和环境变量 |

### 功能指南

| 文档 | 描述 |
|------|------|
| [分支切换](./docs/switch.md) | switch 命令详解，切换分支和提交 |
| [暂存功能](./docs/stash.md) | stash 命令，临时保存工作进度 |
| [稀疏检出](./docs/sparse-checkout.md) | 按需检出指定目录 |
| [Pull 策略](./docs/pull-strategy.md) | merge、rebase、fast-forward 策略详解 |

### 高级特性

| 文档 | 描述 |
|------|------|
| [CDC 分片](./docs/cdc.md) | Content-Defined Chunking 实现原理和配置 |
| [hot 命令](./docs/hot.md) | Git 存储库维护工具，用于清理、迁移和优化 |
| [status 大文件性能](./docs/status-perf-large-file.md) | status/add 在大文件场景下的性能优化方案 |

### 桌面客户端

| 文档 | 描述 |
|------|------|
| [Serow](./docs/desktop/README.md) | 面向 HugeSCM 大型仓库的提交与审阅工作台（实验性） |

## 构建

安装最新版本的 Golang 后，开发者可以使用 [bali](https://github.com/balibuild/bali)（构建打包工具）构建 HugeSCM 客户端。

```sh
bali -T windows
# create rpm,deb,tar,sh pack
bali -T linux -A amd64 --pack='rpm,deb,tar,sh'
```

bali 构建工具可以制作 `zip`、`deb`、`tar`、`rpm`、`sh (STGZ)` 压缩/安装包。

### Windows 安装包

我们提供了 Inno Setup 脚本，可以使用 Docker + wine 在没有 Windows 的环境下生成安装包：

```shell
docker run --rm -i -v "$TOPLEVEL:/work" amake/innosetup xxxxx.iss
```

运行之前，需要先构建 Windows 二进制：`bali --target=windows --arch=amd64`。

> 注意：在搭载 Apple Silicon 芯片的 macOS 上，可以使用 OrbStack 开启 Rosetta 运行该镜像。

## 使用

用户可以运行 `zeta -h` 查看 zeta 所有命令，并运行 `zeta ${command} -h` 查看命令详细帮助。我们尽量让 git 用户容易上手 zeta，同时也会对一些命令进行增强。例如，很多 zeta 命令支持 `--json` 将输出格式化为 json，方便各种工具集成。

### 配置

```shell
zeta config --global user.email 'zeta@example.io'
zeta config --global user.name 'Example User'
```

### 检出存储库

使用 git 获取远程存储库的操作叫 `clone`（或 `fetch`）。在 zeta 中，我们使用 `checkout`，缩写为 `co`。以下是检出一个存储库：

```shell
zeta co http://zeta.example.io/group/repo xh1
zeta co http://zeta.example.io/group/repo xh1 -s dir1
```

### 跟踪和提交

我们实现了 git 风格的 `status`、`add`、`commit` 命令，除了交互模式外基本可用。使用 `-h` 查看帮助。在正确配置的系统中，zeta 会显示对应的语言版本。

```shell
echo "hello world" > helloworld.txt
zeta add helloworld.txt
zeta commit -m "Hello world"
```

### 推送和拉取

```shell
zeta push
zeta pull
```

## 特性

### 下载加速

通过 `core.accelerator` 或 `ZETA_CORE_ACCELERATOR` 环境变量支持 `direct`、`dragonfly` 和 `aria2` 加速器。

| 加速器 | 描述 |
| :---: | --- |
| `direct` | 通过签名 URL 直接从 OSS 下载（AI 场景推荐） |
| `dragonfly` | 使用 dragonfly 集群进行 P2P 加速 |
| `aria2` | 使用 aria2c 进行多线程下载 |

```shell
zeta config --global core.accelerator direct
zeta config --global core.concurrenttransfers 8  # 并行下载 (1-50)
```

### 逐一检出

逐个检出文件并立即释放 blob 对象，为大型存储库节省 **60%+** 磁盘空间。

```shell
zeta co http://zeta.example.io/zeta-poc-test/zeta-poc-test --one
```

![](./docs/images/one-by-one.png)

### 按需获取

需要时自动下载缺失对象（如 `zeta cat`、merge）。使用 `ZETA_CORE_PROMISOR=0` 禁用。

### 稀疏检出

稀疏检出允许用户只检出特定目录而非整个存储库，这对大型存储库特别有用：

```shell
# 检出特定目录
zeta co http://zeta.example.io/group/repo myrepo -s src/core -s src/utils
```

### 检出单个文件

在 zeta 中，可以通过在 checkout 过程中添加 `--limit=0` 来检出单个文件，这会排除所有非空文件。然后使用 `zeta checkout -- path` 检出特定文件。

```shell
zeta co http://zeta.example.io/zeta-poc-test/zeta-poc-test --limit=0 z2
zeta checkout -- dev6.bin
```

### 更新部分文件

有些用户可能只想修改特定文件，可以使用**检出单个文件**检出所需文件，然后进行修改：

```shell
zeta add test1/2.txt
zeta commit -m "XXX"
zeta push
```

### Pull 策略

HugeSCM 支持三种 pull 策略：
- **merge** - 创建合并提交（默认）
- **rebase** - 将本地提交变基到远程之上
- **fast-forward only** - 只允许快进合并

```shell
zeta pull                    # merge 策略（默认）
zeta pull --rebase           # rebase 策略
zeta pull --ff-only          # 仅快进
```

### 暂存（Stash）

Stash 允许临时保存工作进度：

```shell
zeta stash                   # 暂存所有更改
zeta stash save "WIP: feature"  # 带消息暂存
zeta stash list              # 列出所有暂存
zeta stash pop               # 应用并删除最新暂存
```

### 切换分支

在分支或提交之间切换：

```shell
zeta switch feature          # 切换到分支
zeta switch -c new-feature   # 创建并切换到新分支
zeta switch abc123           # 切换到特定提交
```

### 从 Git 迁移存储库到 HugeSCM

```shell
zeta-mc https://github.com/antgroup/hugescm.git hugescm-dev
```

## CDC（内容定义分片）

HugeSCM 引入 CDC 来高效处理大文件。与传统的固定大小分片不同，CDC 根据内容确定分片边界，实现更好的去重效果：

| 场景 | 固定分片 | CDC 分片 |
|------|---------|---------|
| 本地修改 | 后续所有分片都改变 | 只有 1-2 个分片改变 |
| 增量同步 | 传输完整文件 | 只传输改变的分片 |
| 去重效果 | 低 | 高 |

在配置中启用 CDC：

```toml
[fragment]
threshold = "1GB"      # 文件大小阈值，超过此值才进行分片
size = "4m"            # 目标分片大小（CDC 和固定分片共用，AI 场景推荐 4MB）
enable_cdc = true      # 启用 CDC 分片
```

## 与 Git 对比

| 特性 | Git | HugeSCM |
|------|-----|---------|
| 架构 | 分布式 | 集中式 |
| 克隆方式 | 完整克隆 | 按需检出 |
| 哈希算法 | SHA-1/SHA-256 | BLAKE3 |
| 大文件支持 | Git LFS | 内置 Fragments |
| 数据存储 | 本地文件系统 | DB + OSS |

### 命令对比

| Git 命令 | HugeSCM 命令 | 描述 |
|----------|--------------|------|
| `git clone` | `zeta checkout` (co) | 检出存储库，非完整克隆 |
| `git fetch` | `zeta pull --fetch` | 仅获取数据 |
| `git pull` | `zeta pull` | 拉取并合并 |
| `git switch` | `zeta switch` | 切换分支 |

## 附加工具 - hot 命令

`hot` 是 Git 存储库维护工具，用于清理、迁移和优化 Git 存储库。

### 常见用例

| 任务 | 命令 |
|------|------|
| 查找大文件 | `hot size` / `hot smart -L20m` |
| 删除敏感数据 | `hot remove path/to/secret.txt --prune` |
| 迁移 SHA1 → SHA256 | `hot mc https://github.com/user/repo.git` |
| 清理过时引用 | `hot prune-refs "feature/deprecated-"` |
| 线性化历史 | `hot unbranch --confirm` |
| 检查对象 | `hot cat HEAD --json` |

详见 [docs/hot.md](./docs/hot.md)。

## 许可证

Apache License Version 2.0, 详见 [LICENSE](LICENSE)
