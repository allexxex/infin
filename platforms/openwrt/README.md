# infin for OpenWrt

适用于使用 opkg 的 OpenWrt 24.10。软件包提供 procd 服务、命令行、LuCI 管理页和按来源 IPv4 分流的 HTTP/SOCKS 代理。默认只监听路由器自身的 `127.0.0.1:2080`，安装后需要手动启动。

从客户端导入运行方案时，OpenWrt 沿用导出端生成的 VMess 加密设置。修改 Clash 订阅后，请重新导出并导入方案。

## 实测出口筛选

请使用本次发布的 IPK、对应架构的 infin-router-core 和 infin-core 增强内核。从客户端导出运行方案。仅在策略含出口地区限制时，为内核 DNS 查询在本机回环地址分配随机控制端口和随机凭据。两种地址族独立核验，受限路径拒绝未验证的 UDP。详见[策略示例](../../docs/0.3.18.md)。

## 应用更新

LuCI 的「应用更新」在打开页面时按浏览器记录每天检查一次。需在路由器上安装 curl、ca-bundle，确保系统时钟准确、可访问 GitHub。先保存并应用设置，再确认「一键更新」。也可运行 `infin-router update-check` 和 `infin-router update-install`。升级前建议备份 /etc/config/infin 和 /etc/infin-router。

程序校验 IPK 及清单，使用 opkg 升级。若已安装独立的 infin-router-core，还会核对并更新对应架构的程序。外部 sing-box 仍由用户维护。更新可能短暂停服，只在原服务正在运行时重启。升级后请刷新管理页。

## 安装

1. 在路由器上安装适合 CPU 架构的 sing-box 1.14.x，执行 `/usr/bin/sing-box version` 确认路径和版本。安装包不含内核。确保有足够的闪存及内存，避免其他服务占用代理端口。
2. 在本地交付目录 OpenWrt 找到 IPK 和 `SHA256SUMS.txt`，在电脑上核对校验值。通过路由器的管理页或 SCP 上传 IPK 至 `/tmp/`。
3. 在路由器 SSH 终端执行以下命令。安装前建议备份现有配置。

```sh
opkg install /tmp/infin-router_0.3.30-1_all.ipk
/etc/init.d/rpcd reload
```

控制脚本需要 `ucode`、`ucode-mod-fs`、`ucode-mod-uci` 和 `jsonfilter`。使用图形管理页还需要 LuCI 及 `rpcd-mod-file`。如果看不到新菜单，请重新登录管理页。没有 LuCI 也可全程使用命令行。

## 启用 Smart、故障转移和轮询

需要动态组时，请在上面的 IPK 之外再安装与设备对应的策略程序。普通 sing-box 配置无需安装它。可执行 `uname -m` 查看架构。

| 架构 | 策略程序包 |
|---|---|
| x86_64 | `infin-router-core-linux-amd64.tar.gz` |
| aarch64 | `infin-router-core-linux-arm64.tar.gz` |
| armv7l | `infin-router-core-linux-armv7.tar.gz` |

先核对压缩包 SHA-256。上传至 `/tmp/` 后执行下列命令，按设备替换包名。如果正在使用旧版动态策略，请先停止服务。

```sh
tar -xzf /tmp/infin-router-core-linux-amd64.tar.gz -C /tmp infin-router-core
cp /tmp/infin-router-core /usr/bin/infin-router-core
chmod 755 /usr/bin/infin-router-core
```

1. 工作区中选择 Smart、故障转移或轮询策略。Smart 权重可选，例如 `Premium:0.9;Backup:1.3`。按节点名称使用第一条命中的正则，正数系数越小越优先。可分别设置 Smart 组的首次连接前测速和全局定时测试。
2. 在「配置文件」选择 **导出运行方案**，得到 `infin-runtime.json`。将它按下文导入。若使用命令行，将示例中的 `infin-config.json` 替换为 `infin-runtime.json`。
3. 动态组使用本机策略程序处理新连接，由外部 sing-box 转发。Smart 根据目标与连接表现选路，故障转移优先靠前的可用节点，轮询在成员间分配新连接。停止或重启会清空策略程序的运行状态。

