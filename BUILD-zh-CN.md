# 构建 infin v0.3.18

只想安装或升级，请直接看 [各平台安装说明](TUTORIAL-zh-CN.md)。想核对本版的源码、测试和文件摘要，可以查看 [v0.3.18 公开构建记录](https://github.com/allexxex/infin/actions/workflows/windows-release.yml) 和 [发布附件](https://github.com/allexxex/infin/releases/tag/v0.3.18)。

## macOS 通用版

在 macOS 13+ 使用 Xcode、Go 1.26.12 和 Node.js 26.15.0，在源码根目录运行 `RUNNER_TEMP="$(mktemp -d)" bash .github/build-macos.sh`。脚本校验上游源码，构建两种架构并测试本地控制台，在输出目录的 `infin-macos-dist` 中生成通用 ZIP、可本地编译的套件和摘要。公开版服务检查当前图形会话账户与控制台签名。个人构建说明见 [Mac 指南](platforms/desktop/macos/README.md)。

## Windows 准备环境

本地构建使用 Windows x64、PowerShell 7、`tar.exe`、**Go 1.26.12** 和 Node.js 26.15.0。将这些工具加入当前终端的 `PATH`。首次构建需联网获取 Go 模块、WebView2 SDK 和 nlohmann/json，无需安装 npm 包。运行客户端需要 WebView2 Runtime。

| 手上的源码 | 需要另外准备 | 产物 |
| --- | --- | --- |
| Git 仓库 | Git，脚本自动下载并校验构建工具和上游归档 | 免安装目录、ZIP、MSI、两份源码归档和校验清单 |
| Release 源码 ZIP | LLVM-MinGW 和 sing-box 上游归档 | 免安装目录 |

## 从 Git 仓库构建 Windows 发布文件

在 PowerShell 7 中执行。已有干净的 v0.3.18 工作树时，直接从仓库根目录执行最后三行。脚本通过 `git archive HEAD` 导出源码，并检查重建后受版本控制的文件是否有变化。每次使用新的工作目录。

```powershell
git clone --branch v0.3.18 --depth 1 https://github.com/allexxex/infin.git infin-v0.3.18
Set-Location -LiteralPath ./infin-v0.3.18
$work = Join-Path $HOME ("infin-build-" + [guid]::NewGuid().ToString("N"))
pwsh -NoProfile -File ./.github/build-windows.ps1 -WorkDir $work
if ($LASTEXITCODE -eq 0) { Get-ChildItem -LiteralPath "$work/dist" }
```

[构建脚本](.github/build-windows.ps1)会校验 sing-box 1.14.9、LLVM-MinGW 20261202 UCRT x64 和 WiX 3.14.1，编译增强内核、控制器、TUN 服务与窗口。免安装目录在 `$work/build/portable`，发布文件在 `$work/dist`。构建不会安装 TUN 服务，Windows 二进制文件未签名。

## 从源码 ZIP 构建免安装版

1. 下载 [infin 源码 ZIP](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-0.3.18-source.zip) 和 [sing-box 上游归档](https://github.com/allexxex/infin/releases/download/v0.3.18/sing-box-1.14.9-source.tar.gz)，按 [SHA256SUMS.txt](https://github.com/allexxex/infin/releases/download/v0.3.18/SHA256SUMS.txt) 核对。只解压 ZIP，把 `sing-box-1.14.9-source.tar.gz` 放在源码根目录的上一级。
2. 解压 [LLVM-MinGW 20261202 UCRT x64](https://github.com/mstorsjo/llvm-mingw/releases/download/20261202/llvm-mingw-20261202-ucrt-x86_64.zip)，把其中的 `bin` 目录加入 `PATH`。
3. 在含 `rebuild-windows.ps1` 的目录打开 PowerShell 7，运行以下命令。此流程无需 Git 仓库或 WiX。

```powershell
$env:GOAMD64 = 'v1'
$env:GOTOOLCHAIN = 'local'
$env:GOFLAGS = ''
./rebuild-windows.ps1 -Archive ../sing-box-1.14.9-source.tar.gz
```

成功后运行 `bin/portable/infin.exe`，移动程序时保留整个 `portable` 目录。手动验收可在源码根目录逐条执行以下命令。

```powershell
node check.cjs
node --test src/*.test.cjs
go -C platforms/desktop/windows/tunservice test -count=1 ./...
go -C host test -count=1 ./...
go -C host vet ./...
```

完整构建会用模拟网卡验证 TUN 数据转发、IPv6 过滤和网页域名分流。通过 `rebuild-windows.ps1` 单独重建时，可加 `-TestTun` 运行这组测试。

完整构建还会对实际 ZIP 测试解压、替换和回滚，并只读检查 MSI 的产品标识和版本。单独执行上述命令时，未指定发布包的用例会跳过。

如需自行部署[跨网互联](docs/跨网互联.md)的中继，可在源码根目录另行执行 `go -C host build ./cmd/infin-relay`，生成 `host/infin-relay.exe`。

## Linux、OpenWrt 与 Android

在 Ubuntu 24.04 上，准备 Go 1.26.12、Node.js 26.15.0 和 Python 3。执行 `RUNNER_TEMP="$(mktemp -d)" bash .github/build-linux.sh`，得到三个架构的 Linux 桌面包、独立控制台、增强内核、OpenWrt 策略程序，以及通用 IPK。校验清单位于输出目录 infin-linux-dist 中。

在 Windows 运行 PowerShell 7，使用新的空目录设置 `$env:RUNNER_TEMP`，然后执行 `./.github/build-android.ps1`。脚本校验工具和源码、编译三个架构的增强内核、打包四个预览 APK，在 infin-android-dist 中输出包和清单。此步骤仅输出未签名的中间文件，请勿安装或发布。

[Android 编译流程](.github/workflows/android-pack.yml) 只构建未签名的中间文件。两条发布工作流直接使用独立的 Ubuntu 作业在受保护的环境中签名。[单独发布 Android](.github/workflows/android-release.yml) 和多平台发布在草稿作业中申请写入权限。只允许主仓库 main 分支使用 android-release 环境。环境密钥 INFIN_ANDROID_STORE_B64 为 PKCS12 密钥库的 Base64，INFIN_ANDROID_STORE_PASSWORD 是其密码，别名为 infin-release。证书指纹已固定在[签名脚本](.github/sign-android.py)中。签名作业会核对包名、版本、四种 APK 的证书、签名前后所有文件的 SHA-256 和 16 KiB 对齐。缺少密钥或指纹不符会阻止发布。

Android 以 AndroidManifest.xml 的 versionName 为准，构建时同步到 Android 宿主副本。versionCode 按「主版本 × 10000 + 次版本 × 100 + 修订号」递增，次版本和修订号各小于 100。手动运行 Android signing 默认仅验证签名。单独发布时，准备 `docs/android-<版本>.md` 并勾选 `android_draft`，核对草稿后用 `android-v<版本>` 标签发布，保留桌面版 Latest。多平台合并发布时再与 host/versions.go 对齐，由 Multi-platform release 调用。

## iOS、iPadOS 和 tvOS

[预览版工作流](.github/workflows/ios-preview.yml) 使用 `bash platforms/apple/build.sh devices` 构建 iOS 和 tvOS 两个 ARM64 设备目标，分别核对应用、扩展及安装包。IPA 未签名，未上真机验证。自行签名见 [Apple 指南](platforms/apple/README.md)。

## 公开构建与发布

在 [GitHub Actions → Multi-platform release](https://github.com/allexxex/infin/actions/workflows/windows-release.yml) 手动运行[工作流](.github/workflows/windows-release.yml)。默认执行构建和测试，成功后分别上传 Windows、macOS、Android 和 Linux / OpenWrt 的产物，保留 14 天。在 `allexxex/infin` 的 `main` 分支上勾选创建发布草稿后，工作流会复核文件摘要及分支提交并生成草稿。验收后由维护者公开发布。

更新版本时，同步检查 [首页](README.md)、[安装教程](TUTORIAL-zh-CN.md)、[公开下载页](下载与验收.html)和 [Windows 指南](docs/Windows.md)的版本与链接。`node src/download.cjs` 生成的是面向本地 `packages/` 目录的下载页，会覆盖公开下载页。

## 内核与许可

[内核生成脚本](core-extensions/prepare.cjs)使用 Go overlay 应用补丁，保留上游源码。若内核或 TUN 服务摘要不符，先核对 Go 版本、编译参数和源码，再检查 [Windows 构建脚本](platforms/desktop/windows/build.ps1) 与 [TUN 服务校验值](host/tunservice_windows.go)。

除另有标注外，infin 原创代码采用 [MIT 许可证](LICENSE)。修改版 sing-box 沿用 GPL-3.0-or-later，详见[第三方声明](third-party/THIRD-PARTY.md)。
