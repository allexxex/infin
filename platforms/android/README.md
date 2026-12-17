# infin Android 0.2.4 本地预览版

同一套应用适配 Android 手机、平板和 Android TV，最低 Android 10。请更新 Android System WebView 后再试用。TV 设备还需要支持 WebView。当前应用使用本地预览签名，未上架应用商店。

## 0.2.4 更新

导入整份配置时，节点或组可用 `underlying-proxy` 指定前置节点或策略组。若前置为 Smart，出口握手失败时可尝试其他前置线路。不会重放已发送的业务数据。导入预览可单独确认是否使用文件中的 Smart 测速地址和超时。

Android 报告切网后，Smart 立即清除旧网络的评分，进行中的测速会丢弃旧结果。开启定时检测的组会安排复测。五秒轮询仍作为后备检查。

## 选哪个安装包

| 设备 | 文件名 |
| --- | --- |
| 大部分近年的手机、平板和 64 位电视 | `infin-android-arm64-v8a-preview.apk` |
| 32 位 ARM 电视、盒子和手机 | `infin-android-armeabi-v7a-preview.apk` |
| x86_64 Android 设备 | `infin-android-x86_64-preview.apk` |
| 不确定以上哪种架构 | `infin-android-universal-preview.apk` |

只安装一个包。安装前可按同目录的 `SHA256SUMS.txt` 检查完整性。各包的应用 ID 一致，覆盖安装需要相同签名。更换签名或卸载前请导出加密备份。

## 用起来

1. 在「概览」点「导入订阅」，粘贴 HTTPS 地址、节点链接，或用系统文件选择器打开 YAML、JSON、文本或二维码图片。先预览再确认。默认只导入节点。需要组与分流时，在「订阅管理」另选「导入整份配置」，确认预览、组成员与最终规则。外部监听和脚本不会执行。
2. 在「代理节点」选择一个出口。需要多个出口协同时，可在「策略组」将 Smart、自动优选、故障转移或轮询设为默认策略。测试延迟和测速会主动产生网络流量。
3. 到「配置文件」点「内核校验」，再回到「概览」启动。初始为本机代理，支持 HTTP 或 SOCKS5 的应用可指定 `127.0.0.1` 和页面显示的端口。同设备上的其他应用也能连接此端口。
4. 如需让系统转发其他应用的流量，在「概览」点「开启 VPN」，阅读提示并完成 Android 授权。系统可能断开原有 VPN。开启后，可在应用或前台通知中断开。先断开 VPN，再修改运行配置或停止内核。拒绝授权后仍可使用本机代理。网络设置中的桌面 TUN 与系统代理只供导出，Android 运行时请保持关闭。
5. 到「安全与备份」启用加密保存。已有加密数据时，重新打开先点「解锁工作区」。临时会话会在关闭或被系统回收后丢失。定时订阅刷新依赖工作台仍在运行，Android 后台可能暂停计时。更新节点后，请按需重新应用配置。
6. 「配置文件」可通过系统文件选择器保存 sing-box JSON 或 infin 运行方案。单个节点可显示二维码、复制或选择应用分享。明文配置和节点分享均可能包含凭据，请仅交给可信设备。

手机窄屏使用左上角菜单。平板支持分屏与旋转。Android TV 使用方向键选择、确定键进入、返回键关闭弹窗或回到概览。没有文件选择器的电视可直接粘贴链接。

## 使用 Smart

