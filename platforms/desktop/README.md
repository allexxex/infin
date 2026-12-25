# infin 桌面版

**Windows x64、macOS 13+ 和 Linux 已同步至 v0.3.18。** [应用更新与升级说明](../../docs/0.3.18.md)

| 平台 | 获取程序 | 操作指南 |
| --- | --- | --- |
| Windows 10 22H2 / Windows 11 x64 | [免安装版或 MSI](../../TUTORIAL-zh-CN.md#windows-x64) | [首次连接与策略示例](../../docs/Windows.md) |
| Linux 桌面 | [x64、ARM64、ARMv7](../../TUTORIAL-zh-CN.md#其他平台) | [图形桌面启动与排错](../../docs/Linux桌面使用.md) |
| Linux 无桌面 | [CLI、控制台与内核](../../TUTORIAL-zh-CN.md#其他平台) | [终端使用](../../cli/README.md) |
| macOS 13+ | [通用 ZIP](https://github.com/allexxex/infin/releases/download/v0.3.18/infin-0.3.18-macos-universal.zip) | [首次使用与 TUN 服务](macos/README.md) |

## Windows x64

- **首次连接**　在「订阅」添加并启用节点来源，回到「概览」打开「系统代理」或「TUN 模式」。两个开关互斥。TUN 服务可按需安装，首次安装需管理员授权，日常开关可用普通权限。严格路由仍需管理员权限。
- **策略与测速**　在「策略组」查看选路实况或测试线路。「策略配置」可以单独导入或新建多份策略文件。订阅只提供节点。详见[订阅和策略](../../docs/Windows.md#订阅和策略怎么分开管理)。
- **退出和升级**　关闭窗口后程序保留在托盘。需要退出时选择「停止并退出」。从 v0.3.5 及更早版本需先手动升级一次。v0.3.6 起可在「设置 → 应用更新」检查 Windows 客户端更新。[升级与备份](../../docs/0.3.18.md)

[公开构建与源码复现](../../BUILD-zh-CN.md) · [本版测试范围](../../ACCEPTANCE-zh-CN.md) · [旧版 Windows 操作说明](https://github.com/allexxex/infin/blob/v0.2.4/platforms/desktop/README.md)

## 共同功能 · v0.3.18

主导航依次为概览、策略组、订阅、连接和路由规则。两端共用策略文件、Smart 代理链、延迟与带宽测试、订阅编辑、DNS 和网页导入预览。旧版工作区继续使用原有的 WebKit 存储。升级前先导出加密备份，保留旧版目录。

浏览器链接的接入方式见[网页导入](../../docs/WebImport.md)。Linux 执行 `./infin --install-launcher` 会写入当前账户的应用菜单入口。macOS 应用构建后在 Info.plist 中声明链接类型。打开链接后需确认来源，再预览并确认导入。托盘或菜单栏的启动项仅监听本机端口。系统接管请从概览单独开启。

macOS 支持从菜单栏管理 TUN 服务并检查更新。Linux 提供桌面应用更新，不包含 Windows 的 TUN 服务和代理共享。切换系统代理和 TUN 需要桌面环境、内核和系统权限配合。

### 复测

在包含 v0.2.4 标签的源码仓库根目录执行 `node --test src/*.test.cjs platforms/desktop/linux/desktop.test.cjs platforms/desktop/macos/desktop.test.cjs`。安装 Playwright Core 并将 CHROMIUM 设为浏览器可执行文件路径后，可用 `node platforms/desktop/test-studio.cjs` 验证两端界面。支持通过 PLAYWRIGHT_CORE 指定本地模块位置。此脚本创建临时浏览器环境，使用 v0.2.4 的页面写入样例工作区，随后在同一环境加载本版，所有网络请求均由内存中的测试数据响应。

## macOS · v0.3.18

解压通用 ZIP，将 `infin.app` 移入「应用程序」。从 v0.3.14 起可在「∞ → 检查 infin 应用更新」下载并校验。更换应用后，如需 TUN，请在新版菜单中修复一次本机服务。另提供本地编译套件。详见 [macOS 说明](macos/README.md)。

## Linux 图形桌面 · v0.3.18

选择与机器匹配的桌面包，解压后进入目录执行 `./infin --diagnose` 和 `./infin`。支持 Python 3.8+、PyGObject、GTK 3 和 WebKitGTK 2.40+ 的 WebKit2 4.1 或 4.0 绑定。详见 [Linux 桌面使用](../../docs/Linux桌面使用.md)。

## 无界面 Linux · v0.3.18

只需要已有 sing-box 配置时选择独立的 infin CLI。运行 Smart、轮询、按序故障转移时使用同目录的 infin-console。先从「配置文件 → 导出运行方案」取得明文 JSON，用 `chmod 600 runtime.json` 限制权限，保管好节点凭据。

```sh
./infin-console --core ./sing-box --profile ./runtime.json --check-profile
./infin-console --core ./sing-box --profile ./runtime.json --port 18652
```

支持配置锁定的受管版本和手动指定的外部版本。首次使用受管内核可把 `--core ./sing-box` 换成 `--auto-update`，以后用 `--managed-core`。默认拒绝方案中设置的 TUN 和系统代理，确需此操作时分别添加 `--allow-tun` 和 `--allow-system-proxy`。更新会重启已有内核时，请先停用原实例。终端 Ctrl+C 退出。运行方案包含导出时的节点和策略，不含后台更新机场订阅的任务。

可选的 `infin-profile.service` 是 systemd 用户服务示例，要求已经安装受管内核、程序在 ~/.local/bin/infin-console、私有方案在 ~/.config/infin/runtime.json。需要时再复制到 ~/.config/systemd/user 并执行 `systemctl --user daemon-reload`、`systemctl --user enable --now infin-profile.service`。撤销方式为 `systemctl --user disable --now infin-profile.service`。不应与托盘同时占用相同端口。

在 Linux 本机终端调用 `GET /api/strategies` 查看选路，用 `POST /api/smart` 调整运行中的节点。见[本机令牌与调用示例](https://github.com/allexxex/infin/blob/v0.2.4/cli/README.md#在终端临时调整-smart)。

## v0.2.4 资料

[Smart 代理链与测速](../../docs/Smart-0.2.4.md) · [当时的测试范围](../../ACCEPTANCE-zh-CN.md#v024-历史记录) · [历史版桌面打包步骤](https://github.com/allexxex/infin/blob/v0.2.4/platforms/desktop/README.md#打包桌面版)
