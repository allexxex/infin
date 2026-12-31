infin 0.3.30　Windows x64 免安装版

节点兼容与编辑

  Base64 订阅解码后可选择节点，直接修改 JSON。远程订阅的单节点修改保存在本机，刷新后保留。
  旧版 Clash 订阅若保留了原文，可在编辑页点击「检查」离线重新解析，预览后保存。
  支持从常见 3X-UI / Xray JSON 中提取独立节点。遇到不兼容项，手动确认后可只保存可用节点。
  证书验证失败和握手中途断开将分别显示。关闭连接的提示无法单独确定故障原因。

  从 Clash 导入的 VMess 自动加密使用 AES-128-GCM，覆盖 WS、gRPC、TCP 等传输。
  原生 sing-box 节点的 auto 由内核处理。若节点依赖旧版行为，可单独将 security 设为 aes-128-gcm。

一键测速

  一键测延迟时，默认同时测 4 个节点。任一节点完成或超时，就立即补上下一个，其他节点可继续测试。
  「延迟设置」可调整并发数。选择「停止后续测试」会让正在测的节点完成，「立即取消」会同时停止正在测的节点。

连续点测

  在「策略组」连续点击不同节点的延迟按钮，默认 4 个同时测速，其余排队。重复点击同一节点不会重复发起测试。
  每个节点从实际开始测试计时，1 秒仍无首响会提示「1s 内无返回」。默认超时 6 秒，可在「延迟设置」调整。
  列表先显示首响。复用测速成功后，大字显示复用延迟，下方小字显示首响。复用失败时保留首响。
  延迟排序和历史仍按首响计算。点击「立即取消」可同时结束当前测试和排队任务。

订阅兼容和延迟历史

  新订阅默认用 Clash 标识读取一次，自动识别 JSON、YAML、Base64 等格式。支持 HTTPS 和 sub://。
  旧订阅保留原标识和更新频率。在「编辑源文件」中可改选 Clash、infin 或 Shadowrocket，读取后确认保存。
  服务商可能限制激活次数，请避免反复读取。新建订阅默认手动更新。已有至少 3 个节点且数量减半
  或更少时，刷新会保留原订阅，需在编辑页确认更换。
  在「设置 → 网络设置 → 延迟设置」选择目标、超时、次数和并发。失败复测默认关闭，开启后最多复测两轮。
  在策略组中打开线路菜单的「延迟历史」，查看首响分布、超时和失败。历史随工作区保存，最多 7 天、共 8192 条。
  手测状态 5 分钟后过期。内核切换或换网会重置当前状态。未通过仅指本次检测，目标站也可能不可用。

连接中的 DNS

  「连接」和「最近结束」在域名旁标注目标 DNS。点「详情」可查看分流查询和虚拟地址还原。
  可按「阿里」「交给节点」「Cloudflare」或解析器 IP 筛选。查看记录不会重新解析域名。
  「缓存关联」仅表示域名与 IP 匹配内核缓存，无法确认应用使用了哪条 DNS 记录。
  「交给节点」表示代理出站使用域名，节点实际使用的递归 DNS 不可见。

智能 DNS 分流

  打开「概览 → DNS」。新工作区和沿用默认系统解析的旧工作区默认启用，原有手动 DNS 设置会保留。
  规则模式按现有规则分流。直连用阿里公共 DNS 加密解析，代理连接使用虚拟地址将域名交给支持的节点，拒绝域名在本机拦截。
  IP 地区、地址族等判断需要真实地址时，经代理访问 Cloudflare 加密 DNS。节点服务器自身用国内 DNS 引导。
  本地映射和系统解析例外仍生效。仅使用系统代理时，其他应用独立发起的 DNS 查询可能绕过内核。
  启用 TUN 后，在「DNS 泄露检测」选择走代理的后缀，点击「开始检测」。检测结果只反映本次系统查询。
  检测直接对照 Windows DNS 客户端的 A 和 AAAA 记录。即使节点只支持 IPv4，也无需为检测开启 IPv6。
  修改后保存并应用更改。关闭智能 DNS 分流可恢复手动配置。切换或重启内核后，旧的虚拟地址会失效。

官网在线导入

  订阅 → 网页导入 → 开启网页唤起或改用当前版本。请勿转发带订阅令牌的唤起链接。
  https://allexxex.github.io/infin/generator/