方案格式为 `infin-runtime-v1`，包含配置和策略快照，不包含持续更新订阅的任务。最多 48 个动态组，每组最多 1024 个成员，只支持真实节点。请同步更新 IPK 和策略程序。程序缺失、成员不符、权重无效或方案格式未知时拒绝导入，保留原配置。

导出时开启的定时测试会在启动后通过节点访问测速站，默认地址为 `https://www.gstatic.com/generate_204`。请确保设备安装可信根证书并校准时间。Smart 每轮最多选取 12 个成员，包括常用节点和最长时间未测的节点。LuCI 在导入含自定义测速或主动测试的方案时要求确认。只检查或导入配置不会发起测试。如需禁用主动测试，请关闭定时、按需、首次使用前测试和原生 URLTest。

0.2.4 支持从工作区导出的 Smart 前置代理和独立测速设置。前置代理通过节点的 `detour` 指向节点或策略组，不能成环或指向直连。先在工作区预览整份配置，核对并勾选 Smart 测速设置，再导出运行方案。节点的 `test-url` 和 `test-timeout` 分别覆盖 `[General]` 的 `proxy-test-url` 和 `test-timeout`。超时允许 0.1 至 10 秒，默认自动测试 5 秒、手动测试 6 秒。仅支持 HTTPS 的 `/generate_204`，主机限 `www.gstatic.com`、`connectivitycheck.gstatic.com`、`www.google.com` 和 `cp.cloudflare.com`。请求使用 HEAD，验证证书，只接受 204，不跟随跳转。命令行导入前请核对各组的 `smartProbe`，其中 `timeoutMS` 以毫秒计。

「首次连接前先测速」默认关闭，可在运行方案的 Smart 组中以 `"evaluateBeforeUse": true` 开启。首批请求共用一轮测试，最多等待 8 秒。没有出口通过会拒绝本轮请求，稍后再有请求时重试。启用后需确保测试站可达。若同时启用定时测试，首个定时周期到期时也可触发首测。

Smart 优先沿用表现相近的出口，并偶尔试用其他近似候选。仅有 IP 时，使用本地 IPtoASN 数据表（PDDL 1.0）参考同一自治系统的历史表现。Smart 在连接建立缓慢时尝试备用线路。对于能观测到的真实上游 TCP 连接，重传越多，优先级越低。UDP、特殊拨号配置和部分域名节点没有重传样本。传输速度根据 TCP 首个 1 MiB 计算，多条线路访问同一服务都慢时会暂缓换线。已有连接不会重放。

## 配对 WireGuard 设备

从 0.2.1 起，在 OpenWrt 本机的 root 终端运行 `infin-router gateway status` 查看状态。配对需要动态运行方案、匹配版本的 `infin-router-core` 和 infin 增强内核。网关功能默认关闭，LuCI 和 rpcd 未增加配对命令权限。配对文件含设备密钥，只交给对应设备。请按[设备接入与撤销说明](../../docs/OpenWrt设备接入.md)完成配对和启动。

## 查看与临时调整 Smart 选路

启动后打开 LuCI「服务 → infin → 查看 Smart 选路」，选择策略组和控制时长。点击「测速」会先显示此节点的地址和时限。确认后通过该节点访问测试站，结果计入包含它且测速设置相同的 Smart 组。点「临时固定」后新连接只走指定节点。点「临时避开」后仅在其余出口失败时尝试该节点。可随时取消避开或恢复自动。点击「刷新选路」可查看首测状态和最近 16 条选路记录，包含访问的站点、协议、出口及原因。

命令行同样支持，组和节点序号从 0 开始。先用 `status` 查看组与成员，成员每页 16 项。时长单位为秒，最大 86400，填 0 或省略时持续到停止服务。以下命令可按需单独运行。

```sh
infin-router smart status 0        # 第一个 Smart 组
infin-router smart status 0 16     # 成员超过 16 个时，查看第二页
infin-router smart test 0 1        # 测试组内第二个节点
infin-router smart pin 0 1 900     # 固定 15 分钟
infin-router smart avoid 0 1 3600  # 取消对该节点的固定并避开 1 小时
infin-router smart unavoid 0 1     # 取消避开
infin-router smart reset 0         # 清除本组临时设置，保留学习结果
```

控制请求通过仅 root 可读写的本机 Unix 套接字发送。未增加网络管理端口。策略状态不写回订阅，停止服务后即清空。LuCI 只在主动查看后显示站点记录，需有管理写权限。仅在可信设备上查看，不要公开日志或截图。

