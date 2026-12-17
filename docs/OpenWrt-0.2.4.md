# infin 0.2.4 · OpenWrt 安装与使用

在 [v0.2.4 下载页](https://github.com/allexxex/infin/releases/tag/v0.2.4) 下载下表所列文件与 [校验清单](https://github.com/allexxex/infin/releases/download/v0.2.4/SHA256SUMS.txt)。所有附件位于同一发布页。

适用于使用 `opkg` 的 OpenWrt 24.10。可以先让一台设备试用，再逐步配对其他设备。初次安装后服务处于停止状态，默认只监听路由器自己的 `127.0.0.1:2080`。不会自动开启局域网代理或 WireGuard 接入。

## 先选文件

在路由器执行 `uname -m`。所有架构使用同一个 [infin-router_0.2.4-1_all.ipk](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-router_0.2.4-1_all.ipk)。需要 Smart、故障转移、轮询或设备配对时，再安装对应的 `infin-router-core`。两个包均不包含 sing-box。

| 路由器架构 | 对应的策略程序包 | Linux 增强内核 |
| --- | --- | --- |
| x86_64 | [infin-router-core-linux-amd64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-router-core-linux-amd64.tar.gz) | [infin-core-1.14.9-linux-amd64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-core-1.14.9-linux-amd64.tar.gz) |
| aarch64 | [infin-router-core-linux-arm64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-router-core-linux-arm64.tar.gz) | [infin-core-1.14.9-linux-arm64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-core-1.14.9-linux-arm64.tar.gz) |
| armv7l | [infin-router-core-linux-armv7.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-router-core-linux-armv7.tar.gz) | [infin-core-1.14.9-linux-armv7.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-core-1.14.9-linux-armv7.tar.gz) |

1. 用发布页的校验清单核对所选文件，备份现有配置和旧版程序。若旧服务正在运行，请在合适时间先执行 `infin-router stop`，停止会断开连接。
2. 从上表对应的增强内核包解出 `sing-box`，安装到路由器的 `/usr/bin/sing-box` 并设为可执行。输入 `/usr/bin/sing-box version`，确认版本为 1.14.9。网络条件分流和设备接入需要 infin 增强内核。
3. 按下文安装 IPK 和策略程序。升级时请同步更新这两个组件。先导入从 infin 导出的运行方案，执行 `infin-router check`，通过后启动服务。只导入普通配置时不会还原 Smart 计划。导出文件可能含节点密钥。
4. 如需手机、平板分别接入，先阅读[设备配对和撤销方法](OpenWrt设备接入.md)。只能通过管理员终端完成配对。卸载前先让客户端停用代理，使用过托管租约时还需执行 `infin-router dhcp-restore`。

## 验证范围

OpenWrt 24.10.5 x86-64 隔离虚拟机通过 41 个检查点和 15 项回归测试，包括双层 SOCKS、固定前置、升级回退、断网恢复与双栈切路。LuCI 另通过 3 项离线检查。未验证实体路由器，ARM 包仅做构建和静态检查。详见[验收记录](验收-0.2.4.md)。

## 安装

1. 在路由器上安装适合 CPU 架构的 sing-box 1.14.x，执行 `/usr/bin/sing-box version` 确认路径和版本。安装包不含内核。确保有足够的闪存及内存，避免其他服务占用代理端口。
2. 从发布页下载 IPK 和 `SHA256SUMS.txt`，在电脑上核对校验值。通过路由器的管理页或 SCP 上传 IPK 至 `/tmp/`。
3. 在路由器 SSH 终端执行以下命令。安装前建议备份现有配置。

```sh
opkg install /tmp/infin-router_0.2.4-1_all.ipk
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

0.2.4 支持从桌面端导出的 [Smart 前置代理和独立测速设置](Smart-0.2.4.md)。前置代理通过节点的 `detour` 指向节点或策略组，不能成环或指向直连。先在工作区预览整份配置，核对并勾选 Smart 测速设置，再导出运行方案。节点的 `test-url` 和 `test-timeout` 分别覆盖 `[General]` 的 `proxy-test-url` 和 `test-timeout`。超时允许 0.1 至 10 秒，默认自动测试 5 秒、手动测试 6 秒。仅支持 HTTPS 的 `/generate_204`，主机限 `www.gstatic.com`、`connectivitycheck.gstatic.com`、`www.google.com` 和 `cp.cloudflare.com`。请求使用 HEAD，验证证书，只接受 204，不跟随跳转。命令行导入前请核对各组的 `smartProbe`，其中 `timeoutMS` 以毫秒计。

「首次连接前先测速」默认关闭，可在运行方案的 Smart 组中以 `"evaluateBeforeUse": true` 开启。手动固定时跳过首测。自动选路的首批请求共用一轮测试，最多等待 8 秒。没有出口通过会拒绝本轮请求，稍后再有请求时重试。启用后需确保测试站可达。若同时启用定时测试，首个定时周期到期时也可触发首测。

Smart 优先沿用表现相近的出口，并偶尔试用其他近似候选。仅有 IP 时，使用本地 IPtoASN 数据表（PDDL 1.0）参考同一自治系统的历史表现。Smart 在连接建立缓慢时尝试备用线路。对于能观测到的真实上游 TCP 连接，重传越多，优先级越低。UDP、特殊拨号配置和部分域名节点没有重传样本。传输速度根据 TCP 首个 1 MiB 计算，多条线路访问同一服务都慢时会暂缓换线。已有连接不会重放。

## 配对 WireGuard 设备

从 0.2.1 起，在 OpenWrt 本机的 root 终端运行 `infin-router gateway status` 查看状态。配对需要动态运行方案、匹配版本的 `infin-router-core` 和 infin 增强内核。网关功能默认关闭，LuCI 和 rpcd 未增加配对命令权限。配对文件含设备密钥，只交给对应设备。请按[设备接入与撤销说明](OpenWrt设备接入.md)完成配对和启动。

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
- 使用 `infin-router stop` 停止，`infin-router disable` 取消开机启动。策略程序为单独安装的可执行文件。卸载前先恢复客户端代理设置和托管租约，再执行 `opkg remove infin-router`。如不再使用，请自行核对并处理保留的私密配置。

## DHCP 静态租约

仅在此路由器已提供 DHCP 服务时使用。先备份原配置，在管理页填好设备信息。运行 `infin-router dhcp-plan` 只预览。确认无冲突并在管理页允许后再执行 `infin-router dhcp-apply`。恢复用 `infin-router dhcp-restore`。应用后若有人又改过 DHCP 配置，恢复会停止以保留这些变化。卸载前应先恢复租约。隔离虚拟机验证了预览不落盘、拒绝重复应用、保护后续改动和原文件恢复。
