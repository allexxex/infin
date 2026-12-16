# infin 第三方软件许可与对应源码

本说明随预览版分发，仅说明第三方组件。infin 自身的授权不由本文件指定。

## sing-box 1.14.9

Android APK 中的 `libsingbox.so` 来自 [SagerNet 官方 1.14.9 发布包](https://github.com/SagerNet/sing-box/releases/tag/v1.14.9)。infin 将对应架构的原始可执行文件改名打包，单独启动进程。Apple 源码使用同一版本的 libbox。内核作者的完整授权声明见 `sing-box-LICENSE.txt`，含名称与关联声明条款。GNU GPL 第 3 版全文见 `GPLv3.txt`。上游授权为 GPL 第 3 版或更新版本。

同一 Release 另附 `sing-box-1.14.9-source.tar.gz`，内容为未经改写的上游源码归档。其 PAX 提交号与 Android 三个架构中 Go 构建信息的 vcs.revision 均为 [45705f2fd5aaece9b64ee55802b5ec04e658c6a0](https://github.com/SagerNet/sing-box/tree/45705f2fd5aaece9b64ee55802b5ec04e658c6a0)。亦可下载[上游标签归档](https://github.com/SagerNet/sing-box/archive/refs/tags/v1.14.9.tar.gz)。

- 分发源码归档 SHA-256 为 `0ab5b568826632ee4e38354b269bf30d6737ac20639c48da03d4bc8c191beef3`。
- 解压后进入 `sing-box-1.14.9/`。程序入口为 `cmd/sing-box`，构建脚本见 `Makefile` 和 `.github/workflows/`，Go 依赖版本与校验值见 `go.mod`、`go.sum`。归档包含上游源代码与构建文件，不包含完整的离线依赖缓存或编译工具链。
- 三个 Android 内核使用 Go 1.26.11。下表为原始下载文件 SHA-256。infin 源码内 `platforms/android/downloads.json` 固定下载链接与摘要，`stage-host.cjs` 和 `build.ps1` 负责集成。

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
