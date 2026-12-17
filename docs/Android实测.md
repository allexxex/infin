# Android 本机代理与 VPN 实测

测试日期为 2026 年 12 月 17 日。验证对象为 infin 0.2.1 开发候选，设备为隔离的 Android 13 x86_64 虚拟机，使用系统 WebView 和实际 VpnService。

## 这次修复了什么

在使用 Smart、本机代理或设备内服务时，Android 检测到底层网络恢复，曾会把仍可用的本机 TCP 连接一起断开。现在仅在 Android 自动处理网络变化时，保留两端都是回环地址、并经系统确认处于已建立状态的 TCP 连接。

保留的连接继续由内核管理。关闭内核时仍会清理。外部 TCP、局域网地址、UDP 套接字、半关闭连接和状态不明的连接继续走原来的清理流程。没有重发请求，也没有添加任何直连回退。实际 Wi-Fi 与蜂窝网络互切时，远端服务器已有的 TCP 仍可能断开。

## 运行结果

| 检查 | 结果 |
| --- | --- |
| 分享配置 | 从 Android 分享入口导入两个 SOCKS 节点、一个手动组和两个 Smart 组。预览确认后，默认规则指向 SmartA。 |
| 网络中断和恢复 | 在前台、锁屏并强制进入 IDLE、恢复到前台三个阶段，依次断开再恢复虚拟网卡。客户机记录的中断约为 16 秒、20 秒、6 秒。应用、内核进程及 VPN 虚拟接口均保持。 |
| 持续收发 | 约 219 秒完成 62 轮，其中 11 轮检测到网卡链路已断开。每轮核对 6 条常驻连接和 6 条新连接，共 744 次本地数据往返，全部应答正确。 |
| 独立对照 | 修复前，恢复网络后已有的双栈 TCP 和显式混合代理 TCP 会断开。修复后的候选与整合了其他协议的内核另做 21 轮对照，只有保留旧逻辑的两个对照进程发生重置。 |
| 停止与重新连接 | 从系统设置断开 VPN 后，两个旧的隧道 TCP 会话和虚拟接口均释放，本机代理仍可用。手动停内核后，本机代理会话也释放。重新启动并连接后，系统建立新的 VPN 接口。 |
| 系统控制 | 实测通知栏断开、拒绝通知、系统忘记 VPN、再次请求时取消。取消后仍为本机代理模式，不会静默接管设备流量。 |
| 清理边界 | Android 路由测试连续执行三遍，9 项顶层测试通过。覆盖 IPv4 和 IPv6 回环、半关闭、包装连接、任一端为非回环地址、UDP 及主动停止。 |

6 条路径包括 VPN 的 IPv4 TCP、IPv4 UDP、IPv6 TCP、IPv6 UDP，以及显式混合代理 TCP 和独立回环 TCP。收发对象都是虚拟机内的模拟服务，因此断网期间仍可检验设备内连接。此结果只说明隧道与本机链路的连续性，无法证明断网时公网仍可用。

## 0.2.1 通用包的再次验证

最后一次在系统内读取已安装 APK 的 SHA-256，与本次交付的通用版逐字节摘要相符。版本为 0.2.1-local，版本代码 5。系统实际使用 x86_64 内核。前一轮还将旧版 0.2.0 的两节点、手选 B、两个 Smart 组及加密保存状态升级至候选版，重新解锁后选择仍在。配置只用于测试。

- 系统分享入口导入逾 5200 行的混合分享文本，文件末尾的两个有效节点都能预览。另两个错误行会单独说明原因。
- 默认规则使用按网络选择的组。依次测试手选、网卡类型、接口名称、网段、网关、Wi-Fi 和 SSID 默认值。在有线、断网和恢复三种状态下，21 次请求都到达预期的模拟节点。无法读取的 Wi-Fi 和 SSID 条件按默认出口处理。
- VPN 测试前先验证了未开启 UDP 的行为。SOCKS5 没写 `udp-relay=true` 时，IPv4、IPv6 的 TCP 都能通过，UDP 均未到达。为两条支持 UDP 的测试节点明确开启该选项后，基线 12 次往返全部成功。
- 仍使用上述按网络选路的配置，真实切换模拟网卡三次。209.59 秒内完成 62 轮，其中 16 轮检测到断网。6 条常驻路径与 6 条新建路径共 744 次全部返回原数据。内核进程保持不变。
- 在应用里断开 VPN 后，IPv4、IPv6 隧道会话与 tun0 释放。本机混合端口的会话保持到手动停止内核，独立对照会话未被关闭。

## VPN 和底层网卡

启用本应用的 VPN 后，Android 有时只把 tun0 交给旧的默认网络回调，导致网段、接口和网关条件失效。现在只在能确认是本应用的 VPN、且底层物理网络可唯一识别时才使用该网络的信息。真实网卡不可确认时走默认出口，不把隧道地址或同一网段的其他地址当作本机地址。

测试使用 `handoff.conf` 中的 2 个节点、1 个手选组、2 个 Smart 组、6 个网络选择组和 32 条规则。开启 VPN 前后、断网和恢复时各检查 19 条分流路径。客体中的 19 条请求都只发送到测试服务。不能读取的 SSID 不会命中通配条件。

## 复测方法