实测出口地区

  在策略组的 Smart 或链式代理中打开「出口地区」。允许和排除列表可分别搜索、多选，排除优先。
  只对设置限制的组及继承限制的链生效。通过每条完整路径请求 ipify 的 IPv4、IPv6 回显，按本地地区库判断。
  回显服务会看到出口 IP。结果仅在内存中保留十分钟，换网后失效。可在「实测出口」展开详情并手动复检。
  IPv4 和 IPv6 分别判断，单栈通过时只走该地址族。两者都不合格时阻止连接。受限组拒绝未验证的 UDP。
  域名使用内核配置的 DNS 解析，向代理发送合格地址族的具体 IP。双栈均可用时优先 IPv4，建连失败时可尝试 IPv6。
  指定 IP 的请求只使用原地址族。不会回退直连。按目标分流、出口轮换和地区库差异会影响结果。
  请使用本版 infin 策略文件或运行方案。旧版或独立 sing-box 无法保证执行地区限制。

开始使用

  右上角的太阳或月亮按钮可切换明暗主题。标题栏跟随窗口配色，高对比度下保留系统标题栏颜色。
  双击 infin.exe，或从桌面的「infin 试用版」打开。请保留 app 和 notices 目录。
  若出现新旧版本切换提示，旧连接仍会继续运行。方便断开时从旧版托盘选择「停止并退出」，再点「重试」。
  两个版本共用这台电脑的工作区。切换前可在「设置 → 安全与备份」导出加密备份。
  需要 Windows 10 22H2 或 Windows 11 x64 和 WebView2 Runtime。本地构建未做发行签名。

订阅和策略文件

  在「订阅」中通过 HTTPS 地址、文件或手动输入添加线路。每份远程订阅可单独设更新周期。
  订阅支持 Clash YAML 或节点文件、Shadowrocket 分享链接列表、Base64 和 [Proxy] 配置。只导入支持的节点，不会导入其策略组、路由规则和 DNS，也不会跟随外部节点源。仅含外部引用时，请直接添加节点源地址。
  如需一次导入节点、策略组、路由规则和 DNS，在「订阅 → 网页导入」点「开启网页唤起」，再单击网站的「导入到 infin」。也可以直接粘贴 HTTPS 配置地址。同一工作区的 DNS 覆盖在切换策略后仍会保留。
  网页接入和使用教程见 https://github.com/allexxex/infin/blob/v0.3.30/docs/WebImport.md
  替换、停用或更新订阅前会核对当前策略。若缺少指定节点或规则正则没有匹配项，infin 会指出受影响的规则并保留原订阅。可先启用其他含所需节点的订阅，或修改对应的策略文件。
  「编辑源文件」修改本机保存的副本。旧订阅没有留存原文时，由已识别的节点生成可编辑的 JSON。
  修改远程订阅后会暂停自动更新，避免覆盖本地编辑。托盘常驻期间可检查到期的订阅。
  在「策略组 → 策略配置」中管理整份策略。支持 HTTPS、文件和空白新建，也可复制、检查和导出。
  多份配置可共存，启用一份时会切换整套策略组和分流规则。独立订阅、DNS 和测速偏好保持不变。
  支持常见 Surge 策略语法。无法无损转换的旧策略使用 infin JSON。检查结果会列出兼容性提示。
  在 [Proxy Group] 中写入 Global = smart, include-all-proxies=true 即可指定全局模式的智能出口。
  组名 Global 不区分大小写。模式切换不修改规则，其他组名和规则目标请保持拼写一致。
  在「路由规则」的出站策略或默认出口中，选择「按节点名正则匹配…」可预览符合条件的节点。策略源文件中也可直接写入

  [Rule]
  DOMAIN-SUFFIX,example.org,REGEX(日本|新加坡|🇯🇵|🇸🇬|^(JP|SG)[- _])
  FINAL,Smart

  示例中的 Smart 须在 [Proxy Group] 中定义。REGEX 是 infin 扩展，匹配启用订阅中的节点名称，忽略大小写，不查询 IP 所属国家。相同表达式共用一个 Smart 组，随订阅变化重新匹配。支持分组、字符类、竖线、锚点和 * + ?，最长 128 字符。不支持环视、反向引用和大括号重复。表达式含逗号时请为整个 REGEX(…) 加双引号。
  「仅保存」用于保留草稿。启用前会检查引用和策略。修改正在运行的代理前会要求确认，可能中断旧连接。
  导出的源文件可能包含敏感信息，请妥善保管。完整迁移请使用加密备份。

