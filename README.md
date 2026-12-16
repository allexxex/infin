# infin

基于 sing-box 的跨平台代理客户端和配置工作台。可导入订阅，编辑分流和 DNS，按站点和协议选择出口。

**[下载预览版 v0.1.0-pre.3](https://github.com/allexxex/infin/releases/tag/v0.1.0-pre.3)** · [安装和使用教程](TUTORIAL-zh-CN.md) · [本轮验收报告](ACCEPTANCE-zh-CN.md) · [功能与验收范围](功能对照.md)

> 预览阶段。请先备份原配置，首次使用保持系统代理和 TUN 关闭。Apple 移动端和电视端需要自行构建签名。请勿在公开 Issue 中上传订阅、二维码、令牌或明文运行方案。

## 选择平台

下表提供新版下载链接和此前的验证范围。本次实测结果与待验项目见 [pre.3 发布说明](https://github.com/allexxex/infin/releases/tag/v0.1.0-pre.3)。

| 平台 | 下载与说明 | 既有验证范围与限制 |
|---|---|---|
| Windows x64 | [托盘版](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-windows-x64.zip) · [仅控制台](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-console-windows-amd64.zip) | 真实内核、代理请求与托盘进程通信通过。系统代理、TUN、登录启动待验 |
| Android 10+ 手机、平板和 TV | [ARM64](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-android-arm64-v8a-preview.apk) · [通用包](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-android-universal-preview.apk) · [指南](platforms/android/README.md) | APK 签名、原生组件、模拟 TUN 的 TCP 和 UDP 已测。整机安装与 VPN 接管待验 |
| Linux | [x64 桌面版](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-desktop-linux-amd64.tar.gz) · [独立 CLI](cli/README.md) · [运行动态策略](platforms/desktop/README.md) | QEMU x64 已验证。ARM 和 GTK 托盘待验 |
| macOS | [Apple 芯片](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-desktop-darwin-arm64.tar.gz) · [Intel](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-desktop-darwin-amd64.tar.gz) | Intel 与 Apple 芯片包均含 infin.app。已在 macOS 编译并校验临时签名，未公证，交互待验 |
| iPhone、iPad、Apple TV | [工程源码](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-apple-source.zip) · [构建指南](platforms/apple/README.md) | iOS 和 tvOS 的 Xcode 无签名构建通过。仅提供源码，无已签名 IPA，真机 VPN 待验 |
| OpenWrt 24.10 | [IPK](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/infin-router_0.1.0-3_all.ipk) · [策略组件和教程](platforms/openwrt/README.md) | x86_64 虚拟机已验证 LuCI、设备白名单与 Smart。实体路由器、其他架构和开机启动待验 |

全部架构、独立程序和校验文件见 [Release 附件](https://github.com/allexxex/infin/releases/tag/v0.1.0-pre.3)。下载应用请选择平台包。GitHub 自动生成的 Source code 是仓库源码。

## 第一次使用

1. Windows 解压托盘包并打开 `infin.exe`。如果还没有内核，右击托盘图标选择「安装或更新受管内核」。也可把可信的 sing-box 1.14.x 放在同一目录。
2. 打开工作台，在「订阅管理」导入并核对节点。导入只提取受支持的节点，外部规则、DNS 和脚本不会随订阅迁移。
3. 在「策略组」选 Smart 并保存。到「配置文件」校验，通过后在「概览」启动。先将一个测试应用的 HTTP 或 SOCKS 代理指向 `127.0.0.1:2080`，以实际设置的端口为准。
4. 在「安全与备份」启用加密保存。桌面订阅定时刷新需要保持工作台打开，节点变更后请手动应用。关闭网页不会关闭内核。

## Smart 选路

在「策略组」选 Smart，添加至少两个可用节点以便换线。保存并启动后，可在「动态策略实况 → 选路记录」查看每个站点选了哪个出口及原因。Smart 按站点分别记录 TCP 和 UDP 的表现。访问只有 IP 的目标时，还会参考内置 ASN 表中同一自治系统的历史表现。是否直连由路由规则决定。

- **首次使用**默认无需等待测速。可单独开启「首次选路前等待测速」，首轮最多等待 8 秒。若通过节点访问 gstatic 全部失败，本次连接会失败，稍后有新连接时重试。
- **临时换线**时，在节点旁点「调整」。固定后只用该节点，避开后优先尝试其他节点。「恢复自动」清除本组的临时操作。已有连接不迁移，重启内核会清空临时操作和选路记录。
- **连接变慢**时，Smart 可以在 TCP 建连阶段提前尝试备用节点。已有请求不会重放。可取得上游 TCP 重传样本时，近期重传也会影响评分。
- **UDP 中途无响应**时，Smart 会在发送后约 3 秒释放该目标的旧路径。后续新包可重新选路，已经发出的数据包不会重发。
- **下载变慢**时，Smart 比较同一站点传完首个 1 MiB 的用时。持续变慢会让新连接尝试其他线路，若其他线路也同样慢，会暂停因此换线。
- **手测节点**会影响评分。手测延迟成功、失败都计入样本，主动取消除外。工作台完整测得的 4 MiB 下载速度只作为次要参考。
- **手动微调**时，可按节点名设置权重，例如 `Premium:0.9;Backup:1.3`。定时复测默认关闭，开启后，超过 12 个节点的 Smart 组会分批测试。

重传统计仅适用于部分 TCP 上游。域名节点可以使用简单的本地或 HTTPS 引导解析。桌面 TUN、QUIC 和复杂 DNS 路由会跳过这项计分。详见[各端设置](TUTORIAL-zh-CN.md)和[计分条件与限制](功能对照.md#smart-如何选择节点)。下图是早期预览版的本地故障转移测试。

![本地测试，第一台代理拒绝连接后第二台连续成功三次](预览/智能选路.png)

「导出运行方案」保留动态策略，适合 infin 控制台和安装了策略组件的 OpenWrt。「导出配置」提供原生 sing-box JSON，动态组会保留为手动选择器。两个文件均含明文凭据。

[无桌面 Linux 控制示例](cli/README.md#在终端临时调整-smart) · [Apple 设备用法](platforms/apple/README.md) · [OpenWrt 配置](platforms/openwrt/README.md)

## 从源文件构建

在根目录运行 `node check.cjs` 可离线复查解析、策略组、路由和默认监听设置。运行 `node --test src/smart.test.cjs` 检查首轮测速选项、权重表达式和导出规则。建议使用 Node.js 20 或更高版本。

- 在本目录运行 `node build.cjs`，用 src 与 assets 重建 index.html、infin.html、SVG 图标和 web 目录中的六个独立页面。设备总览引用预览目录的静态截图，改版后需另行更新截图。
- 若更改了 src/identity.cjs 中的矢量图形，可在装有 playwright-core 和 Chrome 的开发环境运行 node src/export-icons.cjs 重新导出 PNG、ICO、ICNS。命令末尾附加 `flow` 或 `fold` 可分别重建另外两版。普通使用无需安装这些工具。
- 在 host 目录使用 Go 1.23 或更新版依次运行 `go run ./cmd/build`、`go test ./...`、`go vet ./...` 和 `go run ./cmd/package`。程序嵌入工作台，修改前端后需要重新编译再打包。
- 随后在 cli 目录运行 `go test ./...` 和 `go run ./cmd/release`。三个 Linux 架构的压缩包均含 CLI 和同架构控制台。
- 在 Windows 上可运行 `platforms/desktop/windows/build.ps1` 构建托盘程序。随后在 host 运行 `go run ./cmd/package desktop` 生成 6 份桌面包。其他平台的构建步骤见各平台说明。
- 全部平台完成打包后运行 `node src/download.cjs` 核对各平台的 SHA-256 清单并生成本地下载页和汇总校验文件。
- 随附的 Manrope、Lucide、js-yaml、jsQR 和二维码生成库许可位于 assets。

第三方组件的许可见 [第三方说明](third-party/THIRD-PARTY.md) 和各端目录。此仓库没有为原有第三方项目变更许可。
