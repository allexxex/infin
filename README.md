<p align="center"><img src="assets/infin.svg" width="84" alt=""></p>
<h1 align="center">infin</h1>

<p align="center">
  <a href="#按平台下载"><strong>按平台下载</strong></a>　·
  <a href="https://allexxex.github.io/infin/">项目官网</a>　·
  <a href="https://allexxex.github.io/infin/wiki/"><strong>配置 Wiki</strong></a>　·
  <a href="https://allexxex.github.io/infin/generator/"><strong>在线导入器</strong></a>
</p>

<p align="center">基于 sing-box 的代理客户端。用订阅管理节点，用策略文件配置分流，让 Smart 按站点和协议选择线路。</p>

**Windows x64 试用版 0.3.28** · [下载免安装包与校验清单](https://github.com/allexxex/infin/releases/tag/v0.3.28) · [更新日志](docs/0.3.28.md)
修复部分 VMess 连接失败，支持连续点测、4 路并发测速及首响和复用延迟分开显示。下方稳定版下载保持不变。

> [!WARNING]
> **客户端升级到 0.3.18，请先手动更新一次。** 保存配置并将加密备份导出到应用目录外，确认备份和密码可用。Android 0.3.17 官方包直接覆盖安装，**无需卸载**。Android 0.3.16 及更早的不同签名包，请先备份、再卸载旧版，安装后恢复备份。 [分平台升级步骤](docs/0.3.18.md) · [公开构建](https://github.com/allexxex/infin/actions/runs/51810193200)

> [!IMPORTANT]
> **用途声明与免责声明**
>
> Infin 是开源网络配置工具，用于管理用户自行配置且有权使用的网络连接。本项目不面向中国大陆提供「翻墙」业务，不提供、销售或代购代理节点、账号、订阅或跨境网络接入服务。
>
> 请遵守使用地适用的法律法规及相关网络服务条款，不得使用本项目从事违法活动。第三方节点和订阅不由本项目运营或担保。

## 按平台下载

**有桌面的电脑**选客户端。**无桌面的 Linux 服务器**选 Server，内含增强内核，可通过 SSH 隧道在浏览器里管理。两个版本独立更新。

| 设备 | 下载 | 安装和更新 |
| --- | --- | --- |
| Windows x64 | [免安装 ZIP](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-0.3.18-windows-x64-portable.zip) · [安装版 MSI](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-0.3.18-windows-x64.msi) | [Windows 指南](docs/Windows.md) |
| macOS 13+ | [通用 ZIP](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-0.3.18-macos-universal.zip) | [Apple 芯片与 Intel](platforms/desktop/macos/README.md) |
| Android 10+ | [通用 APK](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-android-universal-preview.apk) · [ARM64](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-android-arm64-v8a-preview.apk) | [其他架构与签名迁移](platforms/android/README.md) |
| Linux 桌面 | [amd64](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-desktop-linux-amd64.tar.gz) · [arm64](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-desktop-linux-arm64.tar.gz) · [armv7](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-desktop-linux-armv7.tar.gz) | [桌面与命令行](TUTORIAL-zh-CN.md#其他平台) |
| **Linux Server** | [amd64](https://github.com/allexxex/infin/releases/download/server-v0.3.24/infin-server-linux-amd64.tar.gz) · [arm64](https://github.com/allexxex/infin/releases/download/server-v0.3.24/infin-server-linux-arm64.tar.gz) | [Web 控制台与 SSH](platforms/server/README.md) |
| OpenWrt 24.10 | [IPK 和配套组件](https://github.com/allexxex/infin/releases/tag/v0.3.18) | [路由器指南](platforms/openwrt/README.md) |
| iPhone、iPad、Apple TV | [未签名预览版 0.3.18 R1](https://github.com/allexxex/infin/releases/tag/ios-v0.3.18-r1) | [自行签名](docs/ios-0.3.18-r1.md)，未上真机验证 |

**版本与校验**　[客户端 v0.3.18](https://github.com/allexxex/infin/releases/tag/v0.3.18) · [Server v0.3.24](https://github.com/allexxex/infin/releases/tag/server-v0.3.24) · [全部历史版本](https://github.com/allexxex/infin/releases)

在对应发布页查看 SHA-256 清单。Server 从 0.3.23 起默认自动更新，切换时会短暂断开连接。

<picture>
  <source media="(prefers-color-scheme: light)" srcset="预览/windows-light.png">
  <img src="预览/windows-dark.png" alt="infin Windows 概览。可直接开启系统代理或 TUN 模式，切换规则、全局和直连，查看流量与活跃连接。">
</picture>

**v0.3.18 更新**　新增各平台应用更新入口。默认每日检查 GitHub，安装前需确认。Apple 移动端和电视端提供版本提醒和签名指引。[更新日志](docs/0.3.18.md) · [Smart 出口筛选](docs/0.3.16.md) · [网页导入教程](docs/WebImport.md)

## 第一次使用

Mac 用户请解压通用 ZIP，将 `infin.app` 移入「应用程序」。应用使用临时签名，未经 Apple 公证。

Windows 版支持 Windows 10 22H2 和 Windows 11 x64，需要 WebView2 Runtime。两个包都含增强内核和可选的 TUN 服务，均未签名。下载后请核对 [SHA-256 清单](https://github.com/allexxex/infin/releases/download/v0.3.18/SHA256SUMS.txt)。

1. **打开客户端。** Mac 从「应用程序」启动。Windows 免安装版完整解压后双击 `infin.exe`，安装版运行 MSI 后从开始菜单打开。任选一种即可。
2. **添加订阅。** 在「订阅」粘贴 HTTPS 地址、导入文件或手动输入。支持 Clash 和 Shadowrocket 等常见格式，只提取支持的节点，保留本机策略、路由规则和 DNS。
3. **连接并核对出口。** 在「概览」打开「系统代理」，或选择「TUN 模式」接管更多应用。两者互斥，开关点亮即开始运行。访问一个网站，在「连接」查看这次请求实际走的线路。

首次使用 TUN 可按提示安装服务，授权一次后即可用普通权限开关。Windows 严格路由仍需管理员权限。Mac 从试用版升级后，请在新应用「∞ → TUN 服务」修复一次本机服务。只给单个应用使用时，可在「设置 → 网络设置」选择「仅运行本机端口」。

## 从网页导入完整配置

在「订阅 → 网页导入」点「开启网页唤起」，再点网站上的「导入到 infin」。核对来源后，可预览并导入节点、策略组、路由规则和 DNS。原策略文件和独立订阅都会保留。也可以直接在该窗口粘贴配置地址。

站点作者可使用 `infin://import?url=编码后的HTTPS地址&name=文件名`。请参考[网页按钮代码与配置教程](docs/WebImport.md)和[完整配置示例](docs/web-import.conf)。

## 选路与分流

| 想做什么 | 操作 |
| --- | --- |
| 看 Smart 选了哪条线路 | 在「策略组 → 选路实况」查看最近成功和近期常用的线路。不同站点可能走不同出口。 |
| 固定节点或测速 | 在 Smart 组的「组内线路」点节点名，确认切到手动选择。可以单测延迟、一键测速，右键可选更多方式。 |
| 换一整套规则 | 在「策略组 → 策略配置」导入或新建文件。多份文件可共存，每次启用一份，订阅独立保留。 |
| 让连接按顺序经过多个节点 | 在「策略组 → 链式代理」选择入口和出口，可添加中转节点，应用后可整链测速。 |
| 只固定入口或出口 | [任选一端使用 Smart](docs/Policy.md#让-smart-自动选择入口或出口)，例如 `Relay = chain, Smart, JP-01` 可固定出口。 |
| 全部流量使用同一个组 | 定义 `Global` 组，在「概览」切到全局模式。切回规则模式后恢复分流。 |
| 让规则适应节点改名 | 用 `REGEX(日本\|新加坡)` 按节点名筛选候选。订阅更新导致指定节点缺失或正则无匹配时，会提示受影响的规则并保留原订阅。 |

[策略文件示例](docs/Windows.md#按站点和节点名称分流) · [TUN、DNS 与局域网共享](docs/Windows.md#tundns-和局域网共享) · [常见问题](docs/Windows.md#常见问题)

## 策略文件怎么写

先添加订阅，再到「策略组 → 策略配置 → 新建配置」，粘贴下方内容，点「检查」后「保存并启用」。也可以直接[下载入门配置](https://raw.githubusercontent.com/allexxex/infin/v0.3.18/docs/policy.conf)后用「文件导入」。

```ini
[Proxy Group]
Smart = smart, include-all-proxies=true
Global = select, include-all-proxies=true

[Rule]
RULE-SET,LAN,DIRECT,no-resolve
FINAL,Smart
```

`[Proxy Group]` 定义选路方式。规则模式按 `[Rule]` 从上到下匹配，上例让局域网直连，其余流量由 `FINAL,Smart` 交给 Smart。全局模式直接用 `Global`，可以手选节点。

想让某个网站走两跳，在 `[Proxy Group]` 中加 `Relay = chain, HK-01, JP-01`，把两个名字换成实际节点名。在 `FINAL` 前加 `DOMAIN-SUFFIX,example.org,Relay`，该网站和子域名就会按这个顺序走两跳。

[完整写法与排错](docs/Policy.md) · [按节点名筛选地区](docs/Policy.md#按节点名筛选地区) · [链式代理示例](docs/Policy.md#链式代理)

## 更新与迁移

[各平台应用更新指南](docs/AppUpdates.md)列出了各平台更新入口和安装条件。客户端更新只在确认后安装。升级前请保存编辑，并在应用目录外保留一份加密备份。

- **Windows 从 v0.3.5 或更早版本升级**　先在「设置 → 安全与备份」导出加密备份，再按原安装方式手动升级一次。若提示「infin 已在运行」，等可以断开连接时从旧版托盘选择「停止并退出」，再点「重试」。
- **Windows 从 v0.3.6 起**　「设置 → 应用更新」默认每天检查 GitHub 稳定版。选择「一键更新」并确认后才会下载。重启会断开当前连接，已保存的配置、订阅和策略会保留。[查看更新和备份说明](docs/Windows.md#更新与迁移)
- **Mac**　先手动换成 0.3.18 通用版。此后在「∞ → 检查 infin 应用更新」确认下载、替换和重启。需要可写的应用目录。
- **换电脑或 Windows 账户**　用「安全与备份」导出并恢复加密备份。免安装版的配置也保存在用户账户下，只复制程序目录无法迁移订阅。

请勿在公开 Issue 中附上订阅链接、二维码、令牌或含明文凭据的运行方案。

## 文档与构建

- [其他平台安装教程](TUTORIAL-zh-CN.md) · [独立控制台](控制台使用.md) · [Linux CLI](cli/README.md) · [OpenWrt](platforms/openwrt/README.md)
- [Smart 代理链与测速（v0.2.4）](docs/Smart-0.2.4.md) · [跨网互联](docs/跨网互联.md) · [HTTPS 调试](docs/HTTPS调试.md)
- [下载与 SHA-256](下载与验收.html) · [多平台公开构建](https://github.com/allexxex/infin/actions/workflows/windows-release.yml) · [构建说明](BUILD-zh-CN.md) · [验收范围](ACCEPTANCE-zh-CN.md)
- [infin 源码](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-0.3.18-source.zip) · [sing-box 上游归档](https://github.com/allexxex/infin/releases/download/v0.3.18/sing-box-1.14.9-source.tar.gz)

## 许可

除另有标注外，infin 原创代码采用 [MIT 许可证](LICENSE)。已标注其他许可的文件沿用原许可。修改版 sing-box 及其派生部分沿用 GPL-3.0-or-later。第三方组件与资源的许可见[第三方声明](third-party/THIRD-PARTY.md)。
