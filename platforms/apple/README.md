# infin 0.3.30 R1 · iOS、iPadOS 与 tvOS 预览版

在 iPhone、iPad 和 Apple TV 上导入或刷新 Clash 订阅时，VMess `auto` 在 TCP、gRPC、WebSocket 等传输上均使用 AES-128-GCM。原生 sing-box JSON 和明确指定的加密方式保持原样。旧存档未记录来源格式，已有节点请刷新订阅或重新导入。

**本次请手动更新，先备份。** 主界面「应用更新」默认每日检查 Apple 预览标签。iPhone、iPad 及 Apple TV 的公开 IPA 均未签名。请使用原开发团队、应用标识和扩展标识完成签名安装。

**未上真机验证。** Smart 设置可输入允许和排除的地区码，例如 JP,SG。策略文件支持 `include-exit-country="JP,SG"` 和 `exclude-exit-country=US`。入口或出口为 Smart 的链按整条路径判断。IPv4 和 IPv6 独立检测，只允许通过验证的 TCP。启用筛选会通过候选线路访问 ipify，地区在本地判断。

> **iOS 预览版未上真机验证。** 尚未在 iPhone 或 iPad 实测安装、系统 VPN 授权、DNS、网络切换和实际收发流量。

适用于 iOS、iPadOS 17 和 tvOS 17 及以上的原生 SwiftUI 源码。可在 Mac 上生成 Xcode 工程并自行签名。[iOS 公开构建](https://github.com/allexxex/infin/actions/workflows/ios-preview.yml) 提供未签名的 iOS 与 tvOS 真机目标，源码包不含证书或预编译 XCFramework。

## 0.3.16 R1 手机概览与 VPN

- iPhone 和 iPad 使用原生 SwiftUI 概览。连接后暮色富士切换为青绿色，开启系统「减弱动态效果」时直接切换。Apple TV 保留原有遥控器布局。
- 连接时通过系统扩展消息读取内核的上传、下载和活跃连接数。首个样本只显示累计值，第二个样本起显示速率。「—」表示还没有可用读数。离开概览或进入后台时暂停刷新。
- 首次连接时按系统提示允许添加 VPN 配置。后续优先复用匹配且启用的配置。更改局域网绕过设置、停用或移除系统配置后，可能需要重新授权。每次连接前都要由你点击按钮。
- 保存后由本机钥匙串密钥解锁，不要求额外的工作区密码。请保留原始订阅和规则文件。卸载、换机或丢失设备密钥后，可能无法重新打开本机副本。
- 在 Windows 上完成 iOS ARM64 的 Go 包交叉编译、Swift 语法解析、Foundation 测试及回环测试。Xcode 编译结果可查看对应提交的公开构建日志。编译检查无法确认设备上的网络行为。

## 网页导入和链式代理

- 从网页打开 `infin://import?url=https%3A%2F%2Fexample.org%2Fteam.conf&name=Team` 会预填配置草稿。核对来源后点「预览配置」，检查节点、策略组和规则，再点「确认保存」。网络来源须为无需重定向的 HTTPS 链接。请勿把真实订阅凭据写入公开网页。
- 使用 `Tests/web-import.conf` 查看示例。把链路写成 `Relay = chain, Smart, JP-01` 可以自动选择入口。改为 `Relay = chain, JP-01, Smart` 可以自动选择出口。Smart 会排除已固定的节点。请将节点与链路写入同一文件。
- 从文件导入时保留 Apple 隧道原有的加密 DNS。外部规则列表需先改成内联列表。单独导入 Clash 或 Shadowrocket 订阅时只读取节点。
- 在本机使用 `node Tests/offline.cjs` 可验证订阅和策略解析。链接处理测试已接入 `bash test.sh`，需在安装 Xcode 的 Mac 上验证。尚未完成原生系统唤起、签名和设备连接测试。

## 0.2.4 历史更新

- 在同一份文件中提供节点和策略，开启「同时导入策略组与分流规则」。可在节点或组中用 `underlying-proxy` 指定前置节点或策略组。组内引用会生成保留原节点参数的独立出口，连同原节点最多 64 个。连接需要前置代理的节点时请保持文件策略模式。测速需先连接当前隧道。
- 文件策略支持在导入预览或「分流与更新」中单独确认使用 Smart 测速参数。未确认时保持默认值。支持 `[General]` 的 `proxy-test-url`、`test-timeout` 及节点的 `test-url`、`test-timeout`。节点参数逐项覆盖全局值。仅允许通过 HTTPS 访问 www.gstatic.com、connectivitycheck.gstatic.com、www.google.com 和 cp.cloudflare.com 的 `/generate_204`，超时为 0.1 至 10 秒。已允许的设置变化时，订阅刷新会暂停替换，需重新预览。
- 系统报告切网时，Smart 会清除旧网络的评分并按已授权的定时设置安排复测。已连接隧道的完整下载测速结果只反馈给包含该节点的 Smart 组。上传、断开时的单独测速、取消和过期结果不会写入评分。
- 在 Windows 上完成 Swift 6.2.3 的 iOS 与 tvOS 语法解析、Foundation 配置测试和 Go 桥接回环测试。模拟前置线路握手中断后，另一线路完成了 1 MiB 下载并更新 Smart 评分。Apple 设备安装与系统 VPN 授权仍需使用 Apple SDK 和真机验证。

Smart 会在 TCP 建连迟滞时分批尝试最多三条线路，业务数据仅发给获选线路。UDP 自动排除仅支持 TCP 的节点。若多条线路访问同一站点都持续变慢，Smart 会减少轮换，并在恢复后重新比较。仅在允许定时检测的情况下，Smart 才会预热、切网复测并按五分钟周期检测。

跨网连接可使用标准 WireGuard 客户端，Apple 端未提供原生中继服务端。HTTPS 调试入口仅在桌面和 Android 提供。本次 Apple 交付包括源码和未签名 IPA，尚未在 Apple SDK 下签名或完成真机验证。

## 先了解设备差异

| 功能 | iPhone、iPad | Apple TV |
| --- | --- | --- |
| 使用 HTTPS 订阅和管理多份配置 | 支持 | 支持 |
| 粘贴节点、Base64、sing-box JSON、Clash YAML | 多行文本、文件 | 适合分享链接和单行 JSON |
| 扫码与分享 | 读取相册二维码图片，显示单节点二维码，导出完整节点 JSON | 在电视上显示手选节点二维码 |
| 操作方式 | 触控，宽屏 iPad 双栏 | 原生遥控器焦点、系统键盘 |
| 本地保存 | 应用支持目录中的加密文件 | 加密缓存，系统可回收，请留存原始订阅 |
| 规则模块 | 粘贴或导入 UTF-8 文件，预览后启用 | 逐行输入，预览后启用 |
| 节点测速 | 断开或由本次应用连接后可单测、批测 | 同样支持，遥控器操作待实测 |
| VPN | 系统 Packet Tunnel + Libbox，须签名实测 | 同样需要签名和真机验证 |

默认只导入节点。也可明确选择带策略组与规则的完整配置，或让新规则复用当前节点。App 使用自带的离线 JavaScriptCore 解析组件，不执行订阅脚本，不替换全局 DNS 或监听设置。支持的节点包括 Shadowsocks、VMess、VLESS、Trojan、Hysteria2、TUIC、SOCKS、HTTP、AnyTLS、Snell 4/6、SSH 和应用内 WireGuard。SSH 需固定主机公钥，支持内联加密私钥。Apple 端不加载外部插件。

## 解压与校验

下载独立源码套件时，把 ZIP、README.md 和 SHA256SUMS.txt 放在同一空目录。在该目录打开 macOS 终端，先核验文件，再用系统工具解压。

```bash
shasum -a 256 -c SHA256SUMS.txt
ditto -x -k infin-apple-0.3.30-r1-source.zip .
cd apple
```

解压后 `apple` 下应能看到 `App`、`Bridge`、`Shared`、`Tunnel`、`Tests`、`project.yml` 和构建脚本。已有工程目录时请另选空目录，以免混入旧框架。以下命令均从 `apple` 执行。

## 一次性构建

在 Mac 上安装完整 Xcode 16 或更高版本、iOS SDK、Go 1.26.12、Node.js 22 或更新版本，以及 XcodeGen 2.41 以上。先在 Xcode 中完成首次启动和组件安装。确认 `xcode-select -p` 指向完整 Xcode。只构建 iPhone 和 iPad 时使用下方命令。需要 Apple TV 时，另装 tvOS SDK 并将 `bash build.sh ios` 换成 `bash build.sh all`。

在解压出的 `apple` 文件夹中运行以下命令。构建脚本需要访问 GitHub、Go 模块代理和校验服务。使用 `bash` 调用即可，不依赖 ZIP 内的执行权限。

```bash
bash test.sh
bash build.sh ios
open Infin.xcodeproj
```

- `test.sh` 执行离线解析、Go 策略、Swift 配置和模块测试。下方列出了可选内核验证。测试只使用合成数据和回环服务，不修改系统 VPN。
- `build-engine.sh` 获取官方 [sing-box v1.14.9](https://github.com/SagerNet/sing-box/releases/tag/v1.14.9) 的固定源码包，核对 SHA-256 后再解压。它用上游的 gomobile 分支 v0.1.13 编译整个 `Bridge` 包，生成包含真机切片的 `Frameworks/Tunnel.xcframework`。修改适配层后应重新运行 `bash build-engine.sh`。 0.2.1 起支持运行中测速并调整了启动和网络通知的参数，不能混用旧版框架。
- `bash build.sh ios` 在临时目录中限定 gomobile 只探测 iOS SDK，生成真机 ARM64 框架并对 Infin 执行无签名构建。原始模块缓存保持不变。切换到 `bash build.sh all` 会重建包含 tvOS 切片的框架并构建两个应用。模拟器不在本次构建目标中。
- `CI/apple.yml` 为可选的手动构建工作流。将源码包作为独立仓库根目录时，复制到 `.github/workflows/apple.yml` 才可运行。完整仓库使用 `.github/workflows/apple-preview.yml` 进行预览版检查。
- Apple 端内核随应用一起签名，不在安装后下载或替换可执行代码。升级时需复核上游 API，更新源码版本、摘要与测试，再重新构建签名。

### 已有缓存时离线复测

ZIP 包含项目源码、内核补丁、数据表、资源与许可。Xcode、系统 SDK、上游 sing-box 源码和 Go 依赖缓存需另行准备。离线复测请使用已完成过可信构建的本机环境，保留对应 `.build/sing-box-1.14.9.tar.gz` 和已经过验证的 Go 模块缓存。

```bash
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local bash test.sh
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local bash build.sh
```

这些开关只用于可信离线缓存，不在线查询 Go 校验服务。上游源码压缩包仍按固定 SHA-256 检查。`Bridge/Tools/go.mod` 和 `go.sum` 固定了构建工具的版本和依赖摘要，许可见同目录的 `gomobile-LICENSE.txt`。缺少依赖时请回到正常构建步骤。`GOPROXY=off` 下构建脚本不会下载缺失的压缩包。

### 可选的完整内核复测

把两个环境变量设为与当前 Mac 架构匹配的本机可执行文件绝对路径。两者可以独立设置。

```bash
export SING_BOX_TEST="/path/to/stock/sing-box"
export SING_BOX_EXTENDED_TEST="/path/to/infin/sing-box"
bash test.sh
```

- `SING_BOX_TEST` 使用标准 sing-box 1.14.9 校验普通配置和回环分流。标准内核不能解析 `infin_subnet` 等扩展字段。
- `SING_BOX_EXTENDED_TEST` 使用包含本版补丁的增强 1.14.9，校验网络策略组、模块合并、命中提醒和扩展域名条件。未设置时，解析、Swift 序列化和 Go 桥检查仍运行，增强内核校验子项会明确显示 `SKIP`。把原版内核填到此处会导致检查失败。
- `test.sh` 会用模拟网络事件检查实际的路径回调和配置恢复。将固定版本的官方源码包置于 `.build/sing-box-1.14.9.tar.gz` 后，还会运行嵌入式内核的接口、网段和网关匹配以及回环测速测试。也可单独运行 `bash Tests/test-box.sh /path/to/sing-box-1.14.9.tar.gz`。脚本会先核对源码摘要。只有 Go 依赖均已缓存时，整个过程才可离线完成。

## 在真机上运行

1. 打开生成的 `Infin.xcodeproj`，在 Project 的 Build Settings 将 `INFIN_BASE_ID` 从 `net.example.infin` 改为团队自己的唯一前缀。保留应用的 `.mobile` 和 `.tv` 后缀，以及扩展的 `.Packet` 后缀。
2. 在 Signing & Capabilities 中给 `Infin` 和 `InfinPacket` 选择同一开发团队。两个 Target 各自需要唯一的 App ID 和允许 Network Extensions → Packet Tunnel 的描述文件。仅测试 iOS 时无需配置另外两个 tvOS Target。详见 [Apple 开发者能力表](https://developer.apple.com/help/account/reference/supported-capabilities-ios) 和 [Packet Tunnel 说明](https://developer.apple.com/documentation/networkextension/packet-tunnel-provider)。无签名构建仅用于编译检查。
3. iPhone 和 iPad 选 `Infin`，Apple TV 选 `InfinTV`。选中已配对的真机，运行并查看首次启动情况。此工程未包含商店上架所需的全套图标、隐私材料及分发签名。
4. 在应用中点「添加配置」。使用网络订阅时，仅输入受信任的最终 HTTPS 地址，服务端跳转会被拒绝。导入文本或文件时关闭「使用 HTTPS 订阅」。二维码图片中应包含节点数据，若是订阅地址，请改用上面的地址输入框。
5. 点「预览节点」，看清解析警告和节点数量，确认后保存。打开「出口」可切换节点。默认手动选择，自动模式最多纳入 64 个节点，Libbox 每 5 分钟以 `https://www.gstatic.com/generate_204` 做 URLTest，切换容差 80 毫秒。
6. 在「分流与更新」中设置局域网直连、域名后缀和 DNS。默认使用 Cloudflare DoH，解析代理服务器本身的域名直连 `1.1.1.1`。该地址不可达时，域名节点可能无法启动。普通 DNS 可选随节点发送。嗅探无法识别域名时，域名例外不保证命中。
7. 回首页点「连接 VPN」，按系统提示授权。只有系统报告隧道状态变化才会显示已连接。另用实际网络请求验证出口与 DNS。结束后点「断开 VPN」，再调整节点、策略或配置。系统设置直接启动不带应用传递的运行参数，请从 infin 内连接。

### 混合订阅和 WireGuard

- 只导入节点时，预览会按行号或序号列举格式错误，说明未导入的节点及原因。核对数量后可仅保存可用节点，原配置保留。整份策略中有不受支持的节点时需先修正文件，刷新遇到跳过项也会保留原订阅。
- 可使用单份 WireGuard `[Interface]` 和 `[Peer]` 配置、sing-box JSON 的 `endpoints`、Clash 的 WireGuard 节点，或在同一份策略中使用 `[WireGuard 名称]` 与 `section-name`。Apple 构建和测试均启用 `with_wireguard`。内核按原标签引用端点，手动、Smart 及其他支持的组均可选用。
- 只接受应用内隧道，拒绝监听端口、系统网卡、外部密钥文件和额外拨号路径。`AllowedIPs` 只决定端点内部如何选对端。若要访问隧道内的私有地址，请在「分流与更新」确认局域网直连例外不会先匹配。若仅允许内网网段，公网测速目标可能不可达。
- 可指定一个 IP 地址作为隧道专用 DNS，必须在该端点的 `AllowedIPs` 内。它只为交给这个端点的域名解析，查询经同一 WireGuard 隧道发送。全局 DNS、代理服务器本身的解析仍由应用设置管理。导出的 `infin_dns` 字段依赖增强内核。导出文件或二维码可能含私钥，不要公开。

## 同一份文件里的策略组与分流

在「添加配置」开启「同时导入策略组与分流规则」。粘贴完整文本或填写直接返回配置的 HTTPS 地址，点「预览配置」。确认组、成员、最终出口和 Smart 定时检测，保存后再连接。下面只演示语法，两条回环地址不会连接真实服务，请替换成自己有权使用的节点。

```ini
[Proxy]
one = socks5, 127.0.0.1, 8811
two = socks5, 127.0.0.1, 8822
[Proxy Group]
AI-Fixed = select, one, two
Smart = smart, one, two
Video = smart, two, one
[Rule]
DOMAIN-SUFFIX,example.org,AI-Fixed
DOMAIN-SUFFIX,example.net,Video
FINAL,Smart
```

1. 在「出口 → 配置分流」展开成员。断开时可设置各手选组。单独点「切换到单节点模式」里的节点会停用配置分流，重新选「配置分流」可恢复。
2. 连接时在首页或组内进入相应 Smart 组，查看选路、分别推演 TCP 和 UDP，或临时固定成员。控制按组隔离，最近一次结果只适用于相应站点和网络类型。
3. 整份配置最多 64 个节点、24 个组、512 条规则。外部规则请写入同一文件的 `[Ruleset 名称]` 段。Apple 端不从配置下载 policy-path 或外部规则集，不导入桌面进程条件、DNS、监听或脚本。提前拒绝优先于一般规则。局域网和本机指定直连例外排在普通文件规则前。
4. 文件中的 Smart 组默认开启定时测速，预览时可关闭。在「分流与更新」也能调整。单独选择全局 Smart 时使用另一套设置。订阅刷新按名称保留手选项，无法保留时停止替换，回到预览核对。前台定时刷新与 VPN 中的主动测速各有独立开关。

## 只添加策略组，沿用本机节点

1. 先选中已有 1–64 个节点的配置。打开「添加配置」，依次开启「同时导入策略组与分流规则」和「使用当前配置的节点」。
2. 粘贴不含 `[Proxy]` 的组和规则，或打开「从 HTTPS 读取一次组和规则」。在本机输入时也可点「填入 Smart 示例」。
3. 在预览中核对出口，点「确认另存为本地配置」。原订阅和刷新计划不变。新配置复制此时的节点，既不保存两个来源地址，也不跟随原订阅刷新。节点在预览后发生变化时须重新预览。

下面的例子要求当前配置已有 `hy2` 和 `vmess` 两个节点。`AI-Fixed` 供手选，`Smart` 和 `Video` 各自学习，`Home` 按活动网络选择。

```ini
[Proxy Group]
AI-Fixed = select, hy2, vmess
Smart = smart, hy2, vmess
Video = smart, vmess, hy2
Home = subnet, default=Smart, TYPE:WIRED=Video, TYPE:CELLULAR=AI-Fixed
[Rule]
DOMAIN-SUFFIX,example.org,AI-Fixed
DOMAIN-SUFFIX,example.net,Video
FINAL,Home
```

`subnet` 按配置顺序匹配活动接口类型、接口名、设备获配的地址或系统提供的网关，未命中则走组内默认出口。Apple TV 的有线网和 Wi-Fi 根据系统路径类型区分。扩展在多条路径中优先采用网关明确所属的物理接口，排除回环和 utun。无法确认接口时使用组内默认出口，缺少可信网关时跳过网关条件。保存后再次启动会重新识别当前网络。

在 `[Rule]` 或本地规则模块中，也可将 `SUBNET,INTERFACE:en*,Smart`、`SUBNET,TYPE:CELLULAR,AI-Fixed`、`SUBNET,IP-CIDR:192.0.2.0/24,Video` 或 `SUBNET,ROUTER:192.0.2.1,Video` 各写一行，放在 `FINAL` 之前。示例网段、网关和策略名请换成自己的。IPv6 网段可用 `IP-CIDR6`。扩展不读取 SSID 或 BSSID，策略组中此类条件不会命中，导入预览和组内会显示限制。单独引用 SSID 或 BSSID 的路由规则不予导入。

## 在现有配置上加规则或撤销

已有文件策略时，断开 VPN 并结束测速，在首页进入「本地规则模块 → 添加本地模块」。可直接输入一条规则，也可以粘贴下方文本。iPhone 和 iPad 能打开 UTF-8 本地文件，电视端用「追加一行」。

```ini
#!name=工作
[Rule]
DOMAIN,office.example.org,Smart
RULE-SET,Internal,DIRECT
DOMAIN,bad.example.org,REJECT,pre-matching

[Ruleset Internal]
DOMAIN-SUFFIX,internal.example.org
```

- 点「预览合并结果」，核对出口、规则数和提前拒绝，再点「保存并启用」。示例需要已有 `Smart` 组。`PROXY` 必须有同名组，可直接改用实际组名或节点名。
- 可编辑、上移、下移、停用或删除。启用的模块从上到下匹配，之后匹配原文件。提前拒绝在普通规则前执行，纯域名拒绝也可影响隧道内的 DNS。局域网和手工直连例外先于普通模块规则。
- 模块跟随当前加密配置，仅在「配置分流」模式应用。停用全部模块即可恢复原路由。订阅换序后按节点或组的原名重新查找，正在使用的出口消失或重名会阻止本次更新。先修改或停用相关模块再刷新。
- 每份配置最多 12 个模块，单个最多 64 KiB、256 条规则，原文合计最多 256 KiB。启用后和原文件合计最多 512 条规则，仍受运行配置大小限制。
- 只接受 `[Rule]`、同模块的 `[Ruleset 名称]` 和名称等基本说明。不会执行脚本、下载列表或加载远程更新。包含 `FINAL`、节点、组、DNS、MITM、改写段、参数替换或其他不支持的字段时拒绝整个模块。

## 单个节点和批量测速

从首页或「出口」打开「节点测速」。点一个节点即可单测，或先选择策略组、按名称筛选，再点「测试筛选结果」。文件策略还可以从组内点「测试组内节点」。结果可按延迟或速度排序。

| 状态 | 可测试范围 |
| --- | --- |
| VPN 已断开 | 按需逐个建立临时出站，无需启动 VPN。可单独勾选直连对照，UDP 不提供直连对照。节点域名解析可能直连 Cloudflare。 |
| 已在本次应用中连接 | 由运行中的扩展使用已装载的实际节点，不切换正常出口，不提供直连对照。手动模式只载入所选节点。 |
| 系统仍显示已连接，但应用进程曾退出 | 无法确认运行配置与节点顺序，请在 infin 内断开后重连。 |

延迟项通过 `www.gstatic.com` 测试 HTTPS 首响和复用。UDP 通过节点向 `1.1.1.1:53` 发送 `example.com` 查询。上传和下载使用 `speed.cloudflare.com` 的合成数据，每项 1–64 MiB、1–8 条并发流，每批最多 256 MiB，协议开销另计。开始传输或加测直连前须确认。

离开页面、切换网络、应用进入后台或改变隧道状态会停止当前批次。也可以点「停止测试」。测速消息仅携带会话、批次、节点序号、操作与预算，不传节点密钥、地址或配置。普通测速不会手动切换节点。若希望操作 Smart 评分和临时固定，请使用对应组的 Smart 控制页。

## 出口策略

打开「出口」后选择下列模式。断开 VPN 后可以切换策略。多节点模式最多支持 64 个独立代理节点。

| 模式 | 工作方式 |
| --- | --- |
| 配置分流 | 按文件中的有序规则和最终出口分流，可使用多个独立 Smart 组 |
| 手动 | 只走手选节点 |
| 自动测速 | 使用内核 URLTest，定期发送测试请求 |
| Smart 智能选择 | 结合实际首个响应时间、连续失败和历史衰减排序。相近表现时优先沿用同一服务的出口 |
| 按序故障切换 | 默认按订阅顺序，暂时降低故障节点的优先级 |
| 轮询分配 | 每个新连接轮换起始节点，避开近期失败的出口 |

Smart、按序与轮询在扩展内运行。扩展校验出口、成员和直连例外后，创建绑定在 127.0.0.1 的随机端口，使用每次启动单独生成的 SOCKS 凭据分派流量。没有开启 Clash 管理接口。学习记录仅在当前会话有效。目标有域名时按服务归类，仅有 IP 时独立计分，并通过内置的 IPtoASN 数据表（PDDL 1.0）参考同一自治系统的出口记录。查询在本地完成。

选择 Smart 后进入「分流与更新」。权重留空即可自动选路，也可填 `Premium:0.9;Backup:1.3`。按原节点名称匹配，第一条匹配的正则生效，正数系数越小越优先，未命中取 1。最多 32 条，共 4096 字节。应用把原名和策略选项单独传给隧道，内核配置仍用 `edge-N` 标签。可开启「每 5 分钟测延迟」，通过节点访问 `https://www.gstatic.com/generate_204`。此选项默认关闭，开启后会产生少量流量。超过 12 个节点时每轮最多测试 12 个，兼顾常用和长时间没测的节点。

「首次连接前先测速」和定时测试可分别开启，默认都关闭。启用前者后，同组首次请求共用一轮测试，最多等待 8 秒。至少一个出口通过后才开始选路。测试失败会拒绝本轮请求，稍后发起新请求时重试。若所处网络无法访问测试站，请关闭该选项。

连接后从首页打开「Smart 选路与临时控制」。选择节点可手动测试并更新评分，或临时固定、避开。固定时只使用该节点，避开的节点仅在其余出口都失败时尝试。可选 15 分钟、1 小时或直到断开。点「恢复自动并清除临时设置」提前撤销。控制只影响新连接，保留原来的学习记录。点「刷新状态」可查看首测进度和最近 80 条选路记录，包含站点、协议、节点与原因。这些信息仅在当前会话经系统隧道消息传递，不写入订阅或 VPN 偏好。

Smart 在握手异常变慢时可提前尝试备用节点。跟踪单个 TCP 连接前 1 MiB 的到达耗时，若持续明显慢于同一服务近期表现，会尝试其他出口。另一条线路也很慢时，暂缓对该服务的换线。仅对能够观测的上游 TCP 连接使用重传计数。内置 DoH 引导 DNS 可用于部分域名节点的上游观测。UDP 和特殊拨号选项也可能没有该样本。

TCP 只在连接尚未确认前尝试其他出口，不重放已发送的业务数据。UDP 建立关联失败时可以换节点，发出后的数据报不会重新发送，三秒内没有回包会影响后续关联的选择。仅含代理节点的组全部失败时不会自动改走直连。明确将 DIRECT 纳入策略时另按配置执行。

## 使用边界与验证

- 节点库采用 AES-GCM 加密，密钥放在设备钥匙串。应用通过会话启动参数向扩展传递一份运行配置，系统 VPN 偏好中不保存订阅地址。Libbox 运行目录位于扩展临时目录，停机和下次启动前尝试清理。异常终止可能暂时留下运行快照。
- 分享的 JSON 和二维码是明文凭据。TV 二维码仅包含手选的一个节点，不含订阅源、全局分流策略和其他节点。复杂节点可能超出二维码容量。
- 订阅输入上限 2 MiB，运行配置上限 192 KiB，本地编码后配置库上限 24 MiB。默认手动刷新。开启周期后，应用仅在前台、VPN 断开且没有测速任务时检查当前配置。解析不完整、TLS 校验关闭、手选节点消失或启用模块引用的出口缺失时保留旧版本。
- 没有启用常驻后台定时器、按需连接、静默重连、全局断网保护、远程管理端口或远程 shell。
- 隧道使用 gVisor，提供 IPv4 和 IPv6 默认路由，并启用 [Apple 的 enforceRoutes](https://developer.apple.com/documentation/networkextension/nevpnprotocol/enforceroutes)。iPhone 和 iPad 的系统本地网络例外跟随「局域网地址直连」。引导 DNS 和主动设置的直连例外仍然直连，不承诺覆盖系统保留流量。扩展只有在 Libbox 成功打开 utun 并启动服务后才报告启动成功。
- 0.2.1 的历史验收已通过 Swift 6.2.3 的 iOS 与 tvOS 源码语法解析、Windows Foundation 配置与模块测试，以及 Go 适配层的 Darwin、iOS arm64 交叉编译和 Objective-C 绑定生成。离线回环覆盖多 Smart 选路、固定与撤销、文件配置、网络组和规则模块。两个本地 SOCKS 服务验证单测顺序、延迟与复用、UDP、上传下载和原出口不变。阻塞握手夹具在 Go 竞态检测下验证取消、切网与关停。
- Swift 状态与消息测试使用系统服务替身，跨平台解析使用独立 JS 引擎。公开构建检查 Apple 设备目标，尚无签名真机结果。
- 真机验收建议逐项测试首次授权和拒绝授权、切换 Wi-Fi 或蜂窝网络、IPv4/IPv6、DNS、断开后系统网络恢复、刷新失败保留原配置、设备重启后的加密库读取，以及 TV 遥控器完整焦点路径。 连接中批测时另核对选中出口保持不变、应用退到后台会停测、强退重开后需重连才能再次使用隧道测速。

- 0.2.0 的六种模式已通过旧版 Swift 序列化、新版解码与再次保存的迁移测试，保留当前配置、手动选择、Smart 权重、DNS 及定时设置。系统钥匙串和升级后的 VPN 授权需用真机复核。
- 以增强核心作为本机回环对端，已在隔离夹具中复测 WireGuard 直连端点和 Smart 分配的 TCP、UDP 回显，以及端点专用 DNS。`Tests/test-box.sh` 在 `SING_BOX_EXTENDED_TEST` 存在时才启动仅绑定本机的临时测试对端。另已验证加密 SSH 密钥的正确与错误口令。

## 源码与许可

WireGuard 使用上游 sing-box 固定的 `github.com/sagernet/wireguard-go` 依赖，许可见 解压后的 `Bridge/wireguard-go-LICENSE.txt`。Apple 适配仅增加端点验证和隧道内 DNS，不提供对外网关。

`App/Resources` 中的节点、组和路由解析组件来自当前项目。完整工作区内可从 infin 根目录同步，并在 `platforms/apple` 下重新测试。

```bash
node platforms/apple/Bridge/sync.cjs
cp assets/js-yaml.min.js assets/js-yaml-LICENSE.txt platforms/apple/App/Resources/
```

同步脚本也会更新 Go 策略引擎和内核补丁。同步后检查差异，重新构建内核并复测。独立源码包已经包含所需副本。

js-yaml 许可见 `App/Resources/js-yaml-LICENSE.txt`。`Bridge` 中的 `libbox-LICENSE.txt`、`sing-quic-LICENSE.txt`、`quic-go-LICENSE.txt`、`Go-LICENSE.txt`、`x-net-LICENSE.txt`、`x-sys-LICENSE.txt` 及 `GPLv3.txt` 随源码附带。ASN 和国家地区表的来源与摘要见 `Bridge/ASN-NOTICE.md`。分发链接后的程序前需核实相应许可和源码提供要求。

可参考 [Apple Packet Tunnel](https://developer.apple.com/documentation/networkextension/nepackettunnelprovider)、[Apple VPN 管理接口](https://developer.apple.com/documentation/networkextension/netunnelprovidermanager)、[上游 Libbox 接口](https://github.com/SagerNet/sing-box/tree/v1.14.9/experimental/libbox) 及 [上游构建入口](https://github.com/SagerNet/sing-box/blob/v1.14.9/cmd/internal/build_libbox/main.go)。
