# infin v0.2.4 验收记录

2026-12-17 · [发布页](https://github.com/allexxex/infin/releases/tag/v0.2.4) · [源码](https://github.com/allexxex/infin/tree/v0.2.4) · [安装教程](https://github.com/allexxex/infin/blob/v0.2.4/TUTORIAL-zh-CN.md) · [Smart 与各平台实测数据](https://github.com/allexxex/infin/blob/v0.2.4/docs/验收-0.2.4.md)

## 验证范围

测试使用回环服务、合成网络和隔离虚拟机。下表区分了实际运行、构建检查和未覆盖的场景。专项回归与综合测试可能重叠。

| 平台 | 已验证 | 未覆盖 |
| --- | --- | --- |
| Windows x64 | 免安装版控制台导入、保存与策略组操作。解出的 MSI、ZIP 和免安装目录共 20 个文件逐一相同 | 未执行 MSI 安装，未修改系统代理、TUN 或证书信任 |
| Linux | x86-64 虚拟机通过 72 项测试，含切网、重传恢复、UDP 与 Smart 代理链。另通过 5 项启动器测试 | 未在图形桌面或 ARM 设备运行 |
| OpenWrt | 24.10.5 x86-64 虚拟机通过 41 个检查点和 15 项回归，另有 3 项 LuCI 离线检查 | 未在实体路由器运行，ARM 包仅检查构建及静态内容 |
| Android | 4 个 APK 的版本、预览签名和 16 KiB 对齐，25 项 Java 测试、界面与桥接测试 | 桥接回环在 Windows 运行，未验证 Android 覆盖安装和真机 VPN |
| macOS | 构建套件中双架构命令行组件和增强内核 | 需在 Mac 上编译图形应用，未签名、公证或真机验收 |
| iOS、iPadOS、tvOS | Swift 语法、Foundation、Go 交叉编译、31 项桥接和 14 项嵌入式回环竞态测试 | 未完成 Apple SDK 完整构建、签名或真机 VPN 验收 |

## Smart 实测

在受控回环中，前两条前置线路能连接但出口握手返回 502 时，第三条线路接手，只有它收到一次业务数据。前六个节点超时、第七个可用时，约 5.33 秒检测到可用节点。手动固定会跳过首测。另验证了 TCP 迟到应答仍可交付、UDP 静默后的新包可换线。耗时仅反映这次实验。

[详细数据与跳过的测试](docs/验收-0.2.4.md) · [代理链示例及限制](docs/Smart-0.2.4.md)

## 如何复测

在解压后的源码根目录执行 `node check.cjs` 和 `node --test src/*.test.cjs`。进入 host 目录运行 `go test -count=1 -v ./...`。有可用 C 工具链时可另跑 `go test -race -count=1 -v .`。真实内核回环依赖 INFIN_TEST_EXTENDED 或 INFIN_TEST_CORE，请核对跳过记录。交叉平台测试还需对应 SDK 和虚拟机。

[查看 v0.2.2 的历史验收](https://github.com/allexxex/infin/blob/v0.2.2/ACCEPTANCE-zh-CN.md) · [查看 pre.3 的历史验收](https://github.com/allexxex/infin/blob/v0.1.0-pre.3/ACCEPTANCE-zh-CN.md)
