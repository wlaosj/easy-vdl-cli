# Easy-VDL CLI (`evdl`)

**Easy-VDL 官方跨平台命令行工具（零外部依赖 Go 实现）**

支持在终端或 AI Agent 工作流中直接操控你的 [Easy-VDL](https://github.com/wlaosj/easy-vdl-docker) 私有媒体服务：一键解析下载、短 ID 拉取原文件与图集、订阅与直播监控全参数管理、关键帧抽帧与直链获取，并内嵌离线 AI 手册 `evdl skill`。

[![Easy-VDL Docker](https://img.shields.io/badge/Server-easynashub%2Feasy--vdl-2496ED?style=flat-square)](https://hub.docker.com/r/easynashub/easy-vdl)
[![Go](https://img.shields.io/badge/Go-Zero%20Dependency-00ADD8?style=flat-square)](https://go.dev/)
[![Platforms](https://img.shields.io/badge/Platforms-macOS%20%7C%20Linux%20%7C%20Windows-0F172A?style=flat-square)](https://easy.921217.xyz/downloads/easy_vdl/cli/)

---

## 一键安装

### macOS / Linux（免 `sudo`）

```bash
curl -fsSL https://easy.921217.xyz/downloads/easy_vdl/cli/install.sh | bash
```

### Windows（PowerShell）

```powershell
irm https://easy.921217.xyz/downloads/easy_vdl/cli/install.ps1 | iex
```

### 从源码编译

```bash
go build -ldflags="-X main.cliVersion=0.2.9" -o evdl .
# 或交叉编译 5 端（macOS arm64/amd64、Linux amd64/arm64、Windows amd64）
./build_cli.sh 0.2.9
```

---

## 快速上手

```bash
# 1. 登录你的 Easy-VDL 服务端（推荐使用网页端签发的 API Token）
evdl login --server http://<你的服务地址>:888 --token <API_TOKEN>

# 2. 查看帮助与版本
evdl --help
evdl version

# 3. 导出内置离线 AI Agent 使用手册（支持直接喂给 Cursor / Claude / Gemini 等）
evdl skill
```

完整命令契约与 AI Agent 接入指南请参阅 [`SKILL.md`](./SKILL.md)。

---

## 核心能力

- **全平台智能解析与下载**：支持分享文案自动提取链接并提交任务，对齐 Web/移动端分流逻辑。
- **按短 ID 拉取资产**：`evdl pull <完整ID或8位短ID>` 直接将视频、音频原文件或图集 ZIP 拉取到本地。
- **视频订阅管理**：支持 `list / add / delete / check / sync / retry / videos / download / pull / config`。
- **直播监控与录播**：支持 `status / list / add / delete / refresh / start / stop / records / pull / config`（覆盖画质、弹幕、分段、定时窗等全量参数）。
- **抽帧与直链**：支持 `evdl snapshot`（`snap`）与 `evdl stream-url`，兼容下载任务与历史录播短 ID。
- **自升级**：支持校验并平滑升级至最新预编译发行版。

---

## 相关链接

- **Easy-VDL Docker 部署文档与反馈**：https://github.com/wlaosj/easy-vdl-docker
- **Docker Hub 官方镜像**：https://hub.docker.com/r/easynashub/easy-vdl (`easynashub/easy-vdl:latest`)

---

## 合规说明

`evdl` 为 Easy-VDL 的通用 HTTP 命令行客户端，仅用于连接用户自行部署的私有 Easy-VDL 实例。请遵守所在地法律法规与相关平台服务条款，妥善保管 API Token。