## 导入和启动

普通配置请在「配置文件」选择「导出配置」，动态方案请使用「导出运行方案」。导出文件包含节点密钥，请仅通过可信的管理网络传输。文件不超过 2 MiB。使用 LuCI 时，在「服务 → infin」选择文件，点击「校验并导入」。保存并应用页面设置，检查配置后再点击「启动或重启」。网页上传还受本机 uHTTPd 与 RPC 消息大小限制，大文件建议改用 SSH。

也可将配置上传到路由器的 `/tmp/infin-config.json`，在 SSH 中执行以下命令。

```sh
infin-router import /tmp/infin-config.json
infin-router check
infin-router start
infin-router status
```

导入会先生成路由器配置，再调用 sing-box 校验。失败时保留原文件。成功后如服务已经在运行，请执行 `infin-router restart` 应用变化。确认使用正常后，可按需用 `infin-router enable` 设置开机启动。请及时清理临时上传的明文配置。

## 给局域网设备指定出口

1. 在 DHCP 设置中为设备保留固定的私有 IPv4。确保设备能访问路由器 LAN 地址及所选端口。
2. 在管理页开启「允许指定的局域网设备」，设置独立的随机密码，长度为 12 至 128 字节。至少添加一台设备，填写准确的 IPv4 和出站策略。选择 `@rules` 可沿用导入的分流规则，`REJECT` 拒绝连接，其他值必须对应已导入的出站标签，如 `DIRECT`、`PROXY` 或自定义组名。
3. 保存并应用、检查配置，再重启服务。此模式只监听逻辑接口 `lan` 的首个私有 IPv4。设备上的应用需手动设置 HTTP 或 SOCKS5 代理，服务器填路由器的 LAN 地址，端口默认 `2080`，用户名 `infin`，密码为上一步设置的密码。
4. 出口策略按照已认证连接的来源 IPv4 选择。没有列入名单的设备将被拒绝。服务不会修改系统 DNS、默认路由或防火墙，也不会接管未配置代理的应用。普通 HTTP/SOCKS 代理不提供客户端到路由器的传输加密，请勿向公网开放。

也可在 SSH 中配置一台设备。执行前替换示例地址，并使用已导入配置中的实际出站标签。

```sh
uci set infin.main.lan='1'
uci set infin.main.password="$(cat /proc/sys/kernel/random/uuid)"
uci set infin.tablet=device
uci set infin.tablet.address='192.168.1.14'
uci set infin.tablet.target='@rules'
uci commit infin
infin-router check && infin-router restart
```

在私密终端使用 `uci get infin.main.password` 查看密码。关闭 LAN 共享时执行 `uci set infin.main.lan='0'`、`uci commit infin`、`infin-router restart`。LAN 地址变化后也需重启服务。若启用开机启动后未能启动，请先确认 `ifstatus lan` 已取得私有 IPv4，再运行 `infin-router restart`。

## 运行边界

