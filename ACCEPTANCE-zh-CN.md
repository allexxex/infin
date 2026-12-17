# infin v0.2.2 验收记录

2026-12-17 · [发布页](https://github.com/allexxex/infin/releases/tag/v0.2.2) · [源码](https://github.com/allexxex/infin/tree/v0.2.2) · [安装教程](https://github.com/allexxex/infin/blob/v0.2.2/TUTORIAL-zh-CN.md) · [已知差距与实测数据](https://github.com/allexxex/infin/blob/v0.2.2/docs/Smart-对比-0.2.2.md)

## 适用范围

Windows 免安装包已经启动并核对版本。下列测试覆盖本机回环、隔离虚拟机及合成网络条件，不代表所有网络、设备或第三方服务的表现。专项用例和综合测试有重叠，请勿相加。

| 项目 | 已验证 | 尚未验证或不包含 |
| --- | --- | --- |
| Windows x64 | 原生窗口、同一配置存档、打包控制器、临时调试服务与设备入口。ZIP、解出的 MSI 与免安装目录均为相同 20 个文件 | 未实际覆盖安装 MSI，未做商业签名。本轮没有修改系统代理、TUN、信任根或登录项 |
| Linux | x86-64 虚拟机 60 项网络测试，含丢包、延迟应答、默认路由变化及撤销。三架构交叉构建 | 未逐一启动各桌面环境，ARM 硬件待验 |
| OpenWrt | 24.10.5 x86-64 隔离虚拟机 32 个检查点，含设备授权、DHCP 保留与恢复、分流、回滚和卸载 | 沿用 0.2.1-1 IPK，策略程序随本版更新。未在实体路由器测试 |
| Android | 四个 APK 校验签名、对齐、原生库和资源，手机、平板、TV 页面及桥接在隔离环境通过 | 包内版本 0.2.2-local，沿用预览签名。本轮没有在设备或模拟器实际运行 VPN |
| macOS | 双架构控制器和增强内核的构建与归档检查 | 需在 Mac 上编译 AppKit 程序，未真机启动或公证 |
| iOS、iPadOS、tvOS | Swift 语法、Go 绑定、选路逻辑回环、交叉编译检查 | 未完成本版 Apple SDK 完整构建、签名或真机 VPN 验收 |

## 关键路径

- 共享页面 163 项测试通过。Windows Go 主包竞态检查 191 项通过，3 项公网测试另轮运行通过，测量中切网的用例在 Linux 虚拟机通过。更正 Smart 预热提示后重新构建相关包，复跑前端和成品控制器测试。
- Windows 重新从源码构建后 19 个对应文件逐字节相同，主程序差别仅为编译时间戳。验收后更新发布文档和许可索引，保留已测二进制文件。包内若有旧版源码文件名，请以本次发布的 `infin-0.2.2-source.zip`、`sing-box-1.14.9-source.tar.gz` 与 `THIRD-PARTY.zip` 为准。
- Smart 专项竞态检查 62 项通过。复核另跑 20 个定向回归。前两条线路各延迟两秒时，第三条冷启动约 1.61 秒接手，预置握手历史时约 252 毫秒。两轮均仅获选线路收到业务数据。
- 跨网与网关 21 项通过。中继 6 项连续三轮通过。实际 Windows 中继连接两台测试客户端，验证了转发、重连、端口隔离、暂停与撤销。未投放公网中继。
- HTTPS 调试 11 项连续三轮通过，含本机 curl 与受控测试服务。授权仅覆盖显式设置的客户端及目标，不包含全机透明解密或 HTTP/2、HTTP/3 解密。

## 已知问题

首次检测的总预算可能先于健康成员开始测试而耗尽。临时固定仍会经过首次检测。若组内有多条失效线路，保留首次等待关闭或将健康节点放在前面。全选节点会包含其他已启用来源。单站失败表最多保留 32 个节点，更多候选全部失败时整站保护可能不触发。详见 [复测记录](https://github.com/allexxex/infin/blob/v0.2.2/docs/Smart-对比-0.2.2.md)。

## 如何复测

在解压后的源码根目录执行 `node check.cjs` 和 `node --test src/*.test.cjs`。进入 host 目录运行 `go test -count=1 -v ./...`。有可用 C 工具链时可另跑 `go test -race -count=1 -v .`。真实内核回环依赖 INFIN_TEST_EXTENDED 或 INFIN_TEST_CORE，请核对跳过记录。交叉平台测试还需对应 SDK 和虚拟机。

[查看 pre.3 的历史验收](https://github.com/allexxex/infin/blob/v0.1.0-pre.3/ACCEPTANCE-zh-CN.md)
