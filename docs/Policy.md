# infin 策略文件怎么写

适用于 Windows v0.3.13 及以上。订阅提供节点，策略文件决定哪些连接走哪些节点。一份文件可以同时定义多个策略组和一套规则。可以保存多份文件，每次启用一份。

[下载入门配置](https://raw.githubusercontent.com/allexxex/infin/v0.3.13/docs/policy.conf) · [按地区筛选](#按节点名筛选地区) · [串联节点](#链式代理) · [排查错误](#检查和排错)

## 从一份可用的配置开始

1. 在「订阅」添加并启用至少一个可用节点。在「策略组 → 策略配置」选「新建配置」，填好文件名。
2. 粘贴下方完整内容，点「检查」再点「保存并启用」。已有 `.conf` 文件也可选「文件导入」。想保留现有策略，先点「仅保存」。
3. 在「概览」切到规则模式。如果提示有待应用的更改，先应用，再用新连接测试。

```ini
[Proxy Group]
Smart = smart, include-all-proxies=true
Global = select, include-all-proxies=true

[Rule]
RULE-SET,LAN,DIRECT,no-resolve
FINAL,Smart
```

这份配置不依赖特定节点名。**规则模式**下，局域网流量直连，其余流量由 `Smart` 按站点和协议选路。**全局模式**下，跳过 `[Rule]`，直接使用 `Global`，可在「策略组」手动选择节点。**直连模式**下，流量直接访问目标。

## 写策略组和规则

`[Proxy Group]` 每行写 `组名 = 类型, 成员或参数`。组名由你取，后面可以直接引用。`Global` 是全局模式的入口，建议保留这个拼写。`Smart` 只是示例组名，决定选路方式的是等号右侧的 `smart`。

| 想实现的效果 | 写法 |
| --- | --- |
| 从已启用的节点中手动选一个 | `Manual = select, include-all-proxies=true` |
| 交给 Smart 自动选路 | `Smart = smart, include-all-proxies=true` |
| 按延迟自动选择 | `Fast = url-test, include-all-proxies=true` |
| 优先用第一个，故障时切换 | `Backup = fallback, HK-01, JP-01` |
| 依次经过两台代理 | `Relay = chain, HK-01, JP-01` |

`[Rule]` 每行一般写 `类型,匹配值,出口`。规则从上往下匹配，命中第一条就停止。先写例外，再写大范围规则，最后用一行 `FINAL,出口` 兜底。出口可以是组名、精确节点名、`DIRECT`（直连）、`REJECT`（拒绝）或 `REGEX(...)`。

例如，保留上面的 `[Proxy Group]`，把 `[Rule]` 整段换成下面的内容。`login.example.org` 会直连，`example.org` 和其他子域名会走 `Smart`。

```ini
[Rule]
DOMAIN,login.example.org,DIRECT
DOMAIN-SUFFIX,example.org,Smart
DOMAIN,ads.example.net,REJECT
IP-CIDR,192.168.0.0/16,DIRECT,no-resolve
FINAL,DIRECT
```

`DOMAIN` 只匹配完整域名。`DOMAIN-SUFFIX` 匹配域名本身及其子域名。`no-resolve` 表示不为判断这条 IP 规则额外解析域名。`#` 开头的整行可写注释。

## 按节点名筛选地区

如果节点经常改名，可以按名称筛选。下面两种写法都假设订阅中有类似 `JP-01`、`SG-02`、`日本 01` 或 `新加坡 02` 的节点。

```ini
[Proxy Group]
Asia = smart, include-all-proxies=true, policy-regex-filter="日本|新加坡|^(JP|SG)-"
Smart = smart, include-all-proxies=true
Global = select, Asia, Smart

[Rule]
DOMAIN-SUFFIX,example.org,Asia
DOMAIN-SUFFIX,example.net,REGEX(日本|新加坡|^(JP|SG)-)
FINAL,Smart
```

- 多个站点共用同一批候选时，用 `policy-regex-filter` 建组，规则直接引用 `Asia`。想从中手选，把 `smart` 改成 `select`。
- 只给一条规则筛选时，直接把 `REGEX(...)` 写在出口位置，由 Smart 从匹配的节点中选路。这里匹配的是**节点名称**，不会查询 IP 所在地。`|` 表示“或”，`^` 表示名称开头。
- 在「路由规则」的出站策略中选「按节点名正则匹配…」可预览候选。没有匹配时，先核对订阅中的实际命名。

## 链式代理

在「策略组 → 链式代理」按顺序选择入口、中转和出口，也可以直接写文件。把示例中的 `HK-01` 和 `JP-01` 换成两个已启用节点的**完整名称**。

```ini
[Proxy Group]
Relay = chain, HK-01, JP-01
Smart = smart, include-all-proxies=true
Global = select, Relay, Smart

[Rule]
RULE-SET,LAN,DIRECT,no-resolve
DOMAIN-SUFFIX,example.org,Relay
FINAL,Smart
```

规则模式下，访问 `example.org` 及其子域名时，流量依次经过 `HK-01 → JP-01 → 目标网站`。网站看到的是最后一跳的出口。其他非局域网流量仍由 `Smart` 选择单条线路。

- **再加一跳**　改为 `Relay = chain, HK-01, SG-02, JP-01`。支持 2 至 64 个不同的节点，别名 `relay` 也可导入。含逗号或等号的节点名请用英文双引号包住。
- **未命中规则也走链**　将最后一行改为 `FINAL,Relay`。这会保留上方的直连例外。
- **全局走链**　在「概览」切到全局模式，在 `Global` 中选 `Relay`。仅定义一个链式组不会让其他流量自动经过它。
- **验证链路**　应用配置并启动内核，在该链的详情里点「整链测速」。每一跳都要可达。请勿重复使用同一个节点。若下一跳使用 Hysteria2 或 TUIC，前一跳须支持 UDP。

### 让 Smart 自动选择入口或出口

Windows v0.3.11 起，在「策略组 → 链式代理」的入口或出口下拉框中选择 Smart 组。每条链只允许一端自动选路，中转使用固定节点。链内的 Smart 会排除所有固定节点，原组仍保留原来的候选。未选出可用节点时不会绕过固定跳直连。

```ini
[Proxy Group]
Smart = smart, include-all-proxies=true
FixedExit = chain, Smart, JP-01
FixedEntry = chain, JP-01, Smart

[Rule]
DOMAIN-SUFFIX,example.org,FixedExit
DOMAIN-SUFFIX,example.net,FixedEntry
FINAL,Smart
```

把 `JP-01` 换成实际节点名。访问 `example.org` 时，Smart 选择前往固定出口的入口。访问 `example.net` 时，先连接固定入口，Smart 再为目标站点选择出口。若只想从特定地区选路，可给 Smart 组加 `policy-regex-filter`。详情里显示最近一次成功的选择，后续连接可能不同。

## 检查和排错

| 现象 | 优先检查 |
| --- | --- |
| 提示缺少节点 | 按提示定位规则或组，核对完整名称、空格和订阅启用状态。固定链路需逐跳改名。普通分流可改用正则。 |
| 提示名称冲突 | 给组取独立名字，避免与节点、其他组或内置出口重名。例如 `Auto` 是保留名，可改用 `Smart`。 |
| 规则没生效 | 确认已启用正确文件、应用了更改并处于规则模式。把精确规则移到更宽泛的规则前面，再建立新连接。 |
| 链路可保存但测速失败 | 先单测每个节点，再从两跳开始逐个添加，检查协议和 UDP 支持。 |

分享文件前请删去真实订阅地址、凭据和其他私人信息。[Windows 使用指南](Windows.md) · [返回首页](../README.md)
