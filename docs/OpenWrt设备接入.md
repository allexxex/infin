# OpenWrt 设备接入

把手机、平板或另一台电脑作为独立的 WireGuard 设备接入这台路由器。每台设备可以走当前规则、固定走某个节点，或仅访问一项内网服务。接入只绑定管理员选择的私有 IPv4 地址。不会自动改防火墙、DHCP、系统路由或端口映射。设备需能到达该地址和 UDP 端口。

## 首次配对

1. 安装 0.2.4 的 IPK、对应架构的 `infin-router-core` 和带网关支持的 infin 增强内核。按路由器说明导入含 Smart 或其他动态组的运行方案，启动主代理。在路由器的管理员终端执行 `infin-router gateway status`。核对 `enhanced` 为 `true`，从 `interfaces` 选一个与设备相通的可信 LAN 地址，从 `nodes` 找到可用节点名。
2. 用实际地址、端口和节点名替换下面的示例。这个例子给平板分配一个独立身份，允许通过节点 A 使用 TCP 和 UDP，有效 60 分钟。

```sh
infin-router gateway pair /tmp/tablet.conf <<'JSON'
{"label":"平板","bind":"192.168.1.1/24","port":51820,"mode":"node","node":"A","minutes":60}
JSON
```

3. 通过可信的本机连接将 `/tmp/tablet.conf` 复制到这台平板，导入 WireGuard。该文件只允许管理员读写，已有文件不会被覆盖。它含客户端私钥，请勿粘贴到聊天、日志或工单。导入后移除临时副本。设备文件丢失时，撤销相应设备再重新配对。
4. 在路由器执行 `infin-router gateway start`，再开启平板的隧道。用 `infin-router gateway status` 核对 `active` 和 `peers` 中的握手、连接及设备 ID。配对本身不打开端口。加载新方案或主服务重启后，需要再次明确启动接入。

## 可选范围

| 需求 | 配对时填写 |
|---|---|
| 沿用主代理规则、Smart 分流 | `"mode":"rules"`，省略 `node`。主代理必须仅监听本机，避免混用局域网代理的来源授权。 |
| 使用固定节点 | `"mode":"node","node":"A"`。若 A 被移除，本项停止可用，不会自动放宽权限。 |
| 仅访问局域网服务 | `"mode":"service","target":"192.168.1.30:8443","transport":"tcp"`。目标须在绑定网段内，不能是路由器本机、网络或广播地址。客户端只包含这一个目标的 /32 路由。 |
| 限制协议或端口 | `"transport":"tcp"` 或 `"transport":"udp"`。规则和固定节点可加 `"ports":[80,443]`，每个设备最多 16 个不同端口。 |
| 限制时间 | `"minutes":60`。可填 1 到 525600 分钟。省略或填 0 为长期授权。 |
| 指定客户端 DNS | `"dns":"1.1.1.1"` 等可访问的公网 IPv4 地址。需允许 UDP 53。仅限规则或固定节点模式。 |
| 自己保管私钥 | 在客户端创建 WireGuard 密钥对，只把公钥放在 `"public"` 中。返回 `ownKey=true` 时，文件中没有私钥，需在保留原设备私钥的前提下使用这些参数。 |

首台设备确定地址和端口。其他设备共用这组参数，最多 32 台。规则和固定节点模式配置的是 IPv4 默认路由，IPv6 和未显式指定的 DNS 仍受客户端系统设置影响。通过设备接入访问同网段的服务，请使用限定服务模式。接入地址与设备要访问的 LAN 服务地址应保持稳定。

## 日常管理

在状态结果的 `peers` 中找到对应的 `id`，把下列命令中的 `ID` 换成该值。请在受信的管理员会话中查看状态，其中含设备名称和接口信息。

| 操作 | 命令 |
|---|---|
| 暂停一台，断开它的现有会话 | `infin-router gateway pause ID` |
| 恢复未过期的授权 | `infin-router gateway resume ID` |
| 删除一个设备的授权 | `infin-router gateway revoke ID` |
| 停止接入并保留设备 | `infin-router gateway stop` |
| 从现在起续期两小时 | 停止接入后执行 `infin-router gateway renew ID 120`，再启动 |
| 临时切网，回到同一已确认网络后恢复 | 启动时用 `infin-router gateway start resume` |
| 接受新的可信网络 | 停止接入，核对实际网络及 `status` 里的 `networkMatches` 和 `networkProof`。确认后执行 `infin-router gateway trust PROOF`，再单独启动 |
| 清空配对和服务端身份 | 停止接入并确认要移除所有设备。读取 `status` 中的 `revision`，执行 `infin-router gateway forget REVISION`。旧设备文件随即失效 |

新增设备、续期或换绑前先停止设备接入。接入服务与主代理分开，单独停止接入会结束所有接入设备的会话。若磁盘写入、权限收紧或校验失败，请先检查状态，必要时停止接入，再核对设备权限后重试。

## 管理边界

管理命令只在路由器本机通过权限为 0600 的 Unix 套接字通信。LuCI 和 rpcd 不获取客户端私钥。设备授权与网关身份保存在 `/etc/infin-router/gateway/`，本机加密密钥也在这个仅管理员可读的目录里。请把路由器备份视为敏感资料。`/tmp` 里的配对文件会在重启后消失。

查看状态时若提示需要动态运行方案，请先确认主服务使用 `infin-router-core run`。普通静态方案由 sing-box 直接启动。若 `enhanced=false`，请检查 `/usr/bin/sing-box` 的版本和构建来源。切换设备网络后，握手和访问都应重新核对。