1. 打开「策略组」，把默认策略改为 Smart，也可以新建独立 Smart 组。权重留空即可。点「保存策略」，在「概览」启动或应用更改。
2. 如需等测速后再使用，勾选「首次选路前等待测速」。此选项默认关闭，独立于定时测试。开启后，首次连接需等待节点访问 gstatic。如果本轮全部失败，连接会失败，稍后有新连接时再试。组内超过 12 个节点时，每轮最多测 12 个。
3. 在「动态策略实况」找到对应节点，点「调整」。临时固定只用该节点，若它不可用，新连接也会失败。暂时避开会把它放在最后尝试。可选 15 分钟、1 小时、6 小时、24 小时或直到内核重启。点「恢复自动」可清除本组的全部临时调整。已有连接不受影响。
4. 点「选路记录」查看站点、协议、时间和选路原因，可按站点或节点名筛选。每组最多 80 条记录。记录与临时调整只存于内存，内核重启后清空，导出配置或备份时不包含它们。截图前请遮挡站点和节点名。
5. 在「代理节点」手测延迟，成功和失败都会影响 Smart 评分，主动取消除外。「测速」会产生下载流量，本机服务运行中完整测完指定数据量后才作为辅助参考，默认 4 MiB。下载测试失败不直接扣分。

可选权重示例为 `Premium:0.9;Backup:1.3`。第一条匹配节点名的正则生效，正数系数越小越优先，未匹配时取 1。导出「infin 运行方案」可保留 Smart 设置。独立的 sing-box JSON 无法运行这些 Smart 策略。

Smart 分开记录 TCP 和 UDP 的表现。部分关联域名、命中内置 ASN 表的同网络 IP 可共享选路经验，查表在本机完成。握手变慢时会尝试备用节点，已发出的请求不会重放。除首个响应外，Smart 还比较 TCP 首个 1 MiB 的传输时间。多条线路访问同一服务都慢时，会暂缓换线。只有能获取实际代理服务器 TCP 连接计数时才计入重传，UDP 传输、不可观测的连接和使用特殊拨号选项的线路仍按其他样本评分。

## 实现与边界

