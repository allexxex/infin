# infin 0.2.4 Smart 代理链与测速设置

## 用两条前置线路连接同一个出口

1. 先备份当前配置。打开「订阅管理 → 导入」，选择「导入整份配置」，粘贴[代理链示例](Smart-代理链示例.conf)的内容。也可从发布页下载 [Smart-chain.conf](https://github.com/allexxex/infin/releases/download/v0.2.4/Smart-chain.conf)。示例里的 127.0.0.1 和端口仅为演示，请替换为自己的有效节点。已导入过节点时，也可删除示例的 `[Proxy]` 区块，直接在组内填写已启用的节点名。
2. 预览时检查 Front、Back、Choose 三个组和 FINAL 规则。只想导入自己的配置时无需使用示例。文件里的 Smart 测速参数需单独确认，未勾选时保留原设置。确认会更新同名组和分流规则，按需勾选保留本机规则。
3. 使用规则模式。对 example.org 的连接会先经 Front 选出的 RelayA 或 RelayB，再从 Exit 到达目标。其他连接走 Choose。选 Back 即使用双跳，选 Front 则只经过前置。要让所有连接强制双跳，改为 `FINAL,Back` 并检查其他规则。
4. 原来的 Exit 仍可独立使用。在策略组里看 `Exit (via Front)`，启动后对 **Back 组** 测速，才能验证组合链路。单独测 Exit 只能说明原节点可用。临时固定 Front 的某个成员后，失败也不会换到另一个成员。解除固定恢复自动选择。

```ini
[General]
proxy-test-url = https://www.gstatic.com/generate_204
test-timeout = 5

[Proxy]
RelayA = socks5, 127.0.0.1, 18081
RelayB = socks5, 127.0.0.1, 18082
Exit = http, 127.0.0.1, 18083, test-timeout=4

[Proxy Group]
Front = smart, RelayA, RelayB
Back = smart, Exit, underlying-proxy=Front
Choose = select, Back, Front

[Rule]
DOMAIN-SUFFIX,example.org,Back
FINAL,Choose
```

## 其他写法与限制

- 可在节点末尾写 `underlying-proxy=Front`。组级设置覆盖该组内直接成员的前置，嵌套组和显式直连成员保持原路。前置组不得含 DIRECT、拒绝或循环引用。WireGuard 可作首跳。Hysteria2、TUIC 等需要所有前置候选具备 UDP 能力。
- Smart 直接作为前置时，出口握手未成功可换其他前置，单次最多尝试三条。已经交给业务的连接不会重放请求。UDP 关联成功不等同于远端响应，已发送数据报不会再发。每个关联上限 128 个目的地，满时可回收超过 30 秒无收发且没有待回复请求的会话。
- 外部策略支持 `external-policy-name-prefix`，`external-policy-modifier` 目前只接受 `"underlying-proxy=Front"`。同一来源的前缀和改写需一致。刷新只更新已授权来源的节点，新增规则或变更测速授权请重新预览整份配置。跨端迁移请带上组定义和计划，单独把 JSON 交给原版内核无法运行 infin Smart。
- 支持 `[General]` 的 `proxy-test-url`、`test-timeout` 和节点的 `test-url`、`test-timeout`。节点参数按来源、名称优先。允许 0.1 到 10 秒，地址仅限 HTTPS 的 www.gstatic.com、connectivitycheck.gstatic.com、www.google.com、cp.cloudflare.com 的 /generate_204。组测速使用确认过的参数，可在「策略组 → PROXY 高级设置」清除。独立测速和直连检测沿用默认地址。
- 缺少握手历史时，Smart 在 400 毫秒后可尝试下一条普通候选，最多同时建立三条连接。已发送请求连续静默三秒记一次失败，后到的响应仍交付。其他正常并发请求、切网前的样本及仍在上传的请求有单独保护。
- 运行时限制为最多 4096 个 Smart 前置与出口的组合。链路深度一般最多 64 层，OpenWrt 渲染阶段最多 32 层。Apple 文件模式合计最多 64 个节点，需同时导入策略组和分流规则，链式测速需启动隧道。OpenWrt 请先用桌面端导出带计划的路由器配置。

## 升级与回退

Windows 用户可将[免安装包](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-0.2.4-windows-x64-portable.zip)解压到新目录，运行 `infin.exe`。若旧版仍在代理，可等用完后从托盘退出旧版，再按新版提示重试。回退时先退出新版，再打开原目录中的旧版。两个版本共用用户存档，旧版可能无法解析新版策略，请保留升级前的加密备份。

infin 独立实现 Smart，未与 Surge 逐连接对照。支持的策略改写仅限上文列出的形式。各平台测试条件与结果见[验收记录](验收-0.2.4.md)。
