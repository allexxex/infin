# infin 预发布版安装与使用

[下载 v0.1.0-pre.3 和查看本轮验收结果](https://github.com/allexxex/infin/releases/tag/v0.1.0-pre.3) · [SHA-256 校验清单](https://github.com/allexxex/infin/releases/download/v0.1.0-pre.3/SHA256SUMS.txt)

首次试用请按平台选择一个入口。Windows x64 推荐托盘版，Android 架构不确定时选通用 APK。OpenWrt 的动态策略需要另加一个组件。下载后请按本次发布的 SHA-256 清单核对文件。预发布版请先备份现有配置，初次测试保持系统代理和 TUN 关闭。

## Windows、macOS 和桌面 Linux

系统对应的两列任选其一。桌面包已含控制台。macOS 和 Linux 用 `uname -m` 核对架构。

| 平台 | 桌面包 | 仅本机控制台 |
|---|---|---|
| Windows x64 | `infin-windows-x64.zip` | `infin-console-windows-amd64.zip` |
| macOS Apple 芯片 | `infin-desktop-darwin-arm64.tar.gz` | `infin-console-darwin-arm64.tar.gz` |
| macOS Intel | `infin-desktop-darwin-amd64.tar.gz` | `infin-console-darwin-amd64.tar.gz` |
| Linux x86_64 | `infin-desktop-linux-amd64.tar.gz` | `infin-console-linux-amd64.tar.gz` |
| Linux aarch64 | `infin-desktop-linux-arm64.tar.gz` | `infin-console-linux-arm64.tar.gz` |
| Linux armv7l | `infin-desktop-linux-armv7.tar.gz` | `infin-console-linux-armv7.tar.gz` |

**Windows 托盘版**解压后双击 `infin.exe`。首次运行如缺少内核，右击托盘图标选择「安装或更新受管内核」。双击图标可重新打开工作台。使用结束选择「停止并退出」。

**Windows 仅控制台版**在解压目录打开 PowerShell，运行以下命令。

```powershell
.\infin-console.exe --auto-update --port 18652 --open
```

**macOS 和 Linux** 在解压目录打开终端，运行以下命令。

```sh
chmod +x ./infin-console
./infin-console --auto-update --port 18652 --open
```

- `--auto-update` 会在启动时联网检查并安装受支持的官方 sing-box 1.14.x，客户端本身需手动更新。已有内核可将该参数替换为 `--core ./sing-box`，Windows 使用 `--core .\sing-box.exe`。外部内核需包含 `with_clash_api`。
- 保持终端打开。浏览器没有自动打开时，使用终端输出的完整本机网址。网址含临时令牌，请勿分享。关闭标签后内核仍可能运行，先在「概览」停止，再按 Ctrl+C 退出。
- macOS 13 及以上版本可打开桌面包中的 `infin.app`。应用使用临时签名，未公证。如系统阻止打开，请先核对来源及哈希，可在安装 Xcode 命令行工具后于解压目录执行 `bash build.sh` 自行构建。Linux 桌面托盘用 `python3 infin-tray.py`，需要 PyGObject、GTK 3 和 AyatanaAppIndicator3 或 AppIndicator3。

### 第一次连接

1. 进入「订阅管理 → 导入」，粘贴公网 HTTPS 订阅地址或节点链接，也可选本地文件或二维码图片。点击「解析并预览」，核对节点和警告后确认。Clash YAML 和 sing-box JSON 只提取支持的节点，原分流规则、DNS 和脚本不会一并导入。
2. 在「代理节点」点选节点，或在「策略组」选择 Smart、按序故障转移、轮询或 URLTest 后保存。需要按域名指定出口时，在「路由规则」添加规则，并在「概览」选择规则模式。
3. 在「配置文件」点击「内核校验」，再回「概览」启动。先把一个应用的 HTTP 或 SOCKS5 代理设为 `127.0.0.1:2080`，发起请求后到「连接」检查出口。**18652 供管理，2080 才是默认代理端口。** 系统代理和 TUN 会影响其他应用，需要另行确认。
4. 在「安全与备份」启用加密保存或导出加密备份。默认使用临时会话。下次使用相同浏览器用户和端口，输入密码解锁。密码遗失无法找回。
5. 在「订阅管理 → 编辑」设置刷新间隔，填 0 关闭。定时刷新需要控制台页面打开、工作区已解锁。节点有变化时点击「应用更改」，重启会短暂断开已有连接。

「配置文件 → 导出运行方案」生成 `infin-runtime.json`，保留 Smart、故障转移及轮询。「导出配置」生成标准 `infin-config.json`，上述动态组会变成手动选择器。两者均含明文凭据，均不含订阅刷新任务。请勿公开文件、二维码或完整订阅地址。

## 设置 Smart 智能选路

**桌面和 Android 工作台**可按以下步骤设置。首次使用保留默认值即可。

1. 在「策略组 → PROXY · 默认策略 → 选择方式」选择「Smart 智能选路」。如果只想让部分站点使用 Smart，在下方「独立策略组」添加一个 Smart 组，勾选成员，再到「路由规则」把对应站点交给该组。
2. 可选填「Smart 节点权重」。例如 `Premium:0.9;Backup:1.3` 会优先考虑名称中含 Premium 的节点。使用 RE2 正则，按顺序取第一条匹配，系数必须大于 0。越小越优先，未匹配时为 1。用英文分号分开多条规则，最多 32 条、总长不超过 4096 字节。留空即可只按表现选择。
3. 需要有测速结果再选路时，勾选「首次选路前等待测速」。同组首次请求共用一轮测试，最多等待 8 秒。测试全部失败时本次连接会失败，稍后有新连接时重试。若节点一直无法访问测试站，建议关闭该选项。
4. 也可以单独开启「对 Smart、故障转移和轮询组定时测延迟」。保存策略，再启动或应用更改。探测通过成员访问 `www.gstatic.com`，会消耗流量。Smart 每轮最多复测 12 个节点，优先覆盖常用和最久未测的节点。手动「批量测延迟」仍测试全部启用节点。
5. 使用应用访问同一站点，在「策略组 → 动态策略实况」查看成功、失败、暂避、TCP 评分与最近的首 MiB 耗时。TCP 评分越低越好。没有足够的响应数据或操作系统未提供上游统计时，相关指标不会显示。

### 查看记录和临时换线

- 点「策略组 → 动态策略实况 → 选路记录」，查看当前组最近 80 条决定。按站点、节点、协议或原因筛选。记录中有时间、前后节点、原因，以及可用的响应耗时。相同服务的关联域名可能合并展示。目标仅有 IP 时，内置 ASN 表可帮助参考相同网络的其他 IP，无需联网查询。
- 在本组节点旁点「调整」。选择「临时固定」后，新连接只尝试该节点，失败时也不自动换线。选择「暂时避开」后，只有其他节点都失败才会尝试该节点。可选 15 分钟、1 小时、6 小时、24 小时或至内核重启。
- 需要提前取消时，点节点的「调整 → 取消避开」，或点「恢复自动」清除本组所有临时操作。已有连接不受影响。停止或重启内核会清除记录和临时操作。它们不会随运行方案或备份一起导出。
- 到「代理节点」点「测延迟」，本次成功或失败会反馈给所有包含它的 Smart 组，主动取消除外。点「测速」会下载约 4 MiB，只有完整下载后才作为次要参考，下载失败不直接扣分。

**怎样判断换线是否正常？** TCP 建连过慢时，Smart 会提前尝试备用线路，只向胜出的线路转发请求。已经发送的数据不会重放。下载时，Smart 从收到首字节起记录首个 1 MiB 的传输时间。某个站点反复比过去慢很多时，后续新连接会尝试其他节点。若另一条线路也同样慢，Smart 会暂停按此原因换线。已有下载不会中途转移。

**UDP 断流后怎么办？** 发送后约 3 秒没有响应时，Smart 会释放该目标的旧路径。应用接下来发送的新包可以重新选路。已发送的包不会重发，单向应用也可能被判为无响应。若已临时固定节点，先恢复自动才能切换。

**为什么没有重传率？** 只在支持的 TCP 节点上统计设备到代理服务器的重传。域名节点可用简单的本地或 HTTPS 引导解析。桌面 TUN、QUIC、复杂 DNS 路由等路径会跳过这项统计。没有样本时，其余选路逻辑仍可用。[查看计分细节与适用条件](功能对照.md#smart-如何选择节点)。

## 无桌面的 Linux

**只运行标准 sing-box 配置**，按架构选择 `infin-linux-amd64.tar.gz`、`infin-linux-arm64.tar.gz` 或 `infin-linux-armv7.tar.gz`。另装 sing-box 并加入 PATH，在解压目录执行以下命令。

```sh
chmod +x ./infin
./infin check --config ./infin-config.json
./infin run --config ./infin-config.json
```

**需要动态策略**，本版三个 Linux 命令行包均已包含 `infin-console`，无需另行下载。也可以单独下载上表 Linux 的「仅本机控制台」包。把运行方案和可信的 sing-box 放在解压目录，执行以下命令。

```sh
chmod 600 infin-runtime.json
./infin-console --core ./sing-box --profile ./infin-runtime.json --check-profile
./infin-console --core ./sing-box --profile ./infin-runtime.json --port 18652
```

保持终端运行，可在同一台主机另开终端[查看记录、测速或临时固定出口](cli/README.md#在终端临时调整-smart)。管理接口只监听回环地址，凭据使用本次启动令牌。前台进程可按 Ctrl+C 停止。独立 CLI 的后台命令需已有专用 systemd 服务。

## Android 手机、平板和电视

需要 Android 10 以上及可用的 Android System WebView。只安装一个 APK。

| 设备 | 文件 |
|---|---|
| 不确定架构 | `infin-android-universal-preview.apk` |
| 64 位 ARM 设备 | `infin-android-arm64-v8a-preview.apk` |
| 32 位 ARM 设备 | `infin-android-armeabi-v7a-preview.apk` |
| x86_64 设备 | `infin-android-x86_64-preview.apk` |

在「概览」导入订阅，选择节点或策略，校验后启动本机代理。要转发其他应用的流量，点「开启 VPN」并通过 Android 系统授权，可能断开原有 VPN。修改配置前先断开 VPN。桌面 TUN 和系统代理选项在 Android 上保持关闭。电视没有文件选择器时可粘贴链接。

## iPhone、iPad 和 Apple TV

`infin-apple-source.zip` 是 iOS、iPadOS 和 tvOS 17 以上的 SwiftUI 源码，发布附件中没有已签名的 IPA。需要 Mac、Xcode 16 以上、对应 SDK、Go 1.26.12、Node.js 22 以上和 XcodeGen 2.41 以上。在解压后的 `apple` 文件夹执行以下命令，构建需要联网。

```sh
bash test.sh
bash build.sh
open Infin.xcodeproj
```

按包内 README 修改 `INFIN_BASE_ID`，为应用及扩展配置同一开发团队的签名和 Packet Tunnel 权限。iPhone、iPad 选择 `Infin`，Apple TV 选择 `InfinTV`，在已配对的真机运行后导入订阅。

选择 Smart 后，在「分流与更新」可按原节点名称填写权重。「首次连接前先测速」与「每 5 分钟测延迟」可分别开启，只有 VPN 连接期间才会定时探测。Apple 多节点策略最多使用 64 个节点。连接后进入首页的「Smart 选路与临时控制」，可手动测试节点、临时固定或避开。「刷新状态」可查看首测进度和选路记录。「恢复自动并清除临时设置」可撤销本组的临时操作。此处说明源码中的功能，实际 VPN 启动与转发仍待真机验收。

## OpenWrt 软路由

适用采用 opkg 的 OpenWrt 24.10。安装外部 `/usr/bin/sing-box` 1.14.x，将 `infin-router_0.1.0-3_all.ipk` 上传至路由器的 `/tmp/`。

```sh
opkg install /tmp/infin-router_0.1.0-3_all.ipk
/etc/init.d/rpcd reload
```

使用 Smart、故障转移或轮询时，另选同一预览版的 `infin-router-core-linux-amd64.tar.gz`、`infin-router-core-linux-arm64.tar.gz` 或 `infin-router-core-linux-armv7.tar.gz`。解压后将 `infin-router-core` 放到 `/usr/bin/`，执行 `chmod 755 /usr/bin/infin-router-core`。在工作台设好权重，按需开启首次测速或定时复测，再导出运行方案。任一测试开启后，路由器都会在测试时通过节点访问 `www.gstatic.com`，需要正确的系统时间和可用的 CA 证书。路由器不支持远程规则集。

在 LuCI「服务 → infin」校验并导入 JSON，检查配置后启动。没有 LuCI 时可执行下列命令，普通配置请替换文件名。

```sh
infin-router import /tmp/infin-runtime.json
infin-router check
infin-router start
infin-router status
```

运行后在 LuCI「Smart · 当前会话 → 查看 Smart 选路」选择策略组，可测速、临时固定或避开节点。点「刷新选路」查看最近 16 条记录。命令行可用 `infin-router smart status` 查看组和成员编号，操作前确认当前成员顺序。管理输出包含近期站点信息，请勿公开。

默认仅监听回环地址。局域网共享需启用指定设备访问，设置至少 12 字节的独立密码，并填写设备固定 IPv4 和出口。用 `@rules` 沿用导入规则。保存并应用、重启后，在设备上手动填写路由器 LAN 地址、端口和用户名 `infin`。请勿开放到公网。执行 `infin-router stop` 停止。

## 预览版验证范围

此前已在 Windows x64、隔离的 Linux x86_64 与 OpenWrt 24.10.5 x86_64 虚拟机进行本地验证。各平台本轮实测与待验项目见 [pre.3 发布说明](https://github.com/allexxex/infin/releases/tag/v0.1.0-pre.3)。macOS 菜单栏、Linux 图形托盘、ARM 设备、移动端和电视仍需实机验证。Android 采用预览签名，Apple 移动端与电视端已通过 Xcode 无签名构建，签名安装和真机 VPN 待验。网页中的设备设计预览使用示例数据。
