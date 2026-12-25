# Codex 代理开关

**下载最新版**　[Windows x64（EXE）](https://github.com/Nameplate/CodexProxySource/releases/latest/download/CodexProxy.exe)　·　[macOS Apple 芯片（ZIP）](https://github.com/Nameplate/CodexProxySource/releases/latest/download/CodexProxy-macOS-arm64.zip)　·　[版本说明](https://github.com/Nameplate/CodexProxySource/releases/latest)　·　[MIT 许可](#版权与使用许可)

Codex Proxy 是一款适用于 Windows 和 macOS 的桌面工具。它可以切换 Codex 的「跟随系统代理」选项，检查 HTTP 访问和 WebSocket 握手，并统计最近的重连情况。

工具只修改 Codex 的 `features.respect_system_proxy` 配置项，不会更改系统代理设置，也不提供代理服务。需要使用代理时，请先启动代理客户端并配置好系统代理。

## 快速上手

先安装并登录官方 Codex。如果只有源码，请先按[打包说明](#打包说明)生成应用。切换代理需要 Codex 支持 `respect_system_proxy`，连接诊断需要支持 `codex doctor --network-only --json`。

| 平台 | 运行方式 |
| --- | --- |
| Windows x64 | 确认已安装 .NET Framework 4.8，双击 `CodexProxy.exe`。 |
| macOS 12.0 及以上，Apple 芯片 | 解压 `CodexProxy-macOS-arm64.zip`，打开其中的 `CodexProxy.app`。当前构建不包含 Intel 版本。 |

1. 打开「Codex 代理开关」，核对窗口中显示的系统代理状态。刚换过代理或修改过配置时，点击右上角的「刷新设置」。
2. 打开或关闭「跟随系统代理」。看到「已保存」后，**完全退出并重新打开 Codex**，让设置生效。
3. 点击「检查连接」，查看 HTTP 和 WebSocket 的结果及处理建议。检查过程中再次点击同一按钮可取消。
4. 如果 Codex 反复重连，勾选「统计近 15 分钟重连」，查看重试次数和回退到 HTTP 的次数。需要分享结果时，点击「复制摘要」。

## 如何看诊断结果

| 现象 | 建议 |
| --- | --- |
| 未找到 Codex | Windows 上先启动官方桌面端，再点「刷新设置」。macOS 上请将官方应用放入「应用程序」文件夹，或安装带有有效官方签名的 arm64 命令行工具。 |
| 本机端口未监听 | 确认代理客户端正在运行，核对系统代理端口和客户端的监听端口。仅识别到本机回环代理时才检查端口。 |
| HTTP 可达，WebSocket 握手失败 | 检查代理分流规则和网关是否允许 WebSocket 协议升级。 |
| 握手成功，但仍频繁重连 | 握手成功只说明本次连接已建立。结合重连统计，检查代理或网关的长连接超时设置。 |
| 日志不可用 | 检查当前 Codex 配置目录中是否有 `logs_2.sqlite`。无法读取日志时，不能据此判断重连次数为零。 |

重连统计按需只读查询本地日志，覆盖当前配置目录下的**所有会话**。复制的摘要包含 Codex 版本、检查时间、代理状态、连接结果、处理建议和已启用的统计，不含账号、代理地址或日志原文。

## 配置与备份

默认配置文件在 Windows 上为 `%USERPROFILE%\.codex\config.toml`，在 macOS 上为 `~/.codex/config.toml`。如设置了 `CODEX_HOME`，请使用绝对路径，并确保工具和 Codex 使用同一目录。

工具先在临时副本中调用 Codex 校验配置。替换已有配置时，上一版保存在同目录的 `config.toml.proxy-switch.bak`，后续保存会更新这份备份。若提示配置已被其他程序修改，请先刷新，再确认开关状态。

## 打包说明

从仓库下载并解压完整源码，或克隆仓库。以下命令均在仓库根目录执行。**单独打包**的产物位于根目录，**同时打包两端**的产物位于 `dist/`。

### Windows x64

在 64 位 Windows 上使用 Windows PowerShell 和 .NET Framework 4.8 自带的 C# 编译器。仅打包 Windows 版无需安装 Python 或 Go。

```powershell
powershell.exe -NoProfile -File .\build.ps1 -Target windows
```

生成 `CodexProxy.exe`。

### macOS arm64

准备 Python 3.9 或更高版本、Go 1.25 或更高版本，并确保命令行能找到 `go`。首次构建需要下载 Go 依赖，构建缓存位于 `.build/`。

**在 macOS 上打包**时，脚本使用系统自带的 `codesign` 签名并验证。

```bash
python3 build.py --target macos
```

**在 Windows 上交叉打包**时，脚本会自动下载并校验 `rcodesign`。已有该工具时，可在命令末尾加上 `-RCodesign` 和可执行文件的绝对路径。

```powershell
powershell.exe -NoProfile -File .\build.ps1 -Target macos
```

两种方式都生成 `CodexProxy-macOS-arm64.zip`。应用使用临时签名（ad hoc），未使用 Developer ID 签名，也未经过 Apple 公证。

### 在 Windows 上同时打包两端

在同一台 Windows 电脑上准备好 .NET Framework 4.8、Python 3.9+ 和 Go 1.25+，双击仓库根目录的 `一键打包.cmd`，或在 PowerShell 中运行以下命令。

```powershell
powershell.exe -NoProfile -File .\build.ps1 -Target all
```

构建成功后，两个文件分别位于 `dist/CodexProxy.exe` 和 `dist/CodexProxy-macOS-arm64.zip`。

## 版权与使用许可

版权所有 © 2026 [Nameplate](https://github.com/Nameplate)。本项目独立开发，与 OpenAI 无隶属关系。

本项目的原创代码和文档采用 [MIT 许可证](LICENSE)。你可以使用、复制、修改、分发和商用。分发软件副本或其中的实质性部分时，须保留版权声明和许可声明。软件按原样提供，不附带任何担保。

第三方组件沿用各自的许可证。macOS 应用包的 `Contents/Resources/` 目录中附有 Go（BSD-3-Clause）和 purego（Apache-2.0）的许可文本，文件名分别为 `Go-LICENSE.txt` 和 `Purego-LICENSE.txt`。
