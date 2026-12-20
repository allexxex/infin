# infin 安装与使用

## Windows x64

v0.3.14 支持 Windows 10 22H2 和 Windows 11 x64，需要 WebView2 Runtime。

| 安装方式 | 操作 |
| --- | --- |
| [免安装 ZIP](https://github.com/allexxex/infin/releases/download/v0.3.14/infin-0.3.14-windows-x64-portable.zip) | 完整解压到新目录，双击 `infin.exe`，保留同目录的 `app` 和 `notices`。 |
| [安装版 MSI](https://github.com/allexxex/infin/releases/download/v0.3.14/infin-0.3.14-windows-x64.msi) | 运行 MSI，安装到当前用户，从开始菜单启动。 |

两个包均未签名，选择一个即可。在下载目录打开 PowerShell，运行与所选文件对应的命令，将结果与 [v0.3.14 校验清单](https://github.com/allexxex/infin/releases/download/v0.3.14/SHA256SUMS.txt)中同名文件的摘要逐位核对。

```powershell
Get-FileHash -Algorithm SHA256 .\infin-0.3.14-windows-x64-portable.zip
Get-FileHash -Algorithm SHA256 .\infin-0.3.14-windows-x64.msi
```

**第一次使用**　在「订阅」添加节点并启用订阅，回到「概览」点亮「系统代理」或「TUN 模式」。浏览网页后，在「连接」确认出口。要更换规则，进入「策略组 → 策略配置」。[查看完整步骤和示例](docs/Windows.md)

**已有旧版**　先导出加密备份。v0.3.5 及更早版本需手动升级一次。v0.3.6 起可用「设置 → 应用更新」，在同一 Windows 账户中保留配置和订阅。[更新与迁移](docs/Windows.md#更新与迁移)

## macOS 13+

下载 [通用版 ZIP](https://github.com/allexxex/infin/releases/download/v0.3.14/infin-0.3.14-macos-universal.zip)，对照 [校验清单](https://github.com/allexxex/infin/releases/download/v0.3.14/SHA256SUMS.txt) 核对 SHA-256，解压后把 `infin.app` 移入「应用程序」。应用使用临时签名，未经 Apple 公证。旧版需手动升级一次。新版支持从菜单栏「∞」检查更新、下载并校验。需要 TUN 时请安装或修复一次本机服务。详见 [Mac 使用指南](platforms/desktop/macos/README.md)。

## 其他平台

下表和后续操作对应 **v0.2.4**。Android、Linux、OpenWrt、iOS 和 tvOS继续使用该版的安装包或源码。旧版工作台的菜单和整份配置导入流程与新版 Windows 客户端不同。

[下载 v0.2.4](https://github.com/allexxex/infin/releases/tag/v0.2.4) · [v0.2.4 校验清单](https://github.com/allexxex/infin/releases/download/v0.2.4/SHA256SUMS.txt) · [v0.2.4 验收记录](https://github.com/allexxex/infin/blob/v0.2.4/ACCEPTANCE-zh-CN.md)

| 系统 | 下载和启动 |
| --- | --- |
| Android 10+ | [通用 APK](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-android-universal-preview.apk) · [ARM64](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-android-arm64-v8a-preview.apk) · [ARMv7](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-android-armeabi-v7a-preview.apk) · [x86_64](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-android-x86_64-preview.apk)。只装一个，使用本地预览签名，系统显示 0.2.4-local。电视需有 WebView。首次启用 VPN 需系统授权。[手机、平板和电视指南](https://github.com/allexxex/infin/blob/v0.2.4/platforms/android/README.md) |
| Linux 桌面 | [x64](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-amd64.tar.gz) · [ARM64](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-arm64.tar.gz) · [ARMv7](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-armv7.tar.gz)。解压后进入目录，先运行 `./infin --diagnose`，再运行 `./infin`。[Linux 桌面使用](docs/Linux桌面使用.md) |
| Linux 无桌面 | 按 `uname -m` 选择 [终端包及同架构内核](https://github.com/allexxex/infin/blob/v0.2.4/docs/Linux-0.2.4.md)，两者解压到同一目录。动态策略请导出运行方案，执行下文的检查命令 |
| OpenWrt 24.10 | 安装 [0.2.4-1 IPK](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-router_0.2.4-1_all.ipk)。涉及 Smart 时，另装 [本版策略程序及匹配的 Linux 增强内核](https://github.com/allexxex/infin/blob/v0.2.4/docs/OpenWrt-0.2.4.md)。先用 `infin-router check` 检查导入结果 |
| iPhone、iPad、Apple TV | 解压[工程源码](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-apple-0.2.4-source.zip)，按照[Apple 指南](https://github.com/allexxex/infin/blob/v0.2.4/platforms/apple/README.md)生成工程，在 Xcode 中配置团队、标识符和网络扩展签名。没有可直接安装的 IPA |

下载后将本版校验清单和所选文件放在一起。Windows 可用 `Get-FileHash -Algorithm SHA256 .\文件名`，Linux 可用 `sha256sum -c --ignore-missing SHA256SUMS.txt`，macOS 可用 `shasum -a 256 文件名` 核对。

## 第一次连接

以下步骤适用于 v0.2.4 的图形工作台。无桌面设备请按上表进入对应指南。

1. 升级前请从「安全与备份」导出加密备份。保持原版目录，避免两个版本同时占用端口。
2. 打开应用，进入「订阅管理 → 导入」，粘贴订阅地址、节点链接或选择本地文件。点「解析并预览」，核对节点再确认。只导节点时，来源附带的路由和脚本不会自动接管本机。
3. 到「代理节点」点「测延迟」，可在主代理停止时测试。下载和上传测试会使用套餐流量。正常返回延迟仅代表该节点能到达测试目标。
4. 在「策略组」添加 Smart 组或选用已有组，选择要参与的节点。确认路由规则或默认策略确实指向这个组。
5. 在「概览」启动，先让一个测试应用使用本机 HTTP 或 SOCKS 代理，默认地址为 `127.0.0.1:2080`。在「连接」确认实际出口。需要接管更多流量时再按平台配置系统代理、VPN 或 TUN。

## 导入 Smart 代理链

下载 [Smart-chain.conf](https://github.com/allexxex/infin/releases/download/v0.2.4/Smart-chain.conf)，将示例中的回环地址与端口改为自己的节点。在「订阅管理 → 导入」选择「导入整份配置」，检查 Front、Back、Choose 和 FINAL。测速地址与超时需单独确认，未勾选时保留原设置。启用规则模式后，访问 `example.org` 时先经 Front 选出的前置，再经 Exit 出站。请启动后测试 Back 组，单测 Exit 只能验证出口本身。

## 同一份配置写多组 Smart

在「配置文件 → 从配置添加」粘贴下例。请先将 `hy2` 和 `vmess` 替换为订阅中完整的节点名。预览中核对是否保留原规则，确认后会按所选范围更新分流表。只想增加组时去掉整个 `[Rule]` 段。

```ini
[Proxy Group]
AI-Fixed = select, hy2, vmess
Smart = smart, hy2, vmess
Video = smart, vmess, hy2

[Rule]
DOMAIN-SUFFIX,openai.com,AI-Fixed
DOMAIN-SUFFIX,chatgpt.com,AI-Fixed
DOMAIN-SUFFIX,youtube.com,Video
DOMAIN-SUFFIX,googlevideo.com,Video
FINAL,Smart
```

- **查看实际出口**　在策略组展开全部成员，查看最近常用节点、选路记录和推演。连接页显示真实连接。网站依赖多个域名时，请把要求相同出口的域名分在一起。
- **手动临时调整**　固定节点后仅选该成员。避开只影响当前组，其他候选全部不可用时仍可用它。恢复自动后，新连接继续由策略组判断。
- **排查首测失败**　开启 `evaluate-before-use` 后，首次自动选路最多等 8 秒。请核对组测速地址与超时，再手测该组。临时固定会跳过首测，失败时也不会自动换线。使用 `include-all-proxies` 时检查是否包含其他已启用来源。
- **控制后台检测**　启用组定时检测后，启动预热，每五分钟一轮。超过 12 个成员时自动分批，手测覆盖整组。组定时检测、首次等待和全局检测可分别设置。
- **保护隐私**　导出的运行方案含明文节点凭据。仅在自己的设备间传输，勿放在公开仓库或 Issue 中。

详见 [Smart 代理链与测速设置](https://github.com/allexxex/infin/blob/v0.2.4/docs/Smart-0.2.4.md) 和 [本版弱网实测与限制](https://github.com/allexxex/infin/blob/v0.2.4/docs/验收-0.2.4.md)。

## 无桌面 Linux

在同一目录准备 CLI、控制台、增强内核和可信的运行方案，再运行以下命令。普通 sing-box JSON 只保留手动选择器，需要动态组时应选「导出运行方案」。

```sh
chmod 600 ./infin-runtime.json
./infin-console --core ./sing-box --profile ./infin-runtime.json --check-profile
./infin-console --core ./sing-box --profile ./infin-runtime.json
```

可另开本机终端，按 [CLI 指南](https://github.com/allexxex/infin/blob/v0.2.4/cli/README.md)查询策略状态。

## 跨网访问和 HTTPS 调试

在「网络设置 → 设备与网关」先配对并限制设备权限，再到「跨网互联」连接自托管公网中继。按服务器系统与架构下载一个 `infin-relay-*` 附件。按[配对步骤](https://github.com/allexxex/infin/blob/v0.2.4/docs/跨网互联.md)生成 WireGuard 配置副本。二维码含私钥，请只展示给自己的设备。

在「网络设置 → HTTPS 调试」只填写你拥有或获授权的域名。勾选授权并开启临时调试，点击「验证连接」测试。结束后停止调试，清除测试客户端的临时设置。详见 [HTTPS 调试的适用范围](https://github.com/allexxex/infin/blob/v0.2.4/docs/HTTPS调试.md)。

[历史版 pre.3 的使用教程](https://github.com/allexxex/infin/blob/v0.1.0-pre.3/TUTORIAL-zh-CN.md)
