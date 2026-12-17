# infin 桌面版

## Windows x64 0.2.4

### 第一次试用

1. 在 [v0.2.4 发布页](https://github.com/allexxex/infin/releases/tag/v0.2.4) 选择 Windows x64 免安装包，完整解压后打开 infin.exe。先到「安全与备份」导出加密备份。
新电脑从「订阅管理 → 导入」开始。粘贴 HTTPS 订阅地址，点「解析并预览」，核对后确认。
2. 不用启动代理。在「代理节点」点节点右侧的「测延迟」和「测 UDP」。
首次试用可只测一个节点。下载和上传会消耗套餐流量。
3. 在「策略组」点「使用 Smart」，或选一个已有的组设为默认。在「概览」点「启动」。
首次启动建议保持系统代理和 TUN 关闭，只让一个测试应用使用概览显示的本机端口。
4. 回到「策略组」查看各个组的「最近成功」和「选路记录」。在「连接」查看请求实际走的规则和出口。
如打开程序时旧版仍在运行，可继续使用当前连接。方便切换时再从旧版托盘选择「停止并退出」，重新打开新版。

### 节点是否可用

单个节点右侧有「测延迟」「测 UDP」「下载」「上传」。再点结果可重测。
批量时先在「全部节点」下拉框选范围，再点「批量延迟」或旁边的「⋯」。只改测速范围不会改默认出口。
「策略组 → 测本组延迟」只测组内节点。支持取消。内核停止时，测试会用独立的临时内核，结束后释放。
首响包括通过节点建立连接、TLS 握手和第一次 HTTPS 请求。默认测试站为 www.gstatic.com。
若同一 TLS 连接的第二次请求也返回 204，详情中会显示复用耗时。单次失败可能与测试站或当前网络有关。
「测 UDP」会通过所选节点向 1.1.1.1:53 查询 example.com。成功表示这条路径能收到有效 DNS 回包。
「下载」「上传」连接 speed.cloudflare.com。只上传临时生成的数据。确认框列出用量与并发数，协议开销另计。
更改用量与并发请点「管理与设置」。每节点每方向 1–64 MiB，支持 1–8 路并发。请先查看总预算。

### 同一份配置里写多个 Smart 组和规则

使用已有节点时，在「策略组」或「配置文件」点「从配置添加」，粘贴下方示例。
如文件还带 [Proxy] 节点、DNS、规则集等，请在「订阅管理」选择「导入整份配置」。
预览时检查导入范围、重名组、外部来源、警告和 FINAL。确认前不会改配置。

    [Proxy Group]
    AI-Fixed = select, include-all-proxies=true
    AI-Smart = smart, include-all-proxies=true
    Video-Smart = smart, include-all-proxies=true

    [Rule]
    DOMAIN-SUFFIX,openai.com,AI-Fixed
    DOMAIN-SUFFIX,google.com,AI-Smart
    DOMAIN-SUFFIX,youtube.com,Video-Smart
    FINAL,AI-Smart

include-all-proxies=true 会跟随已启用的订阅。也可替换为节点全名，例如 hy2, vmess。
文件里的名字要和实际节点名一致。Smart 组使用具体节点，有被忽略的内置项或嵌套时请核对预览。
导入规则会按确认的范围改变现有规则表。规则从上到下首次命中生效。只导入策略组可以保留原规则。
「PROXY 选择」影响指向 PROXY 的连接。「未命中规则」显示 FINAL 的出口，两者可以指向不同的组。
如果已在运行，纯路由变化可在兼容的增强内核中热更新。更改节点、组或接入方式时可能需要重启并断开连接。

### Smart 怎么看，怎么调整

Smart 可以为不同站点、TCP 和 UDP 选择不同成员。没有业务样本时，界面不会假定已经选中过一个节点。
「最近成功」对应最近的成功业务节点。「最常用」按近 5 分钟成功样本统计。主动测速单列，不计为业务连接。
点组内节点可临时固定或避开。固定后只使用该节点，节点不可用时新连接可能失败。避开时会在其他节点失败后尝试。
「Smart 自动」或「恢复自动」清除当前组的临时选择。不会清掉其他组的设置。临时调整和选路记录在内核重启后清空。
到「动态策略实况 → 选路推演」输入域名或 IP，可在不访问目标的情况下比较 TCP 和 UDP 候选。
选路会参考实际首响、握手、首段传输及可采集的重传和丢包。整体变慢时减少无效换线，不重放已发出的请求。
需要迁移 Smart 时，在「配置文件」导出运行方案。独立 sing-box JSON 不包含 infin 的动态选路逻辑。
两种明文导出都可能包含节点口令和密钥，请勿发到公开平台。

### 按网络选出口

需要配套增强内核。可在 [Proxy Group] 中，接着上述三个组增加下面一行。

    ByNetwork = subnet, default=AI-Smart, TYPE:WIRED=AI-Fixed, TYPE:WIFI=Video-Smart

将示例最后一行换成 FINAL,ByNetwork。接入有线网络时走手选组，Wi-Fi 走视频组，无法识别时走 AI-Smart。
可在策略组里加接口、网段和网关条件，按实际环境修改。切换网络后，新连接重新匹配。
系统权限或虚拟网卡可能影响识别。请设置可靠的 default。若临时固定，点「恢复自动」后再观察网络改变。

### 订阅与配置模块

订阅管理中填写完整的 HTTPS 链接，无需勾选「将单条 HTTPS 地址作为代理节点导入」。
如果系统 DNS 返回模拟地址，可点「用加密 DNS 重试」。仅把订阅域名发给 Cloudflare 查询。
勾选「以后此订阅遇到模拟地址时也使用」后，授权只在同一域名和端口生效，可以在编辑订阅时撤销。
在「配置文件 → 配置模块」点「试用示例」或「添加模块」。可读取本地 .sgmodule 和受支持的远程模块。
模块按顺序排在原分流规则前面，停用后恢复下层规则。远程定时更新默认关，间隔填 0 关闭。
纯规则的自动应用需另外允许。新增未批准的出口、DNS 或调试内容时保留旧版，需手动核对。
托盘常驻时仍可检查到期项目。锁定、未保存更改或保存失败可能暂停刷新。彻底退出后定时检查会停止。

### 查看分流与卡顿

在「路由规则」做分流测试。推演不产生目标请求。切到「连接」，点击活跃行查看真实出站链，按 Esc 收起。
「连接 → 历史与统计 → 视频诊断」可读取配套扩展记录的播放器 JSON。
扩展另放在交付目录的「视频诊断」中，需自行选择安装。使用说明和权限范围见同目录的「使用说明.md」。
在「配置文件 → HTTP 调试」里可试验改写、映射、请求或响应断点和脱敏摘要。仅处理明确选择的测试请求。
请先用内置示例。同意加载模块不会把脚本装到系统，也不会解密其他应用的 HTTPS 连接。

### 保存、升级与退出

安装版和免安装版共用同一 Windows 用户的存档。默认由 Windows DPAPI 保护，文件在 %LOCALAPPDATA%\infin\native\state.bin。
设置密码后从「安全与备份」解锁。需要迁移到其他电脑时使用加密备份。回退应用不会回退配置。
关闭窗口会保留托盘。点击图标可恢复。彻底退出请选择托盘「停止并退出」。Ctrl+O 进入订阅管理，Ctrl+Q 退出。
「内核管理」可管理标准内核。切换到标准内核会缺少部分增强功能。已有受管版本时请核对本次实际使用的内核。
软件本体、内核、订阅分别更新。本地试用版没有向 GitHub 发布，应用本体不会从该仓库自动下载本次构建。
建议使用 Windows 10 22H2 或 Windows 11 x64 及 WebView2 Runtime。主窗口为原生 Win32，编辑器按需加载。
请保留完整 app 和 notices 目录。安装包未做发行签名。首次使用前请核对 SHA256SUMS.txt。

## 设置 Smart

在工作台导入节点，在「策略组」选择 Smart 后保存并启动。按需填写权重，例如 `Premium:0.9;Backup:1.3`。从左到右匹配节点名，第一条命中生效，正数系数越小越优先。开启定时测延迟后，Smart 每轮通过最多 12 个节点访问 gstatic。查看「动态策略实况」了解当前评分和样本。

- 「首次选路前等待测速」独立于定时测试，默认关闭。开启后首次连接至多等待 8 秒，若没有节点通过 gstatic 测试，本次连接会失败，稍后新连接可重试。
- 运行时「代理节点 → 测延迟」会把成功和失败反馈给 Smart，主动取消除外。完整的 4 MiB 下载测速结果只作辅助参考。
- 「动态策略实况 → 调整」可临时固定或避开某节点。固定后只用该节点，避开时会最后尝试。点「恢复自动」清除本组临时操作，已有连接不受影响。
- 「选路记录」显示最近 80 条站点、协议、节点和选路原因。只有 IP 时会查本地 ASN 表，参考同一自治系统的记录。选路记录和临时操作随内核重启清空。

UDP 发送后约 3 秒无响应时，后续新包可重新选路，旧包不会重复发送。TCP 建连变慢时可提前尝试备用线路。Smart 从收到首字节起记录首个 1 MiB 的传输用时。下载反复变慢会让后续连接尝试其他线路，多线均慢时暂停按此原因换线。只有能读取上游 TCP 样本时才计入重传惩罚。使用本地增强内核时，Hysteria 2 和 TUIC 还可使用连接级的 QUIC 确认和丢包统计。缺少计数时显示未采集。详见[Smart 使用教程](https://github.com/allexxex/infin/blob/v0.2.4/TUTORIAL-zh-CN.md)。


## macOS

解压通用套件，使用 macOS 13 或更新系统，先执行 `sh build.sh --check`，再执行 `sh build.sh --launch`。需要 Apple 开发工具，当前提供 AppKit 源码和两种架构的本机程序。详见 [macOS 说明](macos/README.md)。

## Linux 图形桌面

选择与机器匹配的桌面包，解压后进入目录执行 `./infin --diagnose` 和 `./infin`。支持 Python 3.8+、PyGObject、GTK 3 和 WebKitGTK 2.40+ 的 WebKit2 4.1 或 4.0 绑定。详见 [Linux 桌面使用](../../docs/Linux桌面使用.md)。

## 无界面 Linux

只需要已有 sing-box 配置时选择独立的 infin CLI。运行 Smart、轮询、按序故障转移时使用同目录的 infin-console。先从「配置文件 → 导出运行方案」取得明文 JSON，用 `chmod 600 runtime.json` 限制权限，保管好节点凭据。

```sh
./infin-console --core ./sing-box --profile ./runtime.json --check-profile
./infin-console --core ./sing-box --profile ./runtime.json --port 18652
```

支持配置锁定的受管版本和手动指定的外部版本。首次使用受管内核可把 `--core ./sing-box` 换成 `--auto-update`，以后用 `--managed-core`。默认拒绝方案中设置的 TUN 和系统代理，确需此操作时分别添加 `--allow-tun` 和 `--allow-system-proxy`。更新会重启已有内核时，请先停用原实例。终端 Ctrl+C 退出。运行方案包含导出时的节点和策略，不含后台更新机场订阅的任务。

可选的 `infin-profile.service` 是 systemd 用户服务示例，要求已经安装受管内核、程序在 ~/.local/bin/infin-console、私有方案在 ~/.config/infin/runtime.json。需要时再复制到 ~/.config/systemd/user 并执行 `systemctl --user daemon-reload`、`systemctl --user enable --now infin-profile.service`。撤销方式为 `systemctl --user disable --now infin-profile.service`。不应与托盘同时占用相同端口。

在 Linux 本机终端调用 `GET /api/strategies` 查看选路，用 `POST /api/smart` 调整运行中的节点。见[本机令牌与调用示例](https://github.com/allexxex/infin/blob/v0.2.4/cli/README.md#在终端临时调整-smart)。

## 测试范围

本版验证了 Windows 免安装程序和控制器、Linux x86-64 虚拟机的网络逻辑。Mac 需本机构建，ARM 和各 Linux 桌面环境待实测。见[验收记录](../../ACCEPTANCE-zh-CN.md)和[Smart 代理链指南](../../docs/Smart-0.2.4.md)。

## 在 Windows 构建

复现 0.2.4 增强版请在仓库根目录用 PowerShell 7 执行 `./core-extensions/rebuild-windows.ps1`，按参数传入源码归档、输出和依赖目录。构建标准内核版可先运行 `node build.cjs`，进入 host 执行 `go run ./cmd/build`。确保 PATH 内有 LLVM-MinGW 的 x86_64 交叉工具，运行 `platforms/desktop/windows/build.ps1 -CorePath <官方 1.14.9 Windows x64 程序>`。脚本使用受 SHA-256 约束的头文件和 WebView2 SDK。用 WiX 3.14.1 执行 `package-msi.ps1 -SourceDir <构建输出目录> -OutputFile <目标 MSI> -WixDir <WiX 目录>` 打包。

## 打包桌面版

完整打包需要 Node.js、Go 1.26、可信的 sing-box 1.14.9 解压源码，以及本版 Windows 原生构建。先在仓库根目录执行 `node build.cjs`，然后进入 `host` 目录执行以下命令。已按上文构建 Windows 时，可通过 `--windows-dir` 指向包含 `infin.exe` 的输出目录。

```sh
go run ./cmd/build
go run ./cmd/package desktop --source /path/to/sing-box-1.14.9 --out ../packages/desktop-0.2.4
```

输出目录需要使用新路径。打包成功后会生成 Windows x64 ZIP、Linux amd64、arm64 和 armv7 桌面包、一个 macOS 双架构本机构建套件，以及 `SHA256SUMS.txt`。Linux 包自带同架构增强内核。Mac 套件包含两个架构的控制台和增强内核，图形应用在 Mac 上编译。打包器会忽略旧的 `INFIN_MENU_DIR`，不会把外部的 `.app` 放进套件。

只需一个平台时，在 `host` 中选用下面一条命令。只准备 Mac 套件时可直接运行最后一条，脚本会在临时目录重新构建页面和控制台。

```sh
go run ./cmd/package desktop --platform windows --windows-dir /path/to/windows-build --out ../packages/windows-0.2.4
go run ./cmd/package desktop --platform linux --source /path/to/sing-box-1.14.9 --out ../packages/linux-0.2.4
go run ./cmd/package desktop --platform macos --source /path/to/sing-box-1.14.9 --out ../packages/mac-0.2.4
```

- `--offline` 让打包器仅使用已缓存的 Go 模块。`--bin` 改变控制台和默认 Windows 原生构建的查找根目录，默认为 `../bin`。
- 复用同一版本已验收的文件时，可用 `--linux-cores <目录>` 指向含 `amd64/sing-box`、`arm64/sing-box` 和 `armv7/sing-box` 的目录，或用 `--macos-kit <目录>` 指向 `prepare-kit.cjs` 生成的 `infin-0.2.4-macos-local` 目录。两者都提供时可省略 `--source`。请先核对来源，预构建文件的架构和校验值无法证明其来自哪次源码提交。
- 运行 `go test -count=1 ./cmd/package` 检查打包逻辑。若已具备三个构建目录，将 `INFIN_PACKAGE_TEST_BIN`、`INFIN_PACKAGE_TEST_CORES`、`INFIN_PACKAGE_TEST_KIT` 分别设为上面三个目录的绝对路径，可在临时目录完整复验五份桌面包。
- 不带参数的 `go run ./cmd/package` 仍只生成六份控制台包，供使用独立内核的场景使用。
