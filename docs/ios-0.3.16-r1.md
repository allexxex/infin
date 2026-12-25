# infin iOS / iPadOS 0.3.16 R1 预览版

> [!WARNING]
> **iOS 未上真机验证。** 尚未在 iPhone 或 iPad 实测安装、首次 VPN 授权、DNS 解析、流量转发和切网恢复。请先保留原始订阅和配置备份。

适用于 iOS / iPadOS 17 及以上的 ARM64 真机。本次是独立的 iOS 预发布，Windows 和 macOS 的稳定更新通道保持不变。

## 试用前请注意

- `infin-ios-0.3.16-r1-unsigned.ipa` 为未签名的 Release 构建，包含应用和 Packet Tunnel 扩展。无法直接安装，普通重签名也不一定具备 Network Extensions 权限。
- 推荐下载 `infin-apple-0.3.16-r1-source.zip`，按 [Mac 构建与签名教程](https://github.com/allexxex/infin/blob/ios-v0.3.16-r1/platforms/apple/README.md) 生成工程。用同一开发团队为 `Infin` 与 `InfinPacket` 配置独立的 App ID 和支持 Packet Tunnel 的描述文件，再用 Xcode 在设备上运行。
- `SHA256SUMS.txt` 可用于核对以上两个包和独立的 `README.md`。发布附件来自 [GitHub Actions 公开构建](https://github.com/allexxex/infin/actions/workflows/ios-preview.yml)。

## 这一版可以试什么

- Smart 支持输入允许和排除的地区码。IPv4 和 IPv6 分开验证，仅使用通过的地址族。策略文件支持固定链和 Smart 作为入口或出口，按完整链路判断。可在已连接的 Smart 详情查看结果并复检。
- 启用时通过候选路径访问 ipify 两个回显服务，地区在本地判断。受限策略仅放行通过验证的 TCP，不转发 UDP。详见[策略示例和限制](https://github.com/allexxex/infin/blob/ios-v0.3.16-r1/docs/0.3.16.md)。
- iPhone 和 iPad 使用原生概览，暮色富士背景随 VPN 状态切换。可查看上下行速率、累计流量和活跃连接数。读数暂缺时显示“—”。
- 支持订阅和本地文件导入、网页唤起后预览确认、Smart 选路、链式代理及节点测速。
- 配置使用设备钥匙串密钥加密。连接时优先复用已启用且匹配的系统 VPN 配置。

如需反馈，请附设备型号、系统版本、连接阶段和脱敏报错。请勿提交订阅链接、节点凭据、证书或私钥。
