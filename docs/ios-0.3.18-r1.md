> [!WARNING]
> **本次请先备份，再手动更新一次。** iOS、iPadOS 和 tvOS 0.3.18 R1 均为未签名预览，**未上真机验证**。请勿为解决签名冲突直接删除旧版。

适用于 iOS、iPadOS、tvOS 17 及以上。主界面新增「应用更新」，支持每日自动检查和手动查询 GitHub 上的 Apple 预览版。安装前仍需自行签名，系统 VPN 授权、真实流量和切网恢复尚需设备验证。

| 附件 | 用途 |
| --- | --- |
| `infin-ios-0.3.18-r1-unsigned.ipa` | iPhone 和 iPad ARM64，包含 Infin 和 InfinPacket |
| `infin-tvos-0.3.18-r1-unsigned.ipa` | Apple TV ARM64，包含 InfinTV 和 InfinTVPacket |
| `infin-apple-0.3.18-r1-source.zip` | 使用 Mac 和 Xcode 自行构建及签名 |
| `SHA256SUMS.txt` | 校验下载文件 |

请沿用原开发团队、应用 ID 和扩展 ID，配置允许 Packet Tunnel 的描述文件。推荐按 [Apple 构建与签名指南](https://github.com/allexxex/infin/blob/ios-v0.3.18-r1/platforms/apple/README.md) 从源码安装。其他平台见 [infin 0.3.18](https://github.com/allexxex/infin/releases/tag/v0.3.18)。
