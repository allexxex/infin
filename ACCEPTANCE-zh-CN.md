# infin 验收记录

## v0.3.30 · 订阅兼容与多平台发布

[更新日志](docs/0.3.30.md) · [客户端构建](https://github.com/allexxex/infin/actions/runs/52885395631) · [Apple 预览构建](https://github.com/allexxex/infin/actions/runs/52889398956) · [Server 构建](https://github.com/allexxex/infin/actions/runs/52883791679)

- 逐项核对 GitHub 发布附件的 SHA-256 与清单。含清单在内，客户端 24 个附件，Apple 预览 5 个，Linux Server 7 个。
- 使用离线样例验证 Clash VMess 的 TCP、gRPC、WS 等传输，检查不同架构的自动加密、显式算法和原生 sing-box 设置。使用本机测试内核校验 36 个转换后的配置。
- Android 三个架构的增强内核经独立重建，与 Actions 产物的摘要一致。检查四种 APK 的原生库、DEX、资源、签名和 16 KiB 对齐。
- Apple 预览为未签名构建。iPhone、iPad 和 Apple TV 上的 VPN 授权、真实流量和切网恢复尚未真机验证。

## v0.3.18 · 应用更新与手动迁移

[正式版](https://github.com/allexxex/infin/releases/tag/v0.3.18) · [主构建](https://github.com/allexxex/infin/actions/runs/51810193200) · [Apple 预览构建](https://github.com/allexxex/infin/actions/runs/51808949443) · [升级步骤](docs/0.3.18.md)

- 发布包与 GitHub 附件摘要逐项核对。主发布包含 23 个文件和校验清单，Apple 预览包含两个未签名的 IPA、源码、说明和独立校验清单。
- Windows 用 Release 的 MSI 和免安装 ZIP 运行更新测试。macOS 通用包及 Linux 三种架构由 Actions 构建，未在用户系统上执行自动替换或真实 TUN。
- Android 的四个 APK 核对了包名、版本代码 318、固定证书、内核与资源。隔离 WebView 测试使用本地替身，未在手机上安装或授权真实 VPN。
- OpenWrt 在断网虚拟机中使用本版 IPK 和 amd64 策略程序，模拟更新源，验证升级、错误摘要拒绝和配置保留。真实设备仍需核对存储空间和网络环境。
- iOS、iPadOS 和 tvOS 预览版验证了设备目标和 Packet Tunnel 扩展，没有发行签名，未上真机验证。

## Android v0.3.17 · 固定签名

[发布页](https://github.com/allexxex/infin/releases/tag/android-v0.3.17) · [公开构建](https://github.com/allexxex/infin/actions/runs/51784723751) · [迁移步骤](docs/android-0.3.17.md)

- ARM64、ARMv7、x86_64 和通用 APK 的版本代码均为 317。四个发布文件通过 SHA-256、APK v3 签名、固定证书、内核摘要及 16 KiB 对齐检查。
- 从 v0.3.16 公开 APK 和 v0.3.17 发布包提取工作区页面，在隔离的 Chromium 会话中导出并恢复模拟数据。错误密码被拒绝，重新开启加密保存并重载解锁后，两个测试节点和两个 Smart 组都能读取。
- 文件选择器和 Android 原生接口使用模拟实现。没有在真机上卸载、迁移、覆盖安装或连接 VPN。

## v0.3.16 · Smart 与代理链出口筛选

[正式版](https://github.com/allexxex/infin/releases/tag/v0.3.16) · [多平台公开构建](https://github.com/allexxex/infin/actions/runs/51726554432) · [iOS 预览构建](https://github.com/allexxex/infin/actions/runs/51726559492) · [策略示例](docs/0.3.16.md)

| 验收项 | 结果与边界 |
| --- | --- |
| 实测出口 | 本机回环与模拟响应覆盖独立 IPv4、独立 IPv6、双栈、双失败、允许和排除冲突、固定多跳、Smart 首尾跳、切网、过期、复检及 UDP 拒绝。出口用例通过 Go 竞态检测。 |
| Windows | Actions 的 255 项前端测试、Go 测试、模拟 TUN、ZIP / MSI 检查通过。隔离页面重复切换、后台刷新、节点名点击、主题与策略复检通过。 |
| 发布与应用更新 | 按 GitHub 资产摘要逐项核对了正式版清单中的 23 个文件。使用 v0.3.14 更新代码从公开接口实际下载并校验 Windows ZIP、MSI 与 Mac 通用 ZIP。临时目录验证免安装版替换、回滚和保留模拟配置。MSI 只读检查通过。 |
| macOS 与 Linux | macOS 通用应用通过两种架构和临时签名校验。Ubuntu 上的 6 项启动器测试及三个架构的 Linux 包检查通过。在隔离浏览器中，两平台的模拟界面均重载 v0.2.4 加密工作区，并通过网页导入、主题和状态切换。 |
| Android | Actions 编译三种架构和通用预览包，检查 APK v3 签名、16 KiB 对齐、DEX、原生库及资源一致性。物理网络与 VPN 归属的 30 项检查通过。隔离页面验证自动解锁、旧配置提示、导入及连接状态。临时密钥仅用于本次构建。 |
| OpenWrt | 24.10.5 x86-64 无外网 QEMU 客户机通过合法出口组和固定链导入、拒绝未知地区码、Smart、切网、权限、回滚与移除检查。ARM64 与 ARMv7 仅构建验包。 |
| iOS / iPadOS | 0.3.16 R1 预览版已编译未签名应用和 Packet Tunnel 扩展。离线导入和桥接测试覆盖 Smart 入口、Smart 出口、固定链与地区条件。预览工作流没有提供外部测试内核，依赖该内核的实际路由与回环测试跳过。**未上真机验证**，请自行签名。tvOS 仅同步源码。 |

以上结果不代表各平台的真实 VPN、TUN、解析和公网出口均已实测。未在用户设备上切换网络模式或替换用户数据。

## Windows x64 和 macOS 通用版 v0.3.14

[公开构建](https://github.com/allexxex/infin/actions/runs/50612136836) 分别在 Windows 和 macOS 执行。Windows 检查内核、服务、客户端和两个安装格式。macOS 运行 Swift 测试和类型检查，核对本机控制台握手、回环通信、解压后的签名及双架构，未安装服务。两端同时检查更新元数据和清单，草稿只在构建与摘要校验通过后创建。

发布后已通过公开 GitHub Releases 接口复测。Windows v0.3.13 的更新代码正确选择并校验 ZIP 和 MSI，隔离测试通过免安装目录替换、回滚与 MSI 只读检查。Mac 版的更新代码在 Windows 测试环境中选中并校验通用 ZIP，未在 Mac 上实际操作菜单下载。六个附件的 SHA-256 均与构建日志一致。

Mac R7 试用反馈确认保留系统 DNS 时 TUN 已恢复流量。CI 不接管真实网络，也不覆盖系统安装器授权、应用替换、在线升级重启或多台设备的实际网络。

## Windows x64 v0.3.13

[GitHub Actions 构建与测试](https://github.com/allexxex/infin/actions/runs/50501556192) · [对应源码](https://github.com/allexxex/infin/tree/v0.3.13) · [发布文件](https://github.com/allexxex/infin/releases/tag/v0.3.13) · [网页导入教程](docs/WebImport.md)

| 范围 | 已验证 | 边界 |
| --- | --- | --- |
| 公开构建 | Actions 编译 Windows 客户端、增强内核和 TUN 服务。251 项前端测试通过，控制器和服务通过 Go 测试，控制器通过 Go vet。 | 未接管用户的系统路由。 |
| 网页唤起 | 在独立测试注册表项核对关联、打开命令和移除。用隔离的 WebView2 测试链接冷启动及转交给运行中的窗口，确认预览前不下载，取消不保存。 | 测试从应用收到链接开始，未修改日常浏览器的协议关联或测试其确认框。 |
| 完整配置 | 两份教程示例和静态 HTML 链接通过客户端解析。核对节点、代理链、路由规则与 DNS 一次写入，保留已有订阅，支持不导入 DNS 并重新加载。 | 使用示例数据，WebView2 测试模拟网络和存储接口。 |
| 背景和选路 | 模拟内核运行、切页及停止，核对概览背景随状态变化。用本地测试代理验证 Smart 链路。 | 未测试所有公网协议组合。 |
| 发布与升级 | 附件的 SHA-256 与构建日志及清单一致。用发布 ZIP 测试解压和更新，只读核对 MSI。用客户端检查 v0.3.10 可识别两种更新包及其摘要，v0.3.13 不重复提示。 | 未覆盖安装。Windows 文件未签名。 |

## Windows x64 v0.3.10

[GitHub Actions 构建与测试](https://github.com/allexxex/infin/actions/runs/50464595530) · [对应源码](https://github.com/allexxex/infin/tree/v0.3.10) · [发布文件](https://github.com/allexxex/infin/releases/tag/v0.3.10) · [策略文件指南](docs/Policy.md)

| 范围 | 已验证 | 边界 |
| --- | --- | --- |
| 公开构建 | Actions 编译 Windows 客户端、增强内核和 TUN 服务。242 项前端测试通过，控制器和服务通过 Go 测试，控制器通过 Go vet。 | 未接管用户的系统路由。 |
| 链式代理 | 在隔离的 Windows WebView 中新建并重排三跳链路，检查重复节点拦截以及规则和全局出口设置。用真实内核通过三台本机 HTTP 代理访问测试站点，确认顺序。关闭中转后请求失败，没有直连目标。 | 界面测试模拟了宿主接口。回环测试未覆盖所有公网协议组合。 |
| 策略文件 | 用客户端解析器检查入门文件、指南四个代码块和表格中的五个组定义。验证正则候选、链路顺序、重新加载和策略切换。 | 使用合成节点名。读者需按实际订阅修改示例中的固定名称。 |
| 发布与升级 | 发布附件的 SHA-256 与构建日志及清单一致。使用实际 ZIP 测试解压、替换和回滚，只读检查 MSI 标识与版本。上线后核对 v0.3.9 能识别两种更新包，v0.3.10 不会重复提示。 | 未在用户设备上覆盖安装。Windows 文件未签名。 |

## Windows x64 v0.3.9

[GitHub Actions 构建与测试](https://github.com/allexxex/infin/actions/runs/50461608571) · [对应源码](https://github.com/allexxex/infin/tree/v0.3.9) · [发布文件](https://github.com/allexxex/infin/releases/tag/v0.3.9) · [复测命令](BUILD-zh-CN.md)

| 范围 | 已验证 | 边界 |
| --- | --- | --- |
| 公开构建 | Actions 编译 Windows 客户端、控制器、增强内核和 TUN 服务。238 项前端测试通过，控制器和服务通过 Go 测试，控制器通过 Go vet。 | 测试环境未接管宿主机的系统路由。 |
| TUN | 模拟网卡完成 TCP 握手、收发数据和 UDP 回环。覆盖单栈及双栈、IPv6 组播、网页域名交给节点解析、QUIC 回包地址还原及直连保留原地址。 | 域名还原依赖可识别的网页主机名。无法识别时保留原目标。 |
| 配置兼容 | 旧版配置缺少新增字段时仍能读取订阅、节点与规则。校验失败时暂停写入，手动重读成功后恢复。 | 使用隔离存档复测，不覆盖现有配置。 |
| 发布和升级 | Actions 使用实际 ZIP 测试解压、替换和回滚，只读检查 MSI 标识及版本。发布附件的 SHA-256 与构建日志、校验清单一致。上线后用客户端检查逻辑确认 v0.3.6 能识别 ZIP 和 MSI 更新，v0.3.9 不会重复提示。 | 未执行 MSI 覆盖安装。Windows 文件未签名。 |

## Windows x64 v0.3.6

[GitHub Actions 构建与测试](https://github.com/allexxex/infin/actions/runs/50361149830) · [对应源码](https://github.com/allexxex/infin/tree/v0.3.6) · [发布文件](https://github.com/allexxex/infin/releases/tag/v0.3.6) · [复测命令](BUILD-zh-CN.md)

| 范围 | 已验证 | 边界 |
| --- | --- | --- |
| 公开构建 | Windows 环境编译增强内核、客户端和 TUN 服务，235 项前端测试通过。控制器与 TUN 服务通过 Go 测试，控制器通过 Go vet。 | 测试使用隔离配置，未接管用户网络。 |
| 发布包 | 用实际 ZIP 测试解包、文件替换和回滚，只读检查 MSI 的产品标识和版本。发布文件摘要与构建记录一致。 | 未执行 MSI 覆盖安装、提权安装服务或真实 TUN 接管。程序未签名。 |
| 客户端更新 | 在隔离 WebView 中验证检查开关、取消下载、离开页面及重启确认。用测试启动器模拟旧版交接，更新后由 v0.3.6 控制器读回相同的测试订阅、策略、DNS 和端口。 | 使用模拟更新响应和测试数据。v0.3.5 正式发布包没有客户端更新入口，首次升级仍需手动操作。 |
| 线上检查与选路 | 发布后用客户端检查逻辑核对 GitHub 上的 ZIP、MSI 版本与校验清单。增强内核通过本机 HTTP 回环测试，验证按节点名正则选择候选。 | 未在真实用户账户中在线覆盖安装。回环测试不能代表公网线路质量。 |

## v0.2.4 历史记录

以下是 v0.2.4 当时的跨平台测试范围。

2026-12-17 · [发布页](https://github.com/allexxex/infin/releases/tag/v0.2.4) · [源码](https://github.com/allexxex/infin/tree/v0.2.4) · [安装教程](https://github.com/allexxex/infin/blob/v0.2.4/TUTORIAL-zh-CN.md) · [Smart 与各平台实测数据](https://github.com/allexxex/infin/blob/v0.2.4/docs/验收-0.2.4.md)

### 验证范围

测试使用回环服务、合成网络和隔离虚拟机。下表区分了实际运行、构建检查和未覆盖的场景。专项回归与综合测试可能重叠。

| 平台 | 已验证 | 未覆盖 |
| --- | --- | --- |
| Windows x64 | 免安装版控制台导入、保存与策略组操作。解出的 MSI、ZIP 和免安装目录共 20 个文件逐一相同 | 未执行 MSI 安装，未修改系统代理、TUN 或证书信任 |
| Linux | x86-64 虚拟机通过 72 项测试，含切网、重传恢复、UDP 与 Smart 代理链。另通过 5 项启动器测试 | 未在图形桌面或 ARM 设备运行 |
| OpenWrt | 24.10.5 x86-64 虚拟机通过 41 个检查点和 15 项回归，另有 3 项 LuCI 离线检查 | 未在实体路由器运行，ARM 包仅检查构建及静态内容 |
| Android | 4 个 APK 的版本、预览签名和 16 KiB 对齐，25 项 Java 测试、界面与桥接测试 | 桥接回环在 Windows 运行，未验证 Android 覆盖安装和真机 VPN |
| macOS | 构建套件中双架构命令行组件和增强内核 | 需在 Mac 上编译图形应用，未签名、公证或真机验收 |
| iOS、iPadOS、tvOS | Swift 语法、Foundation、Go 交叉编译、31 项桥接和 14 项嵌入式回环竞态测试 | 未完成 Apple SDK 完整构建、签名或真机 VPN 验收 |

### Smart 实测

在受控回环中，前两条前置线路能连接但出口握手返回 502 时，第三条线路接手，只有它收到一次业务数据。前六个节点超时、第七个可用时，约 5.33 秒检测到可用节点。手动固定会跳过首测。另验证了 TCP 迟到应答仍可交付、UDP 静默后的新包可换线。耗时仅反映这次实验。

[详细数据与跳过的测试](docs/验收-0.2.4.md) · [代理链示例及限制](docs/Smart-0.2.4.md)

### 如何复测

在解压后的源码根目录执行 `node check.cjs` 和 `node --test src/*.test.cjs`。进入 host 目录运行 `go test -count=1 -v ./...`。有可用 C 工具链时可另跑 `go test -race -count=1 -v .`。真实内核回环依赖 INFIN_TEST_EXTENDED 或 INFIN_TEST_CORE，请核对跳过记录。交叉平台测试还需对应 SDK 和虚拟机。

[查看 v0.2.2 的历史验收](https://github.com/allexxex/infin/blob/v0.2.2/ACCEPTANCE-zh-CN.md) · [查看 pre.3 的历史验收](https://github.com/allexxex/infin/blob/v0.1.0-pre.3/ACCEPTANCE-zh-CN.md)
