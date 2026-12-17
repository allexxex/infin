# ∞ infin CLI · 0.2.4 本地试用

每个 Linux 终端包都包含两个程序。两者均可在没有桌面、浏览器或窗口管理器的机器上直接运行。请按配置类型选择一个程序，避免重复监听同一端口。

| 手上的文件 | 运行程序 | 支持的策略 |
| --- | --- | --- |
| 工作台导出的 infin 运行方案 | `./infin-console --core ./sing-box --profile ./infin-runtime.json` | Smart、按序故障转移、轮询及原生策略 |
| 原生 sing-box JSON | `./infin run --core ./sing-box --config ./config.json` | sing-box 原生策略。工作台导出的动态组在此格式下仅保留手动选择 |

## 选择和解压

运行 `uname -m` 确认架构。

| 设备架构 | 安装包 |
| --- | --- |
| x86_64（常规 PC、工控机） | infin-linux-amd64.tar.gz |
| aarch64（64 位 ARM） | infin-linux-arm64.tar.gz |
| armv7l（32 位 ARMv7） | infin-linux-armv7.tar.gz |

本地试用包另附同架构的增强内核，文件名为 `infin-core-1.14.9-linux-<架构>.tar.gz`。将终端包、内核包和随附的 `SHA256SUMS.txt` 放在一起。以下示例使用 amd64，ARM 机器请同时替换两个包名中的架构。先确认两项校验都通过，再解压到新目录。

有图形桌面时也可单独解压自带内核的 `infin-desktop-linux-<架构>.tar.gz`，按其中的说明启动。两个版本中的 `infin` 用途不同，请保留各自目录。

```sh
sha256sum -c --ignore-missing SHA256SUMS.txt
mkdir infin-cli
tar -xzf infin-linux-amd64.tar.gz -C infin-cli
tar -xzf infin-core-1.14.9-linux-amd64.tar.gz -C infin-cli
cd infin-cli
./infin --help
./infin --version
./sing-box version
./infin status --core ./sing-box --json
```

## 无桌面运行 Smart

1. 使用上一步解压的配套增强内核。执行 `./sing-box version` 应看到 `1.14.9` 及 `infin telemetry v1`。标准内核可运行兼容的原生配置，缺少部分增强能力。终端包不内置节点或订阅。
2. 在另一台设备的工作台添加节点，在「策略组」选择 Smart 并让流量使用该组。在「配置文件」导出 **infin 运行方案**，将文件安全复制到 Linux 主机。文件包含明文凭据，请勿上传至公共仓库。使用私有目录，限制文件权限。
3. 在终端校验并启动。首次试用请关闭方案中的系统代理和 TUN，使用仅监听本机的混合代理端口。

```sh
chmod 600 ./infin-runtime.json
./infin-console --core ./sing-box --profile ./infin-runtime.json --check-profile
# 校验通过后启动
./infin-console --core ./sing-box --profile ./infin-runtime.json
```

可选的 `--check-profile` 只做校验。运行时不用打开浏览器，程序会启动本机回环控制台并在前台持续执行 Smart。终端打印的地址含有管理令牌，请勿分享或写入公共日志。按 Ctrl+C 停止。默认不会授权方案创建 TUN 或修改系统代理。将需要测试的应用手动指向方案里的本机代理端口即可。

Smart 根据真实响应、故障及站点表现为新连接选路。节点权重示例为 `Premium:0.9;Backup:1.3`，按节点名正则的首条匹配计算，数值越小越优先。方案保留导出时的节点，更新订阅后需重新导出并替换方案。若已将核心安装到 PATH，可省略 `--core ./sing-box`。

可在导出前勾选「首次选路前等待测速」。它对应 Smart 组的 `evaluateBeforeUse`，与顶层 `probe` 定时复测开关相互独立。首轮最多等待 8 秒。若所有节点都无法通过测速（默认使用 gstatic），本次连接会失败，稍后新连接可重试。只有 IP 时，Smart 通过内置 ASN 表查找同网络的选路经验，查询无需联网。

在工作台导入 `Back = smart, Exit, underlying-proxy=Front` 时，`Front` 可以是一个代理节点或 Smart 组。导出运行方案后，`Back` 通过 `Exit (via Front)` 连接和测速。用下方命令调整组内成员时，按实际显示的派生名称操作。原来的 `Exit` 仍保留自己的连接设置。

## 在终端临时调整 Smart

保持 `infin-console --profile` 运行，在**这台主机**另开一个 Bash 终端。以下函数只请求本机回环地址，使用 curl 7.55 或更新版。使用控制台打印的端口，令牌只复制 `#token=` 后的 64 位值，按提示输入。不要把令牌写进命令行、脚本或服务文件。

```bash
infin_smart() (
  set +x
  read -r -p '控制台端口> ' port || exit 1
  [[ $port =~ ^[0-9]{1,5}$ ]] || exit 1
  read -r -s -p '本次会话令牌> ' token || exit 1
  printf '\n'
  [[ $token =~ ^[0-9a-f]{64}$ ]] || exit 1
  url="http://127.0.0.1:$port/api"
  if [[ $# == 0 ]]; then
    set -- "$url/strategies"
  else
    set -- "$url/smart" -H 'Content-Type: application/json' --data "$1"
  fi
  printf 'Authorization: Bearer %s\n' "$token" |
    curl -q --noproxy '*' -fsS --max-time 12 -H @- "$@"
)
```

先执行 `infin_smart` 查看分组、成员和最近选路。输出含访问站点和节点名，不要公开。需要调整时，把下方组名、节点名换成实际值，**只执行需要的一条**。如果节点名含双引号、反斜杠或单引号，请用 JSON 工具或本机工作台构造请求。

