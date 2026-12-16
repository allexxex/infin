# infin · iPhone、iPad 与 Apple TV

这是用于 iOS / iPadOS 17 及 tvOS 17 以上设备的原生 SwiftUI 源码包。解压后可在 Mac 上生成 Xcode 工程。当前交付不含已签名的 IPA、Apple 证书或预编译 XCFramework。本版 iOS 与 tvOS 工程已通过 [GitHub Actions 无签名构建](https://github.com/allexxex/infin/actions/runs/49730028679)。尚未验证开发者签名、安装与真机接管。

## 先了解设备差异

| 功能 | iPhone、iPad | Apple TV |
| --- | --- | --- |
| 使用 HTTPS 订阅和管理多份配置 | 支持 | 支持 |
| 粘贴节点、Base64、sing-box JSON、Clash YAML | 多行文本、文件 | 适合分享链接和单行 JSON |
| 扫码与分享 | 读取相册二维码图片，显示单节点二维码，导出完整节点 JSON | 在电视上显示手选节点二维码 |
| 操作方式 | 触控，宽屏 iPad 双栏 | 原生遥控器焦点、系统键盘 |
| 本地保存 | 应用支持目录中的加密文件 | 加密缓存，系统可回收，请留存原始订阅 |
| VPN | 系统 Packet Tunnel + Libbox，须签名实测 | 同样需要签名和真机验证 |

App 直接加载本地 JavaScriptCore 解析组件，不需要网页工作台或远程控制台。导入只提取节点，不执行订阅脚本，也不会载入外部入站、DNS、代理组或路由。暂不支持需要外部插件的节点。支持的节点协议包括 Shadowsocks、VMess、VLESS、Trojan、Hysteria2、TUIC、SOCKS 和 HTTP。特殊传输参数以预览结果为准。

## 一次性构建

在 Mac 上安装完整 Xcode 16 或更高版本、iOS 和 tvOS SDK、Go 1.26.12、Node.js 22 或更新版本，以及 XcodeGen 2.41 以上。先在 Xcode 中完成首次启动和组件安装。确认 `xcode-select -p` 指向完整 Xcode。

在解压出的 `apple` 文件夹中运行以下命令。构建脚本需要访问 GitHub、Go 模块代理和校验服务。使用 `bash` 调用即可，不依赖 ZIP 内的执行权限。

```bash
bash test.sh
bash build.sh
open Infin.xcodeproj
```

- `test.sh` 运行离线解析测试、Go 策略测试和 Swift 原生配置生成测试。把 `SING_BOX_TEST` 设为 Mac 上已安装的 sing-box 1.14.9 的绝对路径，还会执行十组配置检查和本机回环测试。测试不修改系统 VPN。
- `build-engine.sh` 获取官方 [sing-box v1.14.9](https://github.com/SagerNet/sing-box/releases/tag/v1.14.9) 的固定源码包，核对 SHA-256 后再解压。它用上游的 gomobile 分支 v0.1.13 编译 `Bridge/bridge.go`，生成包含真机切片的 `Frameworks/Tunnel.xcframework`。修改适配层后应重新运行 `bash build-engine.sh`。
- `build.sh` 按需生成内核框架，运行 XcodeGen，分别对两个 scheme 执行 64 位真机目标的无签名构建。只需生成工程可执行 `bash build.sh generate`。模拟器不在本次构建目标中。
- `CI/apple.yml` 为可选的手动构建工作流。将源码包作为独立仓库根目录时，复制到 `.github/workflows/apple.yml` 才可运行。完整仓库使用 `.github/workflows/apple-preview.yml` 进行预览版检查。
- Apple 端内核随应用一起签名，不在安装后下载或替换可执行代码。升级时需复核上游 API，更新源码版本、摘要与测试，再重新构建签名。

## 在真机上运行

1. 打开生成的 `Infin.xcodeproj`，在 Project 的 Build Settings 将 `INFIN_BASE_ID` 从 `net.example.infin` 改为团队自己的唯一前缀。保留应用的 `.mobile` 和 `.tv` 后缀，以及扩展的 `.Packet` 后缀。
2. 为应用和对应扩展选择同一开发团队。四个 Target 均需有对应的 App ID 与 provisioning profile，并允许 Network Extensions 的 Packet Tunnel。`Shared/Network.entitlements` 已声明相应能力。无签名构建不会让系统授权 VPN。
3. iPhone 和 iPad 选 `Infin`，Apple TV 选 `InfinTV`。选中已配对的真机，运行并查看首次启动情况。此工程未包含商店上架所需的全套图标、隐私材料及分发签名。
4. 在应用中点「添加配置」。使用网络订阅时，仅输入受信任的最终 HTTPS 地址，服务端跳转会被拒绝。导入文本或文件时关闭「使用 HTTPS 订阅」。二维码图片中应包含节点数据，若是订阅地址，请改用上面的地址输入框。
5. 点「预览节点」，看清解析警告和节点数量，确认后保存。打开「出口」可切换节点。默认手动选择，自动模式最多纳入 64 个节点，Libbox 每 5 分钟以 `https://www.gstatic.com/generate_204` 做 URLTest，切换容差 80 毫秒。
6. 在「分流与更新」中设置局域网直连、域名后缀和 DNS。默认使用 Cloudflare DoH，解析代理服务器本身的域名直连 `1.1.1.1`。该地址不可达时，域名节点可能无法启动。普通 DNS 可选随节点发送。嗅探无法识别域名时，域名例外不保证命中。
7. 回首页点「连接 VPN」，按系统提示授权。只有系统报告隧道状态变化才会显示已连接。另用实际网络请求验证出口与 DNS。结束后点「断开 VPN」，再调整节点、策略或配置。系统设置直接启动不带应用传递的运行参数，请从 infin 内连接。

## 出口策略

打开「出口」后选择下列模式。断开 VPN 后可以切换策略。多节点模式最多支持 64 个独立代理节点。

| 模式 | 工作方式 |
| --- | --- |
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

TCP 只在连接尚未确认前尝试其他出口，不重放已发送的业务数据。UDP 建立关联失败时可以换节点，发出后的数据报不会重新发送，三秒内没有回包会影响后续关联的选择。全部节点故障不会自动转为直连。

## 使用边界与验证

- 节点库采用 AES-GCM 加密，密钥放在设备钥匙串。应用通过会话启动参数向扩展传递一份运行配置，系统 VPN 偏好中不保存订阅地址。Libbox 运行目录位于扩展临时目录，停机和下次启动前尝试清理。异常终止可能暂时留下运行快照。
- 分享的 JSON 和二维码是明文凭据。TV 二维码仅包含手选的一个节点，不含订阅源、全局分流策略和其他节点。复杂节点可能超出二维码容量。
- 订阅输入上限 2 MiB，运行配置上限 192 KiB，本地编码后配置库上限 24 MiB。订阅刷新默认仅手动。开启周期后，仅在应用处于前台、VPN 断开且该配置为当前配置时补查。自动刷新遇到无法完整解析、TLS 校验关闭或手选节点消失时保留旧版本。
- 没有启用常驻后台定时器、按需连接、静默重连、全局断网保护、远程管理端口或远程 shell。
- 隧道使用 gVisor，提供 IPv4 和 IPv6 默认路由，并启用 [Apple 的 enforceRoutes](https://developer.apple.com/documentation/networkextension/nevpnprotocol/enforceroutes)。iPhone 和 iPad 的系统本地网络例外跟随「局域网地址直连」。引导 DNS 和主动设置的直连例外仍然直连，不承诺覆盖系统保留流量。扩展只有在 Libbox 成功打开 utun 并启动服务后才报告启动成功。
- Windows 上已完成离线解析脚本、分平台 Swift 语法树、工程配置、Darwin/arm64 与 iOS/arm64 Go 适配包交叉编译（关闭 CGO）及 Objective-C 绑定生成。五种模式分别测试两种 DNS 路由，实际由扩展共用的 Go 策略层生成配置，均通过 1.14.9 配置检查。回环测试把 TUN 替换成本机 SOCKS 测试入口，验证 TCP、UDP、故障切换、轮询及无可用节点的行为。另验证原始节点名的权重映射，使用本地测试证书核验探测目标和 TLS，确认 204 成功且 200 与 302 不计成功。本版在 Windows 上另用 Go 竞态检测重复运行两轮，覆盖临时固定、避开、撤销、选路日志、首测设置、非法请求及隧道停止后拒绝通信。另以模拟探测结果核验 16 个并发首请求共用同一轮、失败后重试、手测更新评分、固定到期和最近 80 条选路上限。这些本地检查不覆盖 Swift 类型、Apple SDK 链接、签名和设备上的网络行为。
- 真机验收建议逐项测试首次授权和拒绝授权、切换 Wi-Fi 或蜂窝网络、IPv4/IPv6、DNS、断开后系统网络恢复、刷新失败保留原配置、设备重启后的加密库读取，以及 TV 遥控器完整焦点路径。

## 源码与许可

`App/Resources/codec.js` 与 `js-yaml.min.js` 为当前离线解析组件的独立副本。重新同步时，先在 infin 根目录执行以下命令，再到 `platforms/apple` 运行测试。

```bash
cp src/codec.js assets/js-yaml.min.js assets/js-yaml-LICENSE.txt platforms/apple/App/Resources/
```

完整工作区中可运行 `node platforms/apple/Bridge/sync.cjs` 从 host 同步策略引擎，随后对生成的 Go 文件运行 gofmt，重新构建内核并复测。独立源码包已包含所需副本。

js-yaml 许可见 `App/Resources/js-yaml-LICENSE.txt`。上游 Libbox 源码在构建时获取，许可见 `Bridge/libbox-LICENSE.txt`。公共后缀解析与上游 TCP 计数依赖的许可见 `Bridge/x-net-LICENSE.txt` 和 `Bridge/x-sys-LICENSE.txt`。分发链接后的程序前需核实相应许可及源码提供要求。

可参考 [Apple Packet Tunnel](https://developer.apple.com/documentation/networkextension/nepackettunnelprovider)、[Apple VPN 管理接口](https://developer.apple.com/documentation/networkextension/netunnelprovidermanager)、[上游 Libbox 接口](https://github.com/SagerNet/sing-box/tree/v1.14.9/experimental/libbox) 及 [上游构建入口](https://github.com/SagerNet/sing-box/blob/v1.14.9/cmd/internal/build_libbox/main.go)。