只在隔离的 QEMU 测试系统内使用。测试器会检查系统标识和两个目标是否经 tun0 转发，测试节点只监听客户机回环地址，不向公网转发流量。

1. 在 Windows 上准备 PowerShell 7、Node、Go、Android NDK r28c、项目使用的 sing-box 1.14.9 源码归档及其 Go 依赖。从仓库根执行下方命令，输出目录请用新目录。
2. 把输出的 `handoff`、`localtest`、`network-paths` 和 `handoff.conf` 复制到测试系统的 `/data/local/tmp`，赋予执行权限。先运行 `./localtest -test.v -test.count=3 -test.run '^TestInfinAndroid'`，检查没有失败或跳过。
3. 在测试系统内把下方示例配置作为纯文本分享给 infin，检查导入预览。两个测试端都支持 UDP，因此示例明确写了 `udp-relay=true`。省略时，这种格式的 SOCKS5 只允许 TCP。使用默认混合端口 2080，启动后在概览开启 Android VPN。
4. 在测试系统内运行 `./handoff` 进行一轮基线检查。长测用 `setsid nohup ./handoff 62 switch </dev/null >handoff.log 2>&1 &`。通过 QEMU 的 `set_link` 命令只控制测试网卡，断开后再恢复。可在测试系统内通过 `dumpsys deviceidle force-idle` 和 `dumpsys deviceidle unforce` 分别进入及退出强制空闲。重连后应看到 `PASS` 及至少一次完整链路切换。
5. 执行 `./handoff shutdown`，看到 `READY` 后在系统中断开 VPN。检查 `CLOSED vpn4`、`CLOSED vpn6` 和 `TUN_GONE`。最后回到 infin 停止内核，检查 `CLOSED mixed` 和 `PASS`。

```powershell
& './platforms/android/tests/Build-HandoffTests.ps1' -Archive '<源码归档路径>' -Output '<测试输出目录>' -NDK '<NDK 路径>'
```

```ini
[Proxy]
EdgeA = socks5, 127.0.0.1, 43851, udp-relay=true
EdgeB = socks5, 127.0.0.1, 43852, udp-relay=true
[Proxy Group]
Manual = select, EdgeB, EdgeA
SmartA = smart, EdgeA, EdgeB
SmartB = smart, EdgeB, EdgeA
[Rule]
DOMAIN,example.invalid,Manual
DOMAIN-SUFFIX,local.invalid,SmartB
FINAL,SmartA
```

若要验证 19 条路径，请改用随附的 handoff.conf，并保持客体 eth0 使用 10.0.2.15/24，网关为 10.0.2.2。由 Android 内的测试终端在有线时运行 ./network-paths up，开启 VPN 后再运行一次。断开模拟网卡、等系统收到通知后运行 ./network-paths down，恢复后运行 ./network-paths up。每次应看到 Matched 19/19。每个检查器各自占用测试端口，请依次运行。

## 电视遥控器与平板键盘

方向键上下移动，左右切换同一行的操作，确认键打开或执行。窄屏先选左上角菜单。在节点长列表中，上下沿同一列移动，左右选择测速等操作。翻页后焦点落在新页第一个节点。返回键先退出当前弹窗或菜单，再回到概览。解析订阅时，等待本次请求完成即可继续预览。

本轮用 Android 打包流程生成的 `assets/workspace.html` 在独立的无头 Chromium 中测试，保留原内容安全策略。电视模式覆盖 640×360、720×480、960×360、960×540、1280×720、1920×1080，平板模式覆盖 960×544、768×1024、600×920、1024×768。另检查平板展开菜单后转屏，以及小窗口内上下滚动帮助说明。

十组尺寸均检查控件焦点是否可见。用 128 个虚构节点、一个手动组和两个 Smart 组，验证从概览进入 Smart、折叠和展开、取消及确认分组延迟测试、内核停止时单节点测试、探测结果更新后从测速弹窗返回、连续移动 60 行及三页往返、订阅预览及提交中的返回保护。页面的原生桥接层使用本地模拟响应，测试拒绝其他网络请求。这里验证了页面操作与调用参数，真实测速、实体遥控器按键和厂商 WebView 仍需设备实测。

复测需要 Node、`playwright-core`、匹配的 Chromium 和 Android 构建生成的页面。若本地浏览器不在 Playwright 默认路径，可将 `CHROMIUM` 指向测试浏览器的可执行文件。从仓库根目录运行，替换最后一个参数为实际页面路径。脚本会检查页面是否含有当前版本的导航脚本和样式。

```sh
node platforms/android/tests/remote.cjs /path/to/assets/workspace.html
node platforms/android/tests/group-links.cjs /path/to/assets/workspace.html
node platforms/android/tests/vault.cjs /path/to/assets/workspace.html
```

同一帧内按确认和右方向键，焦点会直接进入节点页。触屏操作后的第一次按键会先恢复焦点。另验收了概览分开跳转到手选和实际使用的 Smart 组、锁定与重新解锁。

## 尚未覆盖

三种 Android 内核架构均已编译。上面的运行测试只在 x86_64 系统完成。ARM 手机和平板、实际电视、厂商省电限制、实体移动网络切换、16 KiB 内存页以及长时间硬件休眠仍需真机复验。虚拟机的锁屏和强制 IDLE 不等同于硬件休眠。
