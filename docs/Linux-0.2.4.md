# infin 0.2.4 Linux 安装与使用

在 [v0.2.4 下载页](https://github.com/allexxex/infin/releases/tag/v0.2.4) 下载下表所列文件与 [校验清单](https://github.com/allexxex/infin/releases/download/v0.2.4/SHA256SUMS.txt)。所有附件位于同一发布页。

在终端运行 `uname -m`，根据结果选一行。桌面只需要一个压缩包。无桌面主机请同时取终端包和配套内核。不要直接覆盖旧版，先导出备份并保留原目录。

| 系统 | 桌面，含增强内核 | 终端，含命令行和控制台 | 配套增强内核 |
| --- | --- | --- | --- |
| x86_64 | [infin-desktop-linux-amd64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-amd64.tar.gz) | [infin-linux-amd64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-linux-amd64.tar.gz) | [infin-core-1.14.9-linux-amd64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-core-1.14.9-linux-amd64.tar.gz) |
| aarch64 | [infin-desktop-linux-arm64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-arm64.tar.gz) | [infin-linux-arm64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-linux-arm64.tar.gz) | [infin-core-1.14.9-linux-arm64.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-core-1.14.9-linux-arm64.tar.gz) |
| armv7l | [infin-desktop-linux-armv7.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-desktop-linux-armv7.tar.gz) | [infin-linux-armv7.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-linux-armv7.tar.gz) | [infin-core-1.14.9-linux-armv7.tar.gz](https://github.com/allexxex/infin/releases/download/v0.2.4/infin-core-1.14.9-linux-armv7.tar.gz) |

将下载的 `SHA256SUMS.txt` 与选中的压缩包放在同一处。用 `sha256sum -c --ignore-missing SHA256SUMS.txt` 检查每一个要用的压缩包均显示 OK。如系统工具不支持忽略缺失文件，可用 `sha256sum 压缩包名` 逐项比对。ARM 设备请把例子里的 `amd64` 换成对应架构。

## 桌面

需要 Python 3.8+、PyGObject、GTK 3、WebKitGTK 2.40+ 和相应的 GObject 内省绑定，支持 WebKit2 4.1 和 4.0。托盘可选。用当前桌面用户执行，勿用 root。

```sh
tar -xzf infin-desktop-linux-amd64.tar.gz
cd infin-desktop-linux-amd64
./infin --diagnose
./infin
```

点击「订阅管理」导入并确认节点，选择「代理节点」后启动。第一次试用建议先保留本机监听，关闭 TUN 和系统代理。再次运行 `./infin` 会唤起同一窗口。应用菜单入口、内核切换和故障恢复见桌面包内的 `README.md`。示例服务文件不会自动安装。

## 没有桌面的主机

```sh
mkdir infin-cli
tar -xzf infin-linux-amd64.tar.gz -C infin-cli
tar -xzf infin-core-1.14.9-linux-amd64.tar.gz -C infin-cli
cd infin-cli
./infin --version
./sing-box version
```

- 使用 Smart 时，从工作台导出 **infin 运行方案** 并安全传入本机。执行下面两条命令，第一条校验通过后再启动。按 Ctrl+C 停止，无需浏览器。
- 原生 sing-box JSON 使用 `./infin check --core ./sing-box --config ./config.json` 检查，再用 `./infin run --core ./sing-box --config ./config.json` 启动。所导出的原生 JSON 仅保留原生策略，不能用于复现完整 Smart 运行方案。

```sh
chmod 600 ./infin-runtime.json
./infin-console --core ./sing-box --profile ./infin-runtime.json --check-profile
./infin-console --core ./sing-box --profile ./infin-runtime.json
```

终端包内的 `README.md` 说明如何查看并临时固定单个 Smart 组、撤销选择及配置服务。控制台地址包含临时管理令牌，运行方案可能包含节点凭据，请妥善保管。请勿向其他设备转发管理端口。

## 切换与验证范围

桌面启动器和命令行程序都叫 `infin`，请分别放在各自目录。切换时先停止旧实例，避免端口冲突。旧版仍可原样保留。此处的增强内核按架构构建，文件名沿用上游版本号，升级时请以本次校验文件核对，避免混入旧版同名文件。

本版在 x86-64 隔离虚拟机通过 72 项测试，覆盖 TCP 重传恢复、UDP、切网中断测速及 Smart 代理链。另核对 CLI 与增强内核版本，通过 5 项启动器测试。未实测图形桌面和 ARM 设备。详见[验收记录](验收-0.2.4.md)。
