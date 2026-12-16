# ∞ infin CLI 0.1.0

infin 是无图形界面的 Linux 命令行工具。它调用外部安装的 sing-box，支持读取状态、验证配置、前台运行及控制已有的专用 systemd 服务。终端版可独立使用，不依赖 infin 网页、浏览器或窗口管理器。

## 选择和解压

运行 `uname -m` 确认架构。

| 设备架构 | 安装包 |
| --- | --- |
| x86_64（常规 PC、工控机） | infin-linux-amd64.tar.gz |
| aarch64（64 位 ARM） | infin-linux-arm64.tar.gz |
| armv7l（32 位 ARMv7） | infin-linux-armv7.tar.gz |

在同一目录放置安装包和随附的校验文件，用对应架构的包名替换下列示例。解压到新目录，保留可执行权限。

```sh
sha256sum -c --ignore-missing infin-cli-SHA256SUMS.txt
mkdir infin-cli
tar -xzf infin-linux-amd64.tar.gz -C infin-cli
cd infin-cli
./infin --help
./infin version
./infin status
./infin status --json
```

## 准备核心，运行配置

安装与你的系统匹配的 [sing-box 官方核心](https://sing-box.sagernet.org/en/docs/installation/package-manager/)，准备本地 sing-box JSON 配置。infin 不包含内核、节点和订阅，不会自行下载安装、升级或启用系统服务。请只运行自己信任的二进制和配置。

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

源码目录包含 Go 标准库项目。Go 1.22 或更新版本，在 cli 目录执行 `go test ./...` 和 `go run ./cmd/release`。构建脚本在相邻的 bin 和 packages 目录生成三种静态 ELF、保留权限的压缩包和 SHA-256 校验文件。当前版本不含图形版模拟的 Smart、内核自动更新或远程管理功能。
