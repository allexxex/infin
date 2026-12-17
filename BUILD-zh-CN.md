# infin 0.2.4 Windows 可构建源码

这份快照对应 v0.2.4，包含 C++ 窗口、本机控制器、配置界面、测试及对 sing-box 1.14.9 的修改。上游源码包与本文件的 ZIP 并列。两个归档均可在 [Release 页面](https://github.com/allexxex/infin/releases/tag/v0.2.4)下载。

## 重新构建

1. 在 Windows x64 使用 PowerShell 7、Go 1.26.12、Node.js 24 和 LLVM-MinGW 20261202 UCRT。将工具加入当前进程 PATH。使用不含其他项目的空目录解压本 ZIP，保留相邻的 sing-box-1.14.9-source.tar.gz。
2. 在解压目录运行 `./rebuild-windows.ps1 -Archive ../sing-box-1.14.9-source.tar.gz`。首次构建需要 Go 模块依赖和 WebView2、nlohmann/json。依赖版本和校验见 go.sum 及平台构建脚本。产物在 bin/portable。
3. 启动前可运行 `node --test src/*.test.cjs`。在 host 目录用 `go test ./...` 测试本机服务。部分集成用例需要测试内核和本机合成服务，跳过的用例会在 `go test -v` 中标出。

## 内核修改

原始源码 SHA-256 为 0ab5b568826632ee4e38354b269bf30d6737ac20639c48da03d4bc8c191beef3。core-extensions/prepare.cjs 检查并生成 Go overlay，原始目录保持原样。新增的 Go 文件以 .go.in 形式提供。主要变更包括关联标识、分阶段计时、路由替换、网络接口匹配、DNS 解析与仅限本机授权的网关。修改版内核按 GPL-3.0-or-later 提供，许可及其他组件说明在 third-party。上游版本与增强版的摘要不同。自行修改后构建新的内核时，需要重新核验自己的输出并相应更新 platforms/desktop/windows/build.ps1 中的增强内核摘要。

## 相关功能

[Smart 代理链](docs/Smart-0.2.4.md) · [跨网互联](docs/跨网互联.md) · [HTTPS 调试](docs/HTTPS调试.md)。中继单独构建，在 `host` 目录中执行 `go build ./cmd/infin-relay`。
