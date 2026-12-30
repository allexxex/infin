# infin 本地控制台

可执行程序名为 `infin-console`。它在本机提供网页，按需调用已安装的 sing-box，通过仅在回环地址监听的控制通道读取连接、查询代理、测试延迟、选择节点和关闭连接。启动控制台本身不会自动开启代理。

> [Windows 客户端](../docs/Windows.md)已经内置控制器和增强内核。下文针对单独启动的控制台。`--auto-update` 只管理 sing-box 内核，Windows 客户端更新在「设置 → 应用更新」中操作。

## 第一次运行

1. 解压与系统架构相符的包。可使用下文的受管模式自动安装内核，或另行安装可信的 [sing-box 内核](https://sing-box.sagernet.org/)，需包含 `with_clash_api`。开发时验证了 Windows x86_64 版 1.14.9。
2. 打开终端，进入程序所在目录，用下方命令之一启动。请保持终端运行。
3. 在浏览器里准备好可信配置，先检查，再启动内核。首次测试建议关闭系统代理和 TUN，手动将需要代理的应用指向界面中的本机混合代理端口。
4. 用页面上的停止按钮关闭内核。在启动控制台的终端按 Ctrl+C 退出，控制台也会尝试停止它自己启动的内核。仅关闭浏览器标签不会停止内核。

### Windows PowerShell

如果 `sing-box.exe` 已在 PATH 中，直接执行

```powershell
.\infin-console.exe --open
```

也可以把 sing-box 放到同一目录并指定一个固定的控制台端口。

```powershell
.\infin-console.exe --core ".\sing-box.exe" --port 18652 --open
```

### macOS 和 Linux

```sh
chmod +x ./infin-console
./infin-console --core /usr/local/bin/sing-box --port 18652 --open
```

如果核心已在 PATH 中，省略 `--core`。没有图形桌面的 Linux 可用 `infin-console --profile` 运行 Smart。只需运行原生 sing-box 配置时可使用单独发布的 infin CLI。不要为了联网管理把本地控制台暴露给公网或局域网。

| 参数 | 行为 |
| --- | --- |
| `--core` | 指定受信任的本机 sing-box 可执行文件路径。默认在 PATH 中查找 `sing-box`。未找到时仍可打开控制台，但检查和启动不可用。 |
| `--port` | 控制台只监听 127.0.0.1，默认端口为 0，由操作系统选取空闲端口。如需浏览器下次访问同一来源的站点数据，建议使用同一浏览器用户、地址和固定端口。此端口应与混合代理端口不同。 |
| `--open` | 可选。尝试使用系统默认浏览器打开。如果浏览器没有打开，请使用终端打印的完整地址。 |
| `--help` | 列出可用选项。 |
| `--auto-update` | 此次启动时检查、下载并启用官方稳定版 1.14.x。首次安装需能访问 GitHub。 |
| `--managed-core` | 使用已经安装的受管内核，不查询版本。 |
| `--rollback-core` | 若存在前一受管版本，验证后与当前版本交换。 |
| `--subscription-doh` | 订阅域名被本机解析成模拟地址时，允许将域名交给 Cloudflare DNS over HTTPS。默认关闭。 |
| `--profile 文件` | 启动时载入由工作台导出的 infin 运行方案，支持 Smart、按序故障转移、轮询。只使用可信文件。 |
| `--check-profile` | 与 `--profile` 一起用，只检查运行方案后退出。 |
| `--allow-tun` | 显式允许启动参数指定的方案启用 TUN。 |
| `--allow-system-proxy` | 显式允许启动参数指定的方案更改系统代理。 |
| `--desktop` | 供托盘父进程使用，私有输入管道关闭时停止内核，控制台不打印浏览器地址。 |

## 无界面运行与策略

从「配置文件」导出运行方案并保护明文文件。Windows 使用 `.\infin-console.exe --core .\sing-box.exe --profile .\infin-runtime.json --check-profile`，Linux 和 macOS 使用 `./infin-console --core ./sing-box --profile ./infin-runtime.json --check-profile`。检查通过后去掉 `--check-profile` 即可启动。运行方案保存导出时的节点，不包含机场刷新任务。若只需要标准 sing-box JSON 请选择「导出配置」，其中动态组转为手动选择器。

Smart 根据实际连接的首次响应、近期失败和站点偏好选择节点。TCP 和 UDP 各自计分。在 `infin-runtime-v1` 文件的 `plans` 数组里，Smart 组可以通过可选字段 `"priority": "Premium:0.9;Backup:1.3"` 按节点名称调整评分。匹配第一条 RE2 规则的正数系数，默认 1，越小越优先。该字段由工作台导出，勿添加到原生 sing-box 出站配置。

- 可在 Smart 组中设置 `"evaluateBeforeUse": true`，默认关闭。首轮使用时通过成员访问 gstatic，同组并发请求共用一轮，最多等待 8 秒。全部测试失败时拒绝本轮连接，稍后有新请求再试。此选项独立于顶层 `probe`。
- 仅有 IP 的公网目标通过嵌入的 `asn.bin` 查询 ASN。相同自治系统的 IP 可以参考彼此的成功及多地址失败记录，同时保留按站点和协议的独立样本。域名按注册域名与内置服务映射归类，查表无需额外 DNS 或网络请求。
- UDP 按目标跟踪返回包。在发送后约 3 秒没有响应时释放该目标路径，后续新包可以重新选路，包括先正常响应、随后中断的情况。已发出的数据包不会重放。单向通信和极慢响应也可能触发这种判断。
- 只在 TCP 建连阶段并行尝试备用线路，最多两路同时建连，已发送的业务请求不会被重放。从收到首字节开始计时，TCP 连接累计转发满首个 1 MiB 后才产生下载样本。持续变慢时尝试其他成员，多条线路都慢时暂缓因此换线。
- 可测的上游 TCP 节点使用带随机认证的本机转接通道，只允许连接该节点预先配置的地址和端口。读取本机到代理服务器的 TCP 计数器增量，约每 10 秒和结束时采样。重传影响随时间衰减。域名节点支持无额外解析规则的本机 DNS，以及用 IP 指定服务器的简单 HTTPS 引导解析。缺少计数器、桌面 TUN、QUIC、定制拨号及带额外 DNS 路由或复杂 TLS 选项的域名解析会跳过重传计分，详见[采集范围与评分条件](https://github.com/allexxex/infin/blob/v0.2.4/功能对照.md#smart-如何选择节点)。
- 运行方案的顶层 `probe` 控制定时测延迟。开启后通过组内节点访问 gstatic，Smart 超过 12 个节点时分批抽测。手动下载测速另外通过选定的节点访问 Cloudflare，每次约 4 MiB。连接列表可能同时包含应用连接与内部转接。启动后按需查看「策略组 → 动态策略实况」。

### 临时控制和诊断

工作台「动态策略实况」使用本机接口 `GET /api/strategies`。每个组有独立的首测状态 `initialCheck`（`disabled`、`waiting`、`checking`、`ready`、`retry`）。`decisions` 返回最多 80 条记录，按时间从新到旧排列，含站点、协议、前后节点、原因与时间。记录只保存在内存。`pinnedUntil` 和 `avoidUntil` 中的有效期为 Unix 毫秒，临时操作的到期值为 0 表示至内核停止。

`POST /api/fetch` 收到模拟 DNS 答案且未授权时，返回 HTTP 422 和 `code: "fake_dns"`。用户同意后按原 URL 附带 `subscriptionDoh: true` 重试，仅原始 HTTPS 主机和端口遇到模拟地址才查询 Cloudflare。控制台保持全局开关不变。客户端可把授权与该订阅的 `subscriptionDohOrigin` 一起保存，编辑时可撤销。更换域名或端口会清除授权。

可选的 `subscriptionClient` 接受 `clash`（默认，省略或空字符串时也用此标识）、`infin` 或 `shadowrocket`。每次读取只用一个固定 User-Agent，保留原有 HTTPS、公网地址、重定向和大小检查。客户端将 `sub://` 解包为 HTTPS 地址，按实际响应自动识别格式。旧订阅未保存标识时按 `infin` 处理，规则和模块等非节点资源继续使用原标识。

`POST /api/smart/explain` 使用相同的本机鉴权。示例请求为 `{"group":"PROXY","host":"www.example.com","network":"tcp"}`。支持 `tcp`、`udp`，可附带当前 `pid` 防止进程更换。只接受主机名或 IP，国际化域名用 Punycode。返回当前 Smart 组内预选、站点键、原因、固定状态、初检状态和最多 64 条候选，`total` 是完整成员数，`uncertain` 表示可能探索接近最优的线路。`rescue.mode` 可为 `parallel`、`serial`、`pinned`、`single`、`explore` 或 `udp`。`next` 是条件成立时可尝试的下一节点，`delayMs` 是 TCP 并行建连的等待阈值，`alternatives` 是可探索的近优备选数。每个候选的 `protocolKnown` 表示该协议曾有成功样本，`tcpHint` 表示 UDP 排序此时参考了 TCP 延迟。`known` 沿用排序器含义，不能单独用于判断 UDP 可达。评分包含惩罚和偏好，不等于实测延迟。不会发请求或新增样本。规则是否会把流量送进此组需另行核对。

`POST /api/smart` 接收 `{"group":"PROXY","action":"pin","node":"Premium","seconds":900}`。固定时只用该节点，避开时将它放到最后尝试。仅影响后续新连接。用 `reset` 恢复自动，用 `test` 主动测延迟。手动延迟测试成功与失败均计入相关 Smart 组，主动取消除外。运行时完整下载设定的数据量后，手测速度才作为 TCP 评分的次要参考。下载失败不直接扣分。详见[本机授权和临时控制示例](https://github.com/allexxex/infin/blob/v0.2.4/cli/README.md#在终端临时调整-smart)。

远程规则集仅允许公网 HTTPS 的 JSON 和 SRS 资源，限制 16 MiB，不跟随重定向。启用 `--subscription-doh` 后，规则集域名也适用与订阅相同的模拟 DNS 处理方式。只有需要加载或刷新规则集时才会请求。

## 受管内核

若未安装内核，Windows 可用 `.\infin-console.exe --auto-update --port 18652 --open`，Linux 和 macOS 则用 `./infin-console --auto-update --port 18652 --open`。以后保留这个启动参数，每次启动控制台会自动检查一次。网页中的「检查更新」只读取版本信息。

仅检查 [SagerNet/sing-box 最新稳定发布](https://github.com/SagerNet/sing-box/releases/latest)，仅接受 1.14.x。使用 GitHub 发布资产的 SHA-256 摘要核对下载包，并核验程序版本与 Clash API 构建标签。摘要和压缩包都来自 GitHub，未提供独立签名验证。新版本存入当前用户配置目录下的 `infin/cores`，与外部安装隔离。已有受管版本且升级失败时，检查终端和「内核管理」确认实际使用的版本。没有可用受管版本时需先完成安装或用 `--core` 指定外部版本。

更换版本前先保存配置、停止代理并退出旧控制台。将 `--auto-update` 换为 `--rollback-core` 回退一次，接下来使用 `--managed-core` 保持该版本。请勿同时使用更新和回退，或同时指定受管参数与 `--core`。程序本身不会自动升级。

## 私密信息与权限

- 控制台每次启动生成随机令牌，地址以 `#token=…` 结尾。请勿将终端截图、完整地址、订阅、节点密钥或配置发给他人。不要把令牌当成长期书签。重启后使用新的地址。
- 对网页接口的请求需携带会话令牌。内核另有独立的随机控制端口和凭据。控制台只管理自己启动的子进程，不会停掉其他 sing-box 实例、系统服务或 Clash。
- 控制台运行时使用独立的临时配置目录。配置含明文节点凭据。在支持 POSIX 权限的系统上配置文件权限为 0600，Windows 使用当前用户临时目录的 ACL。正常停止时移除临时文件。进程崩溃或突然断电后可能留下 `infin-console-*` 临时目录，核对无活动实例后再清理。
- 日志仅在内存保留最近 120 条控制台状态事件，不回显订阅地址、请求体、内核原始诊断或令牌。活跃连接和策略组数据包含域名、地址、进程名等私密信息，请谨慎分享。若需详细检查错误，请在自己的终端对可信的配置使用 `sing-box check -c FILE`。
- 网页发起的订阅读取仅允许公网 HTTPS，最多跟随三次重定向，响应限 UTF-8 文本和 4 MiB，超时 15 秒。读取时不使用环境代理。订阅提供方会看到本机的网络出口地址。定时刷新由打开的控制台网页触发，关闭标签、系统休眠或浏览器限制后台计时可能延迟或暂停刷新。没有安装定时任务。
- 延迟测试通过所选节点请求 `https://www.gstatic.com/generate_204`，目标不可达也会导致测试失败，单次超时不能确定节点失效。
- 本机混合、HTTP 和 SOCKS 入站仅接受显式回环监听。TUN 与由内核设置系统代理的操作需要额外确认。TUN 可能需要管理员权限或网络管理能力，程序不会自动提权。系统代理和 TUN 可能影响其他应用，异常退出后请检查系统代理、DNS 和路由是否恢复。请勿在不了解影响时开启。
- 控制台只接收支持的原生配置子集，拒绝外部插件、非回环常规入站、外部文件路径及不受支持的顶层字段。运行时由控制台提供独立的日志与实验接口设置。切换配置先用实际内核执行检查，失败时不替换正在使用的配置。通过检查后会短暂中断连接。若新实例启动失败，控制台尝试用先前配置重新启动，无法恢复已经中断的连接。此操作不改写原始配置文件。

## 源码构建

[Windows x64 构建说明](../BUILD-zh-CN.md)包含免安装版、MSI 和 GitHub Actions 流程。下列命令用于构建独立控制台。

在项目根目录运行 `node build.cjs` 生成网页。随后进入 `host` 目录，使用 Go 1.26.12 编译。构建脚本将上级目录的 `infin.html` 复制到当前目录，静态嵌入各平台程序。构建也需要仓库内的 `host/asn.bin` 和 `host/country.bin`，无需每次构建重新下载数据。直接修改网页后需再次构建才能更新程序中的页面。

```sh
go run ./cmd/build
go test ./...
go vet ./...
go run ./cmd/package
```

构建结果在 `../bin/host-<系统>-<架构>/`，支持 Windows amd64、Linux amd64/arm64/armv7、macOS amd64/arm64。程序未做平台签名。设置 `INFIN_TEST_CORE` 为可信的 sing-box 可执行文件绝对路径，即可在 `go test -count=1 -v ./...` 中启用本地集成测试。该测试使用回环端口、两个直连出口及本地策略组，不设置系统代理或 TUN，不使用个人订阅。
