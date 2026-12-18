# infin

基于 sing-box 的跨平台代理客户端。导入订阅后，可在同一份配置中定义多个策略组和分流规则。Smart 根据实际连接表现为站点选择出口。

> **最新版 v0.3.6 仅提供 Windows x64 版。** 由于维护精力有限，现阶段优先开发 Windows 版。其他平台暂时保留 [v0.2.4](https://github.com/allexxex/infin/releases/tag/v0.2.4)，本次未更新。

**[下载 Windows 免安装版](https://github.com/allexxex/infin/releases/download/v0.3.6/infin-0.3.6-windows-x64-portable.zip)** · [Windows 安装版](https://github.com/allexxex/infin/releases/download/v0.3.6/infin-0.3.6-windows-x64.msi) · [v0.3.6 发布说明](https://github.com/allexxex/infin/releases/tag/v0.3.6) · [使用指南](docs/0.3.6.md) · [SHA-256](https://github.com/allexxex/infin/releases/download/v0.3.6/SHA256SUMS.txt)

从 v0.3.6 起，在 **设置 → 应用更新** 可以自动检查 GitHub 稳定版，确认后下载并重启。已保存的订阅、策略和设置会保留。v0.3.5 及更早版本需要先手动升级一次。

[Windows 公开构建记录](https://github.com/allexxex/infin/actions/workflows/windows-release.yml) · [构建说明](BUILD-zh-CN.md) · [MIT 许可证](LICENSE)

## 选哪个文件

| 平台 | 下载 | 说明 |
| --- | --- | --- |
| Windows x64 | [v0.3.6 免安装 ZIP](https://github.com/allexxex/infin/releases/download/v0.3.6/infin-0.3.6-windows-x64-portable.zip) · [MSI](https://github.com/allexxex/infin/releases/download/v0.3.6/infin-0.3.6-windows-x64.msi) | 两种方式任选其一，含增强内核、桌面客户端和可选 TUN 服务，未签名 |
| Android 10+ 手机、平板、电视 | [通用 APK](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-android-universal-preview.apk) · [ARM64](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-android-arm64-v8a-preview.apk) | 预览签名，应用显示 0.2.4-local，尚未用此版真机验收 VPN |
| Linux 桌面 | [x64](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-amd64.tar.gz) · [ARM64](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-arm64.tar.gz) · [ARMv7](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-armv7.tar.gz) | 含控制台与增强内核，详见[桌面指南](platforms/desktop/README.md) |
| Linux 无桌面 | [CLI 与控制台](docs/Linux-0.2.4.md) | 同时下载对应架构的增强内核 |
| OpenWrt 24.10 | [LuCI 与服务包](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-router_0.2.4-1_all.ipk) · [策略程序与增强内核](docs/OpenWrt-0.2.4.md) | 升级时同步更新 0.2.4-1 IPK 和策略程序。x86-64 虚拟机已验收，实体路由器待验 |
| macOS 13+ | [双架构构建套件](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-0.2.4-macos-local.tar.gz) | 在 Mac 上编译图形应用，未签名、公证或真机验收 |
| iPhone、iPad、Apple TV | [SwiftUI 源码](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-apple-0.2.4-source.zip) · [构建说明](platforms/apple/README.md) | 需要 Mac、Xcode 和开发者签名，未提供 IPA |

其他平台的架构、安装包和中继工具见 [v0.2.4 发布页](https://github.com/allexxex/infin/releases/tag/v0.2.4)和[安装教程](TUTORIAL-zh-CN.md)。下载后请先核对对应版本的 SHA-256。首次升级前备份配置，勿在公开 Issue 中附上订阅地址、二维码、令牌或运行方案。

## 第一次使用

1. Windows 用户完整解压免安装包，运行 `infin.exe`。如果有旧版正在代理，先等连接结束再从托盘退出。
2. 在「订阅」中导入 Clash 或 Shadowrocket 订阅。只提取支持的节点，保留本机规则和 DNS。在「策略组 → 策略配置」管理独立的策略文件。
3. 在「路由规则」选择出口。也可用 `REGEX(日本|新加坡)` 从节点名匹配的线路中智能选路。检查完成后，在「概览」打开系统代理或 TUN 模式。
4. 在「连接」查看实际出口。需要从外网访问家中服务时再配置[跨网互联](docs/跨网互联.md)。[HTTPS 调试](docs/HTTPS调试.md)仅用于明确授权的客户端和域名，两项服务默认关闭。

## Smart 选路

[Smart 代理链与测速设置](docs/Smart-0.2.4.md) · [下载配置示例](https://github.com/allexxex/infin/releases/download/v0.2.4/Smart-chain.conf) · [弱网实测](docs/验收-0.2.4.md)

在 Smart 出口组写入 `underlying-proxy=Front`，可让该组的直接节点通过 Front 访问出口。若 Front 也是 Smart 组，出口握手失败时最多尝试三条前置线路。请先将示例中的回环地址替换为自己的节点，再启动并测试出口组。

在「策略组」选 Smart，添加至少两个可用节点以便换线。保存并启动后，可在「动态策略实况 → 选路记录」查看每个站点选了哪个出口及原因。Smart 按站点分别记录 TCP 和 UDP 的表现。访问只有 IP 的目标时，还会参考内置 ASN 表中同一自治系统的历史表现。是否直连由路由规则决定。

- **首次使用**默认无需等待测速。可单独开启「首次选路前等待测速」，首轮最多等待 8 秒。若没有节点通过检测，本次连接会失败，稍后有新连接时重试。临时固定的节点跳过首次等待。
- **临时换线**时，在节点旁点「调整」。固定后只用该节点，避开后优先尝试其他节点。「恢复自动」清除本组的临时操作。已有连接不迁移，重启内核会清空临时操作和选路记录。
- **连接变慢**时，没有握手历史时，Smart 可在 400 毫秒后尝试下一条普通线路。发出请求后约 3 秒无响应可影响新连接选路，迟到的响应仍可交付，已发请求不会重放。可取得上游 TCP 重传样本时，近期重传也会影响评分。
- **UDP 中途无响应**时，Smart 会在发送后约 3 秒释放该目标的旧路径。后续新包可重新选路，已经发出的数据包不会重发。
- **下载变慢**时，Smart 比较同一站点传完首个 1 MiB 的用时。持续变慢会让新连接尝试其他线路，若其他线路也同样慢，会暂停因此换线。
- **手测节点**会影响评分。组测速使用单独确认过的地址与超时。手测延迟结果仅在测速设置匹配的 Smart 组间共享，主动取消除外。工作台在运行中完成下载测试后，测得的速度只作为次要参考。
- **手动微调**时，可按节点名设置权重，例如 `Premium:0.9;Backup:1.3`。请在导入预览和组设置中核对定时检测。启用后每 5 分钟复测，超过 12 个节点时分批测试。

重传统计仅适用于部分 TCP 上游。域名节点可以使用简单的本地或 HTTPS 引导解析。桌面 TUN、QUIC 和复杂 DNS 路由会跳过这项计分。详见[各端设置](TUTORIAL-zh-CN.md)和[计分条件与限制](功能对照.md#smart-如何选择节点)。下图是早期预览版的本地故障转移测试。

![本地测试，第一台代理拒绝连接后第二台连续成功三次](预览/智能选路.png)

「导出运行方案」保留动态策略，适合 infin 控制台和安装了策略组件的 OpenWrt。「导出配置」提供原生 sing-box JSON，动态组会保留为手动选择器。两个文件均含明文凭据。

[无桌面 Linux 控制示例](cli/README.md#在终端临时调整-smart) · [Apple 设备用法](platforms/apple/README.md) · [OpenWrt 配置](platforms/openwrt/README.md)

## 从源文件构建

[Windows 构建步骤](BUILD-zh-CN.md) · [完整源码](https://github.com/allexxex/infin/releases/download/v0.3.6/infin-0.3.6-source.zip) · [sing-box 上游源码](https://github.com/allexxex/infin/releases/download/v0.3.6/sing-box-1.14.9-source.tar.gz) · [第三方许可](third-party/THIRD-PARTY.md)

在根目录运行 `node check.cjs` 可离线复查解析、策略组、路由和默认监听设置。运行 `node --test src/smart.test.cjs` 检查首轮测速选项、权重表达式和导出规则。建议使用 Node.js 20 或更高版本。

- 在本目录运行 `node build.cjs`，用 src 与 assets 重建 index.html、infin.html、SVG 图标和 web 目录中的六个独立页面。设备总览引用预览目录的静态截图，改版后需另行更新截图。
- 若更改了 src/identity.cjs 中的矢量图形，可在装有 playwright-core 和 Chrome 的开发环境运行 node src/export-icons.cjs 重新导出 PNG、ICO、ICNS。命令末尾附加 `flow` 或 `fold` 可分别重建另外两版。普通使用无需安装这些工具。
- 在 host 目录使用 Go 1.26.12 依次运行 `go run ./cmd/build`、`go test ./...`、`go vet ./...` 和 `go run ./cmd/package`。程序嵌入工作台，修改前端后需要重新编译再打包。
- 随后在 cli 目录运行 `go test ./...` 和 `go run ./cmd/release`。三个 Linux 架构的压缩包均含 CLI 和同架构控制台。
- 在 Windows 上可运行 `platforms/desktop/windows/build.ps1` 构建桌面程序。随后在 host 运行 `go run ./cmd/package desktop --source /path/to/sing-box-1.14.9 --out ../packages/desktop-0.2.4` 生成 1 份 Windows、3 份 Linux 和 1 份双架构 macOS 本机构建套件。其他平台的构建步骤见各平台说明。
- 全部平台完成打包后运行 `node src/download.cjs` 核对各平台的 SHA-256 清单并生成本地下载页和汇总校验文件。
- 随附的 Manrope、Lucide、js-yaml、jsQR 和二维码生成库许可位于 assets。

## 许可

除另有标注外，infin 的原创代码采用 [MIT 许可证](LICENSE)。已有其他许可声明的文件沿用原许可。修改版 sing-box 内核、core-extensions/ 与 platforms/apple/Bridge/ 中对 sing-box 的派生部分沿用 GPL-3.0-or-later。第三方依赖及资源保留各自许可，详见[第三方声明](third-party/THIRD-PARTY.md)。
