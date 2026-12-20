# 构建 infin v0.3.14 · Windows x64 与 macOS 通用版

只想安装或升级，请直接看 [Windows 使用指南](docs/Windows.md)。想核对本版的源码、测试和文件摘要，可以查看 [v0.3.14 公开构建记录](https://github.com/allexxex/infin/actions/workflows/windows-release.yml) 和 [发布附件](https://github.com/allexxex/infin/releases/tag/v0.3.14)。

## macOS 通用版

在 macOS 13+ 使用 Xcode、Go 1.26.12 和 Node.js 26.15.0，在源码根目录运行 `RUNNER_TEMP="$(mktemp -d)" bash .github/build-macos.sh`。脚本校验上游源码，构建两种架构并测试本地控制台，在输出目录的 `infin-macos-dist` 中生成通用 ZIP、可本地编译的套件和摘要。公开版服务检查当前图形会话账户与控制台签名。个人构建说明见 [Mac 指南](platforms/desktop/macos/README.md)。

## Windows 准备环境

本地构建使用 Windows x64、PowerShell 7、`tar.exe`、**Go 1.26.12** 和 Node.js 26.15.0。将这些工具加入当前终端的 `PATH`。首次构建需联网获取 Go 模块、WebView2 SDK 和 nlohmann/json，无需安装 npm 包。运行客户端需要 WebView2 Runtime。

| 手上的源码 | 需要另外准备 | 产物 |
| --- | --- | --- |
| Git 仓库 | Git，脚本自动下载并校验构建工具和上游归档 | 免安装目录、ZIP、MSI、两份源码归档和校验清单 |
| Release 源码 ZIP | LLVM-MinGW 和 sing-box 上游归档 | 免安装目录 |

## 从 Git 仓库构建整套发布文件

在 PowerShell 7 中执行。已有干净的 v0.3.14 工作树时，直接从仓库根目录执行最后三行。脚本通过 `git archive HEAD` 导出源码，并检查重建后受版本控制的文件是否有变化。每次使用新的工作目录。

```powershell
git clone --branch v0.3.14 --depth 1 https://github.com/allexxex/infin.git infin-v0.3.14
Set-Location -LiteralPath ./infin-v0.3.14
$work = Join-Path $HOME ("infin-build-" + [guid]::NewGuid().ToString("N"))
pwsh -NoProfile -File ./.github/build-windows.ps1 -WorkDir $work
if ($LASTEXITCODE -eq 0) { Get-ChildItem -LiteralPath "$work/dist" }
```

[构建脚本](.github/build-windows.ps1)会校验 sing-box 1.14.9、LLVM-MinGW 20261202 UCRT x64 和 WiX 3.14.1，编译增强内核、控制器、TUN 服务与窗口。免安装目录在 `$work/build/portable`，发布文件在 `$work/dist`。构建不会安装 TUN 服务，Windows 二进制文件未签名。

## 从源码 ZIP 构建免安装版

1. 下载 [infin 源码 ZIP](https://github.com/allexxex/infin/releases/download/v0.3.14/infin-0.3.14-source.zip) 和 [sing-box 上游归档](https://github.com/allexxex/infin/releases/download/v0.3.14/sing-box-1.14.9-source.tar.gz)，按 [SHA256SUMS.txt](https://github.com/allexxex/infin/releases/download/v0.3.14/SHA256SUMS.txt) 核对。只解压 ZIP，把 `sing-box-1.14.9-source.tar.gz` 放在源码根目录的上一级。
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

## 公开构建与发布

在 [GitHub Actions → Windows x64](https://github.com/allexxex/infin/actions/workflows/windows-release.yml) 手动运行[工作流](.github/workflows/windows-release.yml)。默认执行构建和测试，成功后上传 `infin-windows-x64`，保留 14 天。在 `allexxex/infin` 的 `main` 分支上勾选创建发布草稿后，工作流会复核文件摘要及分支提交并生成草稿。验收后由维护者公开发布。

更新版本时，同步检查 [首页](README.md)、[安装教程](TUTORIAL-zh-CN.md)、[公开下载页](下载与验收.html)和 [Windows 指南](docs/Windows.md)的版本与链接。`node src/download.cjs` 生成的是面向本地 `packages/` 目录的下载页，会覆盖公开下载页。

## 内核与许可

[内核生成脚本](core-extensions/prepare.cjs)使用 Go overlay 应用补丁，保留上游源码。若内核或 TUN 服务摘要不符，先核对 Go 版本、编译参数和源码，再检查 [Windows 构建脚本](platforms/desktop/windows/build.ps1) 与 [TUN 服务校验值](host/tunservice_windows.go)。

除另有标注外，infin 原创代码采用 [MIT 许可证](LICENSE)。修改版 sing-box 沿用 GPL-3.0-or-later，详见[第三方声明](third-party/THIRD-PARTY.md)。
