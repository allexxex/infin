# 在网页上添加「导入到 infin」

适用于 **infin Windows v0.3.13+ 与 macOS v0.3.14+**。一个按钮可以把同一份配置中的节点、策略组、路由规则和 DNS 交给 infin 预览。网站只需提供一个公网 HTTPS 地址和一个普通链接。

## 从官网导入普通订阅

[在线订阅导入器](https://allexxex.github.io/infin/generator/) 可以将普通订阅、分流策略和 DNS 一起交给支持订阅草稿的客户端。Windows v0.3.30 支持这一路径。v0.3.18 及更早版本的网页导入仍需完整 HTTPS 配置地址。

1. 在 Windows 客户端的「订阅 → 网页导入」开启网页唤起。移到新目录后请改用当前版本。
2. 在官网填写公网 HTTPS 订阅地址，或封装了单个此类地址的 `sub://` 链接。导入器在本地解包并校验地址。可跳过「解析预览」直接让客户端读取，避免浏览器向订阅方额外请求一次。浏览器受跨域限制，预览结果也可能因客户端标识不同而有差异。
3. 选择策略组、分流规则和 DNS，点「一键导入 infin」。核对实际打开的应用和来源，读取后预览，确认无误再导入。默认保留原 DNS，自定义覆盖可在预览时取消。
4. 同地址的已启用独立订阅将沿用本机节点。新订阅默认手动刷新。只提取支持的节点，不采用订阅中的 DNS 或规则。策略组默认使用所有已启用的独立订阅。导入不会切换模式。

预览支持含独立节点的 Clash YAML、sing-box JSON、常见 3X-UI / Xray JSON、Base64 订阅、分享链接及 Surge / Shadowrocket 代理列表。配置中的外部节点源不会自动下载。

**只有原文或本地文件时**，切换到「订阅原文」粘贴后点「解析预览」，或直接选择不超过 4 MiB 的 UTF-8 文件。网页仅在本机解析。点「保存订阅文件」后，在客户端的「订阅 → 添加订阅 → 文件导入」打开该文件。文件保留原文和节点凭据，请勿分享。策略和 DNS 可另存为 `infin.conf`，在「策略组 → 策略配置 → 文件导入」中使用。

唤起地址采用 `infin://import?draft=…`，只接受单个未填充的 Base64URL 参数，解码后为 UTF-8 JSON 数组 `[1, HTTPS订阅地址, 策略文本]`。允许的配置限于导入器生成的 DNS、策略组与分流字段。不会执行脚本或请求其他来源。链接最长 8192 个字符。

**唤起地址包含订阅凭据，编码不提供保密性。** 只在可信设备上使用，切勿分享或记录唤起地址。地址由浏览器经系统协议处理程序传给本机应用。官网下载和复制的策略文本不含订阅地址。对于旧客户端或超长配置，可分别添加订阅、导入策略文件和设置 DNS。

## macOS 使用者首次设置

将通用版移入「应用程序」并打开一次，确认浏览器调用的版本。打开链接后核对来源，预览内容后再决定是否导入。如果浏览器没有响应，可在「订阅 → 网页导入」粘贴完整链接。

## Linux 与 macOS 本地试用版

以下移植版基于 v0.3.13，仅供本地测试。Linux 在解压目录执行 `./infin --install-launcher` 以注册当前用户的桌面入口，macOS 使用新套件构建并打开应用。两端在打开链接时均要求确认来源。若浏览器没有响应，可在「订阅 → 网页导入」直接粘贴完整链接。按钮写法和配置格式与 Windows 一致。

## 移动端本地试用版

Android 的手机、平板和电视界面可从「订阅管理 → 网页导入」打开，也可以使用网页上的同一链接。iPhone、iPad 与 Apple TV 暂提供源码。Apple 客户端使用同一个链接格式，点「预览配置」才下载，确认后另存配置。请在同一个文件中包含节点、策略组和内联规则。Apple 隧道保留原有的加密 DNS，忽略文件的全局 DNS。

## Windows 使用者首次设置

1. 打开要长期使用的 infin，在「订阅 → 网页导入」点「开启网页唤起」，确认关联到当前 Windows 用户。移动免安装目录或更换版本目录后，可在同一位置点「改用当前版本」。
2. 在网页点「导入到 infin」。浏览器询问是否打开应用时，核对应用名称。客户端已在运行时，导入框会出现在原窗口。
3. 核对配置来源，点「读取并预览」。如果文件还引用了订阅或规则集，infin 会列出这些来源，单独征得同意后才读取。
4. 检查节点、策略组、规则数量和 DNS 内容。文件提供 DNS 时默认勾选「同时使用上面的 DNS 和域名映射」。希望沿用现有 DNS 时取消勾选。
5. 点「确认导入」。若代理正在运行，请先确认可以短暂断开，按提示勾选网络权限后点「导入并应用」。原先未启动的代理会保持关闭。

**没有弹出窗口时**，在「订阅 → 网页导入」直接粘贴 HTTPS 配置地址或完整的 `infin://import?…` 链接，点「下一步」。也可以在这里关闭网页唤起。

## 站点作者接入

### 1. 准备一个 UTF-8 配置文件

[下载示例 web-import.conf](https://raw.githubusercontent.com/allexxex/infin/v0.3.13/docs/web-import.conf)。以下 IP 为文档示例地址，只用于验证导入，请换成自己的服务器、端口和解析器后再使用。

```ini
[General]
dns-server = 1.1.1.1, 9.9.9.9

[Proxy]
HK-01 = socks5, 192.0.2.10, 1080
JP-01 = socks5, 192.0.2.11, 1080
SG-01 = socks5, 192.0.2.12, 1080

[Proxy Group]
Smart = smart, include-all-proxies=true
Relay = chain, Smart, JP-01
Global = select, Smart, Relay

[Rule]
RULE-SET,LAN,DIRECT,no-resolve
DOMAIN-SUFFIX,example.org,Relay
FINAL,Smart
```

- `[Proxy]` 中是节点。`[Proxy Group]` 中的 `Smart` 从这份文件的节点中选路，`Relay` 自动选择入口并固定以 `JP-01` 出口访问目标。
- `[Rule]` 从上到下匹配。上例让局域网直连，`example.org` 及其子域名走代理链，其他流量走 Smart。切到全局模式时使用 `Global`。
- `[General]` 可以设置 `dns-server` 或 `encrypted-dns-server`。需要固定域名映射时可使用 `[Host]`。导入前请核对这些设置。
- 文件至少要有 `[Proxy Group]` 或 `[Rule]`。已在 infin 里添加独立订阅时，可以省略 `[Proxy]`，直接引用已有节点。需要从远程订阅读取节点时，也可用下面的完整示例，换成自己的订阅地址。`update-interval` 的单位是秒。

```ini
[General]
dns-server = 1.1.1.1

[Proxy Group]
Smart = smart, policy-path=https://example.org/nodes, update-interval=86400
Global = select, Smart

[Rule]
RULE-SET,LAN,DIRECT,no-resolve
FINAL,Smart
```

### 2. 提供 HTTPS 下载地址

将配置放在 HTTPS 端点上，例如 `https://example.org/team.conf`。请求应直接返回 UTF-8 文本，大小不超过 1 MiB。infin 自行下载文件，不能使用浏览器的登录 Cookie。不要把真实订阅地址、节点密钥或长期令牌放进公开仓库、网页源码或日志。私有配置可由已登录用户申请短期有效的专属下载链接。临时链接失效后，再次下载需要新地址。

### 3. 在网页加入按钮

```html
<a id="infin-import">导入到 infin</a>
<script>
  const configUrl = 'https://example.org/team.conf'
  const query = new URLSearchParams({ url: configUrl, name: 'Team' })
  document.getElementById('infin-import').href = 'infin://import?' + query
</script>
```

不使用 JavaScript 时，可直接写下面的链接。

```html
<a href="infin://import?url=https%3A%2F%2Fexample.org%2Fteam.conf&amp;name=Team">导入到 infin</a>
```

| 参数 | 写法 |
| --- | --- |
| `url` | 必填。对整个 HTTPS 地址做一次 URL 参数编码，包括地址中的 `?`、`&` 和 `=`。使用 `URLSearchParams` 时传入原始地址即可。 |
| `name` | 可选。导入后的策略文件名，省略时取域名。与已有文件同名时会追加序号。 |

唤起链接最长 8192 个字符，配置地址最长 4096 个字符。只接受公网 HTTPS 地址。请使用用户主动点击的链接，避免页面加载时自动跳转。

## 导入后的管理

- **查看与切换**　在「策略组 → 策略配置」查看新文件、编辑源文件或切回原文件。随文件导入的节点跟随策略切换，独立订阅仍保留。导入不会切换当前的规则、全局或直连模式。
- **DNS 的作用范围**　确认的 DNS 覆盖对整个工作区生效，切换策略后仍保留。可到「设置 → DNS」查看、修改或移除覆盖。
- **普通订阅**　如果只有 Clash YAML、Shadowrocket 分享链接或节点列表，请使用「订阅 → 添加订阅」。该入口只更新节点，保留策略和 DNS。

[更多策略写法](Policy.md) · [Windows 使用指南](Windows.md)
