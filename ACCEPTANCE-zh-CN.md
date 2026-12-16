# infin v0.1.0-pre.2 验收记录

2026-12-16 · [下载预览版](https://github.com/allexxex/infin/releases/tag/v0.1.0-pre.2) · [安装与使用](https://github.com/allexxex/infin/blob/v0.1.0-pre.2/TUTORIAL-zh-CN.md) · [功能与限制](https://github.com/allexxex/infin/blob/v0.1.0-pre.2/功能对照.md)

Smart 在 infin 的运行方案中生效。单独导出的原生 sing-box JSON 只保留兼容的手动选择组。本版参考 [Surge Smart 的公开行为](https://manual.nssurge.com/policy-groups/smart.html)，没有做两款应用的公网性能对比。

## 六项行为

| 项目 | 受控验收 | 结果与边界 |
| --- | --- | --- |
| 慢握手提前切换 | 首选端故意延后 1.6 秒才完成握手，备用端正常 | 备用先完成并承接请求。整个测试的 5 次请求只发送了 5 份业务数据。竞速只发生在 SOCKS CONNECT 阶段，可能建立两条连接，已经发送的数据不会重放 |
| TCP 重传 | 在无外网的 Linux x86_64 虚拟机内，给单个测试接收端加入短时丢包。对照与丢包各重复两遍 | 无丢包均为 A → A，有重传均为 A → B。丢包时 8192 字节完整送达，A 的失败数仍为 0。观测到的重传字节占比约 49.93%，并非端到端丢包概率 |
| 实际下载速度 | 先建立快速基准，再使同站点连续两条 TCP 连接传完首个 1 MiB 的时间增加 | 后续连接改用 B。短于 1 MiB 的回复不计入速率样本，已有连接保留。测试核对了数据完整性和计时边界 |
| 站点与线路区分 | 让同站点改用 B 后同样变慢 | 解除对 A 的该项降级，暂停该站点基于速率的反复换线。此判断属于推测，持续慢或没有基准的站点不一定能识别 |
| 分批复测 | 验证高频成员、轮换覆盖和定时探测计数 | OpenWrt 虚拟机实测 15 个节点只探测 12 个。小组全测。手动测速不受自动批次限制 |
| 权重 | 权重输入、优先级顺序、非法表达式、备份恢复、导出及各端消费 | 新建与独立策略组均支持，例如 `Premium:0.9;Backup:1.3`。首条匹配生效，越小越优先，不能令故障节点排在健康节点前 |

## 平台验收范围

- Windows x64 使用 sing-box 1.14.9 运行 Go 竞态检测和本地代理测试。25 项顶层测试通过。另单独运行了两项联网测试，订阅 DNS、GitHub 公共端点和远程规则集加载通过。Windows 安装包解压后托盘与子进程自测通过。前端导出的双组方案通过命令行校验。系统代理、系统 TUN 与登录启动未实测。
- Linux x86_64 使用无外网 QEMU，14 项选路及传输测试、真实内核 TCP/UDP、本地配置校验、无界面启动、连接查询与停止均通过。CLI 三种架构的包内含 `infin` 和 `infin-console`。Linux ARM 实机及 GTK 托盘待验。
- Android 通过四份 APK 的预览签名、架构、清单与内容校验。x86_64 原生程序在 QEMU 及 Android 运行库中通过 14 项选路测试与模拟 TUN 的 TCP/UDP 回送。该环境没有完整 Android 系统。真机安装、VPN 权限、后台和电视遥控器仍待验。
- 工作台在桌面及模拟 Android 接口的 320、820、1366 像素宽度下验证了权重、视图与运行方案。加密备份和重新解锁已在桌面测试。
- OpenWrt 24.10.5 x86_64 虚拟机通过安装、LuCI 确认或取消定时测试、方案导入、权重、分批测试、故障回退、轮询、Smart UDP 本地回送、重启及停止。未覆盖实体路由器、ARM、开机启动和公网 UDP。
- macOS 云端通过 Smart 测试。Intel 和 Apple 芯片菜单栏应用都通过编译和临时签名验证。未公证，图形交互仍待验。
- iOS、iPadOS 和 tvOS 的共用策略层已通过受控 TCP/UDP 回环、权重及 TLS 探测测试。iOS 和 tvOS 工程在 GitHub Actions 上通过 Xcode 无签名构建。交付源码，未提供已签名 IPA，真机安装、系统授权和 VPN 接管待验。

## 统计口径与复查

- 一般 TCP 代理在传输层可以取得上游套接字时才统计重传。采集的是本机到代理的发送方向。桌面 TUN、QUIC、已有链式拨号、专用网络绑定、特殊 TLS 选项或不宜改动的域名解析路径会跳过。缺少观测时不把它当作零丢包，也不会读取本机回环连接的重传率作为节点依据。
- 速度比较基于同站点近 24 小时内的小时最优记录。连续两次达到基准的 3 倍且至少多 200 毫秒才触发，其他出口也同样慢时暂停 10 分钟。统计保存在内存中，重启后重新学习。
- [传输与竞速用例](https://github.com/allexxex/infin/blob/v0.1.0-pre.2/host/transport_test.go) · [评分与分批用例](https://github.com/allexxex/infin/blob/v0.1.0-pre.2/host/score_test.go) · [隔离虚拟机重传对照用例](https://github.com/allexxex/infin/blob/v0.1.0-pre.2/host/smart_loss_guest_test.go) · [Apple 构建](https://github.com/allexxex/infin/actions/runs/49724930866)