```bash
# 在 PROXY 组将 Premium 固定 15 分钟
infin_smart '{"group":"PROXY","action":"pin","node":"Premium","seconds":900}'
# 取消本组的全部固定和避开操作
infin_smart '{"group":"PROXY","action":"reset","node":"","seconds":0}'
```

`GET /api/strategies` 返回各组的 `initialCheck`、临时调整和最近最多 80 条选路记录。`POST /api/smart` 操作成功返回 `{"ok":true}`。除 `reset` 外均需指定组内节点。

| action | 对运行中的影响 |
|---|---|
| `pin` | 新连接只使用该节点，失败时也不自动换线 |
| `avoid` | 优先尝试其余成员，全部失败后仍可尝试该节点 |
| `unavoid` | 取消指定节点的避开标记 |
| `reset` | 清除本组的所有临时操作，保留已学习的表现 |
| `test` | 经指定节点测延迟并反馈给测速配置匹配的 Smart 组。测速未通过时返回 HTTP 502 |

`pin` 和 `avoid` 的 `seconds` 为 0 至 86400 的整数，0 表示直到停止或重启内核。其余操作使用 0。调整只影响新连接，接口不会改写运行方案。切勿把本机管理端口转发到局域网或公网。

## 运行原生 sing-box JSON

准备本地 sing-box JSON 配置。仅运行自己信任的二进制和配置，原生 `run` 会直接执行文件中的网络设置。

默认在 PATH 查找 `sing-box`，读取 `/etc/sing-box/config.json`。也可设置 `INFIN_CORE`、`INFIN_CONFIG` 环境变量，命令行参数优先。

```sh
export INFIN_CORE=/usr/local/bin/sing-box
export INFIN_CONFIG="$HOME/.config/sing-box/config.json"
./infin check
./infin check --json
./infin run
```

也可以一次性指定路径。

```sh
./infin check --core ./sing-box --config ./config.json
./infin run --core ./sing-box --config ./config.json
```

前台运行时 Linux 直接以 sing-box 替换当前进程，保留 PID 和信号。按 Ctrl+C 停止。检查和前台运行本身无需 root。TUN、系统路由或特权端口等配置可能要求额外权限。运行后内核会按配置处理网络，日志由内核自行输出，分享前请脱敏。

`status` 只调用内核版本命令、查看文件是否可读、读取可见进程的可执行文件信息和 systemd 服务状态。进程 PID 对应同一个核心二进制的所有可见实例，可能包含其他配置。服务状态与进程列表独立。没有 systemd 时服务可能显示 `unavailable`，OpenWrt 等设备仍可用 `check` 和 `run`。状态查询成功不代表进程或线路健康。

`check` 调用 [sing-box check](https://sing-box.sagernet.org/en/docs/configuration/)，不打印内核原始报错，以免显示配置中的敏感字段。检查失败时可在本地可信终端单独运行 `sing-box check -c /path/to/config.json`。验证超时为 30 秒。退出码 0 表示命令执行成功，1 表示失败，2 表示参数错误。前台运行采用 sing-box 自身退出码。

## 使用已有服务

仅对名为 `infin.service` 的 systemd 服务生效，避免停掉独立的 `sing-box.service`。服务启动路径和配置由该单元决定。如需创建专用服务，可将以下内容作为自己的 systemd 用户单元模板。根据安装位置调整路径，使用绝对路径，避免与已有进程重复监听。infin 不会代为创建该文件。

```ini
[Unit]
Description=infin sing-box

[Service]
Type=simple
ExecStart=%h/.local/bin/infin run --core /usr/local/bin/sing-box --config %h/.config/sing-box/config.json
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
```

创建用户单元 `~/.config/systemd/user/infin.service` 后运行 `systemctl --user daemon-reload`。以下各命令按需使用。已有系统级单元时去掉 `--user`，需要相应权限。

```sh
./infin start --user
./infin status --user
./infin restart --user
./infin stop --user
```

## 旧版迁移

1. 更新启动脚本和快捷命令，把 `vela` 换成 `infin`。将 `VELA_CORE`、`VELA_CONFIG` 分别改为 `INFIN_CORE`、`INFIN_CONFIG`，路径值可沿用。新程序仅读取新变量。运行 `./infin status --json` 核对路径，再用 `./infin check` 检查配置。
2. 如使用 systemd，将原 `vela.service` 的内容复制到同级新单元 `infin.service`，更新 `ExecStart`、环境变量以及相关自动化操作。使用前先确认新单元名未被占用。用户单元执行 `systemctl --user daemon-reload`，系统单元则去掉 `--user`。
3. 新程序不会启停旧服务。切换时请自行安排中断时间，手动停止旧单元，并在原先设置了开机启动的情况下取消旧单元的自启。确认端口释放后再启动新服务，按需启用自启。只用前台命令的用户可略过第 2、3 步。

## 从源码复现

控制台需要 Go 1.26 或更新版本，工作台需要 Node.js。在仓库根目录重建工作台，再编译控制台，最后执行 CLI 测试和打包。

```sh
node build.cjs
(cd host && go run ./cmd/build)
(cd cli && go test ./... && go run ./cmd/release)
```

脚本从 `bin/host-linux-<架构>/infin-console` 读取同架构控制台，核对两个程序的静态 ELF 和 Go 构建信息。三个终端压缩包与本地校验文件 `infin-cli-SHA256SUMS.txt` 输出到 `packages/`。增强内核和图形桌面包单独构建。GitHub 预览版请使用随版本发布的 `SHA256SUMS.txt`。