- 本地试用 APK 使用基于 [sing-box 1.14.9](https://github.com/SagerNet/sing-box/releases/tag/v1.14.9) 的 infin 增强内核。应用通过私有管道管理自己的子进程，浏览器页面不接触控制密钥。内核管理可查询上游版本，更新需安装新 APK。
- 可选 Android [VpnService](https://developer.android.com/develop/connectivity/vpn) 使用 [hev-socks5-tunnel 2.21.0](https://github.com/heiher/hev-socks5-tunnel/releases/tag/2.21.0) 的原版 AAR。Android VPN 建立 IPv4、IPv6 路由，排除 infin 自身，通过单独的随机端口和临时口令转给 sing-box。普通 53 端口 DNS 请求交给内核，应用自带的加密 DNS 可能走其他路由。
- 退出、撤销授权和内核失效会触发停止。这里没有始终开启、断网保护或系统后台保活承诺。断开 VPN 后，流量可能恢复使用系统网络。Android 限制、厂商省电策略和节点对 UDP 的支持可能影响实际效果。
- 页面仅从内置资源加载，禁止在工作台浏览外部页面。系统文件选择器只处理用户选中的文档。启用了安全窗口，截图可能为空白。
- 采用 16 KiB 内存页的设备需要另外验证。部分电视可能没有可用的 VPN 服务或现代 WebView。
- 本地控制台的动态策略需要配套运行进程。单独导出的标准 sing-box JSON 会把这类组保留为手动选择。使用「导出运行方案」可保留配套策略。

## 按当前网络选路

导入带 subnet 组的整份配置，把规则目标或 FINAL 指向组名。Android 自动把可用的网络类型、接口、地址前缀和网关变化交给本机内核。可用 TYPE:WIRED、INTERFACE:eth* 或 IP-CIDR:10.0.2.0/24 等条件。没有可用信息时，使用组里配置的缺省出口。应用不申请读取 Wi-Fi 名称的定位权限，请勿只依赖 SSID 分支。概览中 PROXY 和 FINAL 不同时，会分别显示；策略组页可查看成员和临时调整。

## 跨网互联与 HTTPS 调试

- 在其他网络访问家中设备时，先在电脑的「网络设置 → 跨网互联」按《跨网互联.md》授权设备并连接自托管中继。手机用 WireGuard 导入为这台设备生成的配置副本。请在原有隧道和跨网副本之间二选一，切勿把配对码或密钥发给别人。Android 的系统 VPN 可能与 WireGuard 冲突，切换前先确认并断开已有 VPN。作为网关的 Android 设备尚未通过系统实测，建议先用受测桌面端作为网关。
- 在「配置文件 → HTTPS 调试」输入你拥有或获授权测试的精确公网域名，核对授权范围并开启。选中一个目标，点击「验证连接」，即可通过本机调试代理发一次 HTTPS HEAD。测试直接连接上游，不走 Smart。其他测试客户端需单独设置本次代理、账号和临时证书，不要安装系统根证书。仅支持公网域名的 443 端口，使用 HTTP/1.1。测试结束点「停止调试」，详见《HTTPS调试.md》。

## 已验证范围

0.2.4 本机预览版提供三个架构包与一个通用 APK，版本代码为 8。逐包检查清单、v3 签名、16 KiB 对齐、资源、DEX、原生库，并与 0.2.2 的签名核对。签名相同只证明签名兼容，本轮没有在 Android 系统上覆盖安装。

移动页面测试使用无头 Chromium 和本地桥接替身，覆盖手机、平板、电视布局、方向键、加密工作区和独立 Smart 组跳转。网络归属和 Go 管道另有本地测试。尚未验证真实设备跨网、系统 VPN 或厂商后台策略。

《Android实测.md》记录的是 **0.2.1 开发候选** 在 Android 13 x86_64 虚拟机中的历史结果，包括从 0.2.0 升级、VPN 授权与断开、双栈收发、锁屏与切网。这些结果不能作为 0.2.4 的系统验收。

## 从源码重建

Windows PowerShell 7 环境，准备 Node.js、Go、curl.exe 和 tar.exe。在 infin 项目根目录执行以下命令。准备脚本会下载 Android 官方 SDK、NDK、Temurin JDK、内核和隧道组件，在工作目录核对固定校验值后解压，不安装系统组件。使用前请查看 [Android SDK 条款](https://developer.android.com/studio/terms)。

```powershell
node .\build.cjs
.\platforms\android\prepare.ps1
.\platforms\android\build.ps1
```

已经准备开发工具后，前端和后端有变化时重新执行第一条和第三条命令。只改前端且控制台代码未变时，可给构建命令加 `-SkipNative`。指定 `-Target arm64-v8a` 可只生成该架构，默认生成全部包及校验清单。正式发包前应完整构建。

上述默认构建使用准备脚本提供的标准内核。要重建此预览版的动态策略，请准备未经修改的 sing-box 1.14.9 源码、对应 Go 依赖和 Android NDK r28c，在项目根目录继续执行下列命令。使用专用的临时目录。构建会比对 enhanced-core-sha256.json，编译器或依赖不一致时应先复核来源与差异。

```powershell
$work = (Resolve-Path '../../.acceptance-infin/androidqa').Path
$source = (Resolve-Path '<sing-box-1.14.9 源码目录>').Path
node ./core-extensions/prepare.cjs $source "$work/overlay"
& ./core-extensions/build-android.ps1 -Source $source -Overlay "$work/overlay" -Out "$work/enhanced" -NDK "$work/android-ndk-r28c"
& ./platforms/android/build.ps1 -EnhancedCoreDir "$work/enhanced"
```

默认工作区为项目根目录的 `../../.acceptance-infin/androidqa`，可用环境变量 `INFIN_ANDROID_QA` 改到其他专用目录。预览签名保存在本地工作区的 `preview.p12` 与 `preview.local`，请单独保护并禁止分发。这里只使用预览签名，正式发行应使用独立安全保存的签名密钥。

构建只读取共享页面和控制台源文件，将 Android 适配复制至临时目录。共享源码接口变化时，构建脚本可能要求复查适配。最终输出位于 `packages/android`。

第三方源码与许可见 [sing-box 对应版本源码](https://github.com/SagerNet/sing-box/tree/v1.14.9)、[GNU GPL v3](https://www.gnu.org/licenses/gpl-3.0.html)、[hev 源码](https://github.com/heiher/hev-socks5-tunnel/tree/2.21.0) 和包内许可文件。