- 使用外部 sing-box 独立运行。导入会替换原来的入站、日志配置，不启动 TUN 或系统代理。支持常用出站、内核 URLTest、手动选择器和本地规则。普通 sing-box JSON 不含动态计划，只能得到手动选择器。使用上文所述运行方案才会启用相应的动态策略。规则集、外部文件及插件配置会被拒绝。
- 只导入自己信任的原生配置。设备设置和密码保存在 `/etc/config/infin`，原始 JSON 在 `/etc/infin-router/config.json`，运行文件在 `/var/run/infin-router/active.json`。这些文件和路由器备份可能含明文凭据。
- 使用 `infin-router stop` 停止，`infin-router disable` 取消开机启动。策略程序为单独安装的可执行文件。卸载前先恢复客户端代理设置，再执行 `opkg remove infin-router`。如不再使用，请自行核对并处理保留的私密配置。
- 仅构建 IPK 可在本目录执行 `node build.cjs --ipk-only`。全量构建先在 `host` 下使用 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags infin_router -trimpath -ldflags="-s -w" -o ../bin/host-linux-amd64/infin-router-core .`。同理构建 arm64 和 armv7（`GOARCH=arm GOARM=7`），然后在本目录执行 `node build.cjs`。程序文件按架构无关的 IPK 打包，内核另行安装。未提供 APK 包管理器版本。

## 验证范围

在 OpenWrt 24.10.5 x86_64 的隔离 QEMU 快照中，使用外置 sing-box 1.14.9 和合成配置测试。已确认 opkg 安装、命令行导入、错误文件被拒绝并保留旧配置、procd 启停、回环监听与 LAN 监听。对同一来宾本地 HTTP 服务发送认证代理请求，来源未列入时收到 502，加入名单后收到 200。LuCI 页面成功加载，点击「检查配置」后返回 `Configuration OK`。通过网页导入 JSON、重启、刷新得到 `running`，停止后返回 `inactive`。

另用两个隔离的本地 SOCKS 出口和不同的 HTTP 响应验证运行方案。Smart 加权后两次使用 B，移除权重后首两次使用 A，模拟 A 停机后两次均切换至 B。故障转移跳过关闭的首选节点并连接 B。轮询四次分别经 A、B、A、B。缺少策略程序、权重为零、探测选项类型错误、组成员不一致或策略类型未知时均拒绝导入。15 个成员的 Smart 组在检查时没有发起探测，启动后首轮由本地 SOCKS 测试端收到 12 个发往测试站的请求，没有连接外网。截图中设备与 LAN 地址相同，仅用于隔离测试，实际使用请填写设备自己的地址。

本版在同一隔离环境验证 Smart 手测新增一次请求并计入评分，独立首测在没有流量时不发包。首次使用时 15 个成员中测试了 12 个。全部拒绝时请求得到 502，状态为 `retry`。在同一配置中换上隔离的本地 TLS 测试端，每次回复额外延迟 280 毫秒。下一轮 12 个请求通过证书校验并收到 204，状态转为 `ready`，业务请求成功。单独手测再增加一次 204。临时固定 A 后请求转到 A，临时避开 A 后转回 B。命令行返回对应的站点、出口和切换原因，控制套接字权限为 `0600`。

通过 LuCI 验证了检查配置、取消与确认导入定时测试、导入加权运行方案、重启、刷新运行状态、测速失败提示、固定、避开、取消避开、恢复自动和停止。未在实体路由器、其他 CPU 或独立局域网设备上验证。本版补测了虚拟机中的 Smart UDP 本地回送。公网 UDP 和开机启动仍待验收。一次快照关机过程记录了系统 dnsmasq 异常，后续独立快照关机未复现。

![LuCI 中的 infin 页面与 Smart 临时控制](luci.png)

## 0.2.1 的切网与设备权限实测

在同一版 OpenWrt 的两次独立快照中，使用 0.2.1-1 IPK 和从安装包解出的 Linux amd64 路由程序。两台隔离客户端都从 dnsmasq 获取了各自的预留地址，随后通过 WireGuard 分别使用指定的节点。暂停一台不影响另一台。在切网期间撤销授权，回到原网络也无法重新接入。网络变化后需要本机管理员确认，重启服务后原授权保留。还验证了单服务端口限制、设备跟随 Smart 的实际出口和 LAN 来源限制。

分别切换上游网卡和同一网卡的网关，核对了 A 和 AAAA 解析结果与请求来源。每轮另有 8 项双网和 5 项网关回归通过。测试仅给独立的虚拟上游配置静态 IPv6 邻居，原防火墙保持不变。托管租约仍在使用时，卸载被阻止。恢复后核对原有网络、DHCP 和防火墙配置的 SHA-256 均未变化，dnsmasq 仍在运行，卸载成功。

复测说明见源码目录 `platforms/openwrt/qa/README.md`。仅在 x86-64 虚拟机上执行过这些测试，未使用真实的手机、ARM 软路由或互联网节点。

## DHCP 静态租约

仅在此路由器已提供 DHCP 服务时使用。先备份原配置，在管理页填好设备信息。运行 `infin-router dhcp-plan` 只预览。确认无冲突并在管理页允许后再执行 `infin-router dhcp-apply`。恢复用 `infin-router dhcp-restore`。应用后若有人又改过 DHCP 配置，恢复会停止以保留这些变化。卸载前应先恢复租约。隔离虚拟机验证了预览不落盘、拒绝重复应用、保护后续改动和原文件恢复。