连接与测速

  在概览选择规则、全局或直连。全局模式暂停分流，使用全局策略出口。切回规则模式会恢复分流。
  手动选择时可点延迟单测，或一键测速。右键打开更多方式。下载和上传测试可能消耗套餐流量。
  在「设置 → 网络设置」调整测速偏好。Smart 会根据连接选路，自动测速显示实测优选出口。
  在「策略组 → 链式代理」中按顺序添加两跳或更多节点。首跳为入口，最后一跳为出口。可将代理链用作规则默认出口或全局出口。
  入口和出口可任选一端使用 Smart 自动选路。选择已有 Smart 组或在下拉框中新建，链内会排除所有固定节点。详情中显示最近成功使用的候选。
  策略文件示例，先定义 Smart = smart, include-all-proxies=true。入口自动、出口固定写 Relay = chain, Smart, JP-01，反向写 Relay = chain, JP-01, Smart。请将 JP-01 换成实际节点名，并在规则中引用 Relay。
  在概览或托盘菜单点「系统代理」直接启用 Windows 代理，或点「TUN 模式」通过虚拟网卡接管路由。
  两种方式互斥，点亮的开关表示正在运行。再点一次即可停止。切换接入方式或出站模式时可能会中断连接。
  启动时可切换页面或在右下角取消。取消后请等当前操作结束，切换失败时会尝试恢复旧配置。
  只想让指定应用走代理，可在「设置 → 网络设置」点「仅运行本机端口」，然后在应用中配置概览显示的地址和端口。
  连接页可查看活动请求和视频诊断。规则页可调整匹配顺序、默认出口和规则集。

TUN 服务

  普通权限打开 infin，首次点「TUN 模式」选择「安装并开启」，确认一次 Windows 管理员授权。下次开启无需提权。
  也可以在「设置 → 网络设置 → TUN 服务」单独安装。此操作不会开启 TUN。可在这里刷新状态、修复或卸载服务。
  服务名 InfinTun，安装在系统 Program Files 下的 InfinTun 目录。开机自动待命，只接受安装时指定的 Windows 账户。
  服务仅负责创建虚拟网卡、配置路由和传递数据包。订阅、DNS 和代理分流由原来的普通权限内核处理。
  服务模式使用随附增强内核，支持 IPv6、接管系统 DNS 和 MTU。「严格路由」需要以管理员身份直接运行 infin。
  删除免安装目录不会自动卸载服务。如需移除，请先关闭 TUN，再在网络设置中卸载并确认 Windows 授权。

设置与共享

  DNS 支持系统、自定义解析器、分流、域名映射和高级 JSON。高级工具提供模块、调试和运行方案导出。
  代理共享默认关闭。仅在可信私有网络中使用，选择本机地址开启，设备请求后核对其 IP 并逐台允许。
  设备重试时可使用显示的地址和端口连接 HTTP 或 SOCKS5。授权按 IP 识别，地址重新分配前请撤销授权。
  关闭共享、切换网络或停止内核会撤销共享。应用不会新增防火墙放行规则。设备与网关仍提供 WireGuard 配对。
  网络和代理异常通知可在托盘中设置。关闭窗口会保留托盘，彻底退出请选择「停止并退出」。
  Ctrl+1 到 Ctrl+5 对应顶部导航，Ctrl+O 打开订阅，Ctrl+Q 退出。

更新 infin

  在「设置 → 应用更新」查看客户端版本。默认在启动后自动检查 GitHub 稳定版，检查成功后每 24 小时再查。可关闭自动检查或随时手动检查。
  自动检查只查询版本和校验信息。选择「一键更新」并确认后才会下载。请留在更新页等待重启，切换页面后可回来手动重启。下载期间可取消。
  免安装版下载 Windows x64 ZIP，安装版下载 MSI。程序会核对 GitHub 提供的 SHA-256 和版本清单。关闭前会备份本机配置，重启会断开现有连接。
  配置、订阅、策略文件和偏好保存在当前 Windows 账户中。更新不会替换这些文件。最近一次更新前的加密备份位于 %LOCALAPPDATA%\infin\updates\before-update.bin。
  普通权限运行时才可更新。共享、网关或调试等任务需要先停止。应用更新与下方的 sing-box 内核更新分别控制。

本地存档与回退

  默认用 Windows DPAPI 保护存档。设置密码后需要解锁才能使用保存的配置。
  「设置 → 应用更新」可恢复到保留的上一版试用快捷方式，下一次启动时生效。应用回退不会自动回退配置。

许可

  除另有标注外，infin 的原创代码采用 MIT 许可证。含 GPL 代码的组件、修改版 sing-box 和第三方依赖保留各自的许可。详见 notices/THIRD-PARTY.md 和源码中的许可声明。

MIT License

Copyright (c) 2026 allexxex

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
