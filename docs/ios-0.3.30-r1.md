> [!WARNING]
> **安装前请先备份。** iOS、iPadOS 和 tvOS 0.3.30 R1 均为未签名预览，**未上真机验证**。请勿为解决签名冲突直接删除旧版。

适用于 iOS、iPadOS、tvOS 17 及以上。导入 Clash VMess 时，WS、gRPC、TCP 等传输的自动加密统一按 ARM64 版 Mihomo 选择 AES-128-GCM。原生 sing-box 的自动加密和手动指定的算法保持不变。旧订阅请刷新一次。支持提取常见 3X-UI / Xray JSON 中的独立节点，修复旧版 Clash WebSocket 参数丢失。

安装前仍需自行签名，系统 VPN 授权、真实流量和切网恢复尚需设备验证。

| 附件 | 用途 |
| --- | --- |
| `infin-ios-0.3.30-r1-unsigned.ipa` | iPhone 和 iPad ARM64，包含 Infin 和 InfinPacket |
| `infin-tvos-0.3.30-r1-unsigned.ipa` | Apple TV ARM64，包含 InfinTV 和 InfinTVPacket |
| `infin-apple-0.3.30-r1-source.zip` | 使用 Mac 和 Xcode 自行构建及签名 |
| `SHA256SUMS.txt` | 校验下载文件 |

请沿用原开发团队、应用 ID 和扩展 ID，配置允许 Packet Tunnel 的描述文件。推荐按 [Apple 构建与签名指南](https://github.com/allexxex/infin/blob/ios-v0.3.30-r1/platforms/apple/README.md) 从源码安装。其他平台见 [infin 0.3.30](https://github.com/allexxex/infin/releases/tag/v0.3.30)。
