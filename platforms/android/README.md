# infin Android 预览版

同一套应用适配 Android 手机、平板和 Android TV，最低 Android 10。请更新 Android System WebView 后再试用。TV 设备还需要支持 WebView。当前应用使用本地预览签名，未上架应用商店。

## 选哪个安装包

| 设备 | 文件名 |
| --- | --- |
| 大部分近年的手机、平板和 64 位电视 | `infin-android-arm64-v8a-preview.apk` |
| 32 位 ARM 电视、盒子和手机 | `infin-android-armeabi-v7a-preview.apk` |
| x86_64 Android 设备 | `infin-android-x86_64-preview.apk` |
| 不确定以上哪种架构 | `infin-android-universal-preview.apk` |

只安装一个包。安装前可按同目录的 `SHA256SUMS.txt` 检查完整性。各包的应用 ID 一致，覆盖安装需要相同签名。更换签名或卸载前请导出加密备份。

## 用起来

1. 在「概览」点「导入订阅」，粘贴 HTTPS 地址、节点链接，或用系统文件选择器打开 YAML、JSON、文本或二维码图片。先预览再确认。此入口仅导入节点，外部配置中的监听和脚本不会执行。
2. 在「代理节点」选择一个出口。需要多个出口协同时，可在「策略组」将 Smart、自动优选、故障转移或轮询设为默认策略。测试延迟和测速会主动产生网络流量。
3. 到「配置文件」点「内核校验」，再回到「概览」启动。初始为本机代理，支持 HTTP 或 SOCKS5 的应用可指定 `127.0.0.1` 和页面显示的端口。同设备上的其他应用也能连接此端口。
4. 如需让系统转发其他应用的流量，在「概览」点「开启 VPN」，阅读提示并完成 Android 授权。系统可能断开原有 VPN。开启后，可在应用或前台通知中断开。先断开 VPN，再修改运行配置或停止内核。拒绝授权后仍可使用本机代理。网络设置中的桌面 TUN 与系统代理只供导出，Android 运行时请保持关闭。
5. 到「安全与备份」启用加密保存。临时会话会在关闭或被系统回收后丢失。定时订阅刷新依赖工作台仍在运行，Android 后台可能暂停计时。更新节点后，请按需重新应用配置。
6. 「配置文件」可通过系统文件选择器保存 sing-box JSON 或 infin 运行方案。单个节点可显示二维码、复制或选择应用分享。明文配置和节点分享均可能包含凭据，请仅交给可信设备。

手机窄屏使用左上角菜单。平板支持分屏与旋转。Android TV 使用方向键选择、确定键进入、返回键关闭弹窗或回到概览。没有文件选择器的电视可直接粘贴链接。

## Smart 试用

选中 Smart 后，可填写 `Premium:0.9;Backup:1.3`。第一条命中节点名称的正则生效，正数系数越小越优先，未命中取 1。留空即可自动选路。开启定时测试会产生少量流量，超过 12 个节点的 Smart 组每轮最多测试 12 个。

握手变慢时会尝试备用节点，已发出的请求不会重放。除首个响应外，Smart 还比较 TCP 首个 1 MiB 的传输时间。多条线路访问同一服务都慢时，会暂缓换线。只有能获取实际代理服务器 TCP 连接计数时才计入重传，UDP 传输、不可观测的连接和使用特殊拨号选项的线路仍按其他样本评分。

## 实现与边界

- 内置官方 [sing-box 1.14.9](https://github.com/SagerNet/sing-box/releases/tag/v1.14.9) 的 Android 可执行文件。应用通过私有管道管理自己的子进程，浏览器页面不接触控制密钥。内核管理可查询上游版本，更新需安装新 APK。
- 可选 Android [VpnService](https://developer.android.com/develop/connectivity/vpn) 使用 [hev-socks5-tunnel 2.21.0](https://github.com/heiher/hev-socks5-tunnel/releases/tag/2.21.0) 的原版 AAR。Android VPN 建立 IPv4、IPv6 路由，排除 infin 自身，通过单独的随机端口和临时口令转给 sing-box。普通 53 端口 DNS 请求交给内核，应用自带的加密 DNS 可能走其他路由。
- 退出、撤销授权和内核失效会触发停止。这里没有始终开启、断网保护或系统后台保活承诺。断开 VPN 后，流量可能恢复使用系统网络。Android 限制、厂商省电策略和节点对 UDP 的支持可能影响实际效果。
- 页面仅从内置资源加载，禁止在工作台浏览外部页面。系统文件选择器只处理用户选中的文档。启用了安全窗口，截图可能为空白。
- 官方 sing-box Android 1.14.9 可执行文件的 ELF 加载段为 4 KiB 对齐。采用 16 KiB 内存页的设备需要另外验证。部分电视可能没有可用的 VPN 服务或现代 WebView。
- 本地控制台的动态策略需要配套运行进程。单独导出的标准 sing-box JSON 会把这类组保留为手动选择。使用「导出运行方案」可保留配套策略。

## 已验证范围

核对了四种 APK 的签名和对齐。手机、平板及 TV 三种窗口尺寸通过 Chromium 工作台测试，覆盖 12 个页面、导入示例、分享与导出回调以及电视方向键导航。测试中用回调模拟 Android 文件和分享界面。

在无外部网卡的 QEMU Linux 环境内加载 Android 15 x86_64 运行库，运行真实 Android 版控制进程和内核，验证了检查、启动、连接与策略查询、停止。用成对的数据报套接字模拟 TUN 文件描述符，验证了原版隧道库经带认证 SOCKS 入站、sing-box 到访客机本地测试服务的 TCP、UDP 双向数据。

主机没有启用 Android 模拟器的硬件加速，软件模式启动失败。尚未在完整 Android 系统或真机验证安装、WebView 与系统文件选择器、授权弹窗、其他应用的实际 VPN 接管、前台通知、撤权和休眠恢复。ARM 包只做了构建及静态检查。请先在测试设备使用。

## 从源码重建

Windows PowerShell 7 环境，准备 Node.js、Go、curl.exe 和 tar.exe。在 infin 项目根目录执行以下命令。准备脚本会下载 Android 官方 SDK、NDK、Temurin JDK、内核和隧道组件，在工作目录核对固定校验值后解压，不安装系统组件。使用前请查看 [Android SDK 条款](https://developer.android.com/studio/terms)。

```powershell
node .\build.cjs
.\platforms\android\prepare.ps1
.\platforms\android\build.ps1
```

已经准备开发工具后，前端和后端有变化时重新执行第一条和第三条命令。只改前端且控制台代码未变时，可给构建命令加 `-SkipNative`。指定 `-Target arm64-v8a` 可只生成该架构，默认生成全部包及校验清单。正式发包前应完整构建。

默认工作区为项目根目录的 `../../.acceptance-infin/androidqa`，可用环境变量 `INFIN_ANDROID_QA` 改到其他专用目录。预览签名保存在本地工作区的 `preview.p12` 与 `preview.local`，请单独保护并禁止分发。这里只使用预览签名，正式发行应使用独立安全保存的签名密钥。

构建只读取共享页面和控制台源文件，将 Android 适配复制至临时目录。共享源码接口变化时，构建脚本可能要求复查适配。最终输出位于 `packages/android`。

第三方源码与许可见 [sing-box 对应版本源码](https://github.com/SagerNet/sing-box/tree/v1.14.9)、[GNU GPL v3](https://www.gnu.org/licenses/gpl-3.0.html)、[hev 源码](https://github.com/heiher/hev-socks5-tunnel/tree/2.21.0) 和包内许可文件。
