# infin 第三方软件许可与对应源码

本说明随 Windows v0.3.10 分发。除另有标注外，infin 的原创代码采用 MIT 许可证，全文见源码根目录 LICENSE 和 Windows 包内 README.txt。已标明其他许可证的文件、sing-box 派生代码及第三方组件按各自的许可提供。

## sing-box 1.14.9

0.3.10 的 Windows 版在服务模式下通过 gVisor 转发 TUN 数据包，并过滤未启用的 IPv6 流量。TUN 域名分流可将识别到的网页域名交给代理节点解析。改动见 core-extensions/tun-bridge.cjs、core-extensions/tun-gvisor_windows.go.in 和 core-extensions/tun-web.go.in，沿用 GPL-3.0-or-later。

0.3.10 的增强包基于 [SagerNet sing-box 1.14.9](https://github.com/SagerNet/sing-box/tree/45705f2fd5aaece9b64ee55802b5ec04e658c6a0)。其他平台沿用 v0.2.4。Android 将增强内核放在 `libsingbox.so`，作为单独进程启动。Apple 套件使用同一上游版本。完整授权声明见 `sing-box-LICENSE.txt`，含名称与关联声明条款。GNU GPL 第 3 版全文见 `GPLv3.txt`。上游授权为 GPL 第 3 版或更新版本。

v0.3.10 发布附件中 `sing-box-1.14.9-source.tar.gz` 为未经改写的上游归档，PAX 提交号 45705f2fd5aaece9b64ee55802b5ec04e658c6a0。亦可下载[上游标签归档](https://github.com/SagerNet/sing-box/archive/refs/tags/v1.14.9.tar.gz)。本地增量改动在 `infin-0.3.10-source.zip` 的 `core-extensions` 下，按 GPL-3.0-or-later 提供。包括路由热更新、本地诊断、按网络分组、网络切换、传输质量、协议与网关适配、Windows TUN 服务桥接。共享的管道读写源文件位于 platforms/desktop/windows/tunservice/pipeio_windows.go。构建工具使用 Go 1.26.12。说明见 `rebuild-windows.ps1` 与 `platforms/android/README.md`。

- 分发源码归档 SHA-256 为 `0ab5b568826632ee4e38354b269bf30d6737ac20639c48da03d4bc8c191beef3`。
- 解压后进入 `sing-box-1.14.9/`。程序入口为 `cmd/sing-box`，构建脚本见 `Makefile` 和 `.github/workflows/`，Go 依赖版本与校验值见 `go.mod`、`go.sum`。归档包含上游源代码与构建文件，不包含完整的离线依赖缓存或编译工具链。
- 以下为可选的 Android 官方标准内核下载摘要。此批增强 APK 的核心摘要另见源码中的 `enhanced-core-sha256.json`。infin 源码内 `platforms/android/downloads.json` 固定下载链接与摘要，`stage-host.cjs` 和 `build.ps1` 负责集成。

| 官方文件 | SHA-256 |
| --- | --- |
| sing-box-1.14.9-android-arm64.tar.gz | b938e6e136bcf461d0c805a7f97499ee2cb19182df27d8f3af678a4601709b00 |
| sing-box-1.14.9-android-arm.tar.gz | da0279ff743ce54c5a532bf2e7ca46cdc9ae883c9fa63b7beeb93f2f14aa8b27 |
| sing-box-1.14.9-android-amd64.tar.gz | 94d17f9606f7fd121f9b6180eb326adfe4d94a03d43b063c44b04ecc59df787b |

## Android 隧道

[hev-socks5-tunnel 2.21.0 源码](https://github.com/heiher/hev-socks5-tunnel/tree/2.21.0) 对应[上游 AAR](https://github.com/heiher/hev-socks5-tunnel/releases/download/2.21.0/hev-socks5-tunnel.aar)，SHA-256 为 `1bbdf035cf1185bcff63a3c8396b4949cff8cf385023d3f4d16dff786902ad34`。Android 包集成其 Java 接口与原生库。MIT 授权全文见 `hev-LICENSE.txt`。

## 运行库与前端资源

| 组件 | 随附许可文件 |
| --- | --- |
| [Go](https://go.dev/) | Go-LICENSE.txt |
| [golang.org/x/net v0.35.0](https://pkg.go.dev/golang.org/x/net@v0.35.0) | x-net-LICENSE.txt |
| [golang.org/x/sys v0.30.0](https://pkg.go.dev/golang.org/x/sys@v0.30.0) | x-sys-LICENSE.txt |
| Manrope 字体 | Manrope-LICENSE.txt |
| Lucide 图标 | Lucide-LICENSE.txt |
| js-yaml | js-yaml-LICENSE.txt |
| jsQR | jsQR-LICENSE.txt |
| 二维码生成库 | qrcode-LICENSE.txt |

`SHA256SUMS.txt` 列出本说明及随附许可文本的校验值。

## Smart 本地 ASN 数据

本版本的 `asn.bin` 由 [IPtoASN](https://iptoasn.com/) 的 [ip2asn-combined.tsv.gz](https://iptoasn.com/data/ip2asn-combined.tsv.gz) 转换，原表按 [ODC Public Domain Dedication and License 1.0](https://opendatacommons.org/licenses/pddl/1-0/) 提供。2026-12-16 取得的压缩原表 SHA-256 为 `1634a0e449f3ee11088bba85493447a51007b44dff3ac18328f1f2d9127c0a9e`。在主仓库 host 目录运行 `go run ./cmd/asn ip2asn-combined.tsv.gz asn.bin`，随后在仓库根目录执行 `node platforms/apple/Bridge/sync.cjs` 更新 Apple 副本。上游数据会变化。运行时只在本地查表，不上传目标地址。

## IP 地区表与 QUIC

`country.bin` 由 IPtoASN 的 [IPv4](https://iptoasn.com/data/ip2country-v4.tsv.gz) 与 [IPv6](https://iptoasn.com/data/ip2country-v6.tsv.gz) 两份 PDDL 表生成，仅作离线规则匹配。2026-12-17 的压缩输入摘要分别为 `9446afca23ef58321db44881c32cc90bec1bd2972c930c3a6169e00a6650a3d9`、`124bdd64f430a658384bdd2a5c49608b9ea313dc783e782985e2291ea5be7bcf`。在 host 目录运行 `go run ./cmd/asn ip2country-v4.tsv.gz ip2country-v6.tsv.gz country.bin`。本次成品 SHA-256 为 `a9ebf1294e06d19806979ff6f4efc570db8709209747bc4fcc93a8eca911cfb5`。

增强内核基于上游已经锁定的 [sing-quic](https://github.com/SagerNet/sing-quic/tree/a512d1004402) 与 [quic-go](https://github.com/SagerNet/quic-go/tree/v0.61.0-sing-box-mod.16)，由 `core-extensions/quic.cjs` 在构建时加入连接观测及确认、丢包计数。对应模块版本、完整性摘要和补丁分别在该文件和 `quic.go.in`，附带许可见 `Go-additional-LICENSES.txt`。不改写全局模块缓存。

## Windows 本机试用版

C++ 桌面程序编译时使用 [nlohmann/json 3.12.0](https://github.com/nlohmann/json/tree/v3.12.0)，MIT 许可见 json-LICENSE.txt。单窗口设置页使用 [Microsoft.Web.WebView2 1.0.4370.26](https://www.nuget.org/packages/Microsoft.Web.WebView2/1.0.4370.26)，随包文件的说明见 WebView2-LICENSE.txt 和 WebView2-NOTICE.txt。浏览器运行环境使用本机已有组件。

Windows 本地试用版可使用原版或增强版 sing-box 1.14.9。原版二进制来自 [上游](https://github.com/SagerNet/sing-box/releases/tag/v1.14.9)，其 Windows x64 SHA-256 为 3b05bed4dcbfcaf2cea3de786486d8bcc0354582b104a31db67c3a7c27ff9b2c。0.3.10 Windows 发布包包含 infin 修改版，标记为 infin telemetry v1，按 GPL-3.0-or-later 提供。源码、叠加改动与构建步骤在交付目录的 sing-box-1.14.9-source.tar.gz 和 infin-0.3.10-source.zip 中。新增依赖 goja、regexp2、sourcemap、pprof、x/text 的许可见 Go-additional-LICENSES.txt。infin 与 Surge 无隶属关系。
