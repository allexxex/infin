# infin 桌面版

Windows x64 请解压后双击 infin.exe。首次未安装内核时，在托盘菜单选择「安装或更新受管内核」，或把可信的 sing-box.exe 与程序放在一起。工作台在默认浏览器打开，双击托盘图标可重新打开。右键可以停止代理、回退版本，或选择下次登录时启动托盘。不会自动把系统流量切换到代理。若 DNS 返回模拟地址，可在了解域名会发给 Cloudflare 后选择相应选项，再退出重开。

使用固定的 18652 管理端口。同一用户只运行一个托盘。浏览器打开但未连接时，请从托盘重新打开网页。运行方案、密码及订阅信息请妥善保管。关闭标签不等同于停止程序。请使用托盘的「停止并退出」正常关闭。

## 设置 Smart

在工作台导入节点，在「策略组」选择 Smart 后保存并启动。按需填写权重，例如 `Premium:0.9;Backup:1.3`。从左到右匹配节点名，第一条命中生效，正数系数越小越优先。开启定时测延迟后，Smart 每轮通过最多 12 个节点访问 gstatic。查看「动态策略实况」了解当前评分和样本。

- 「首次选路前等待测速」独立于定时测试，默认关闭。开启后首次连接至多等待 8 秒，若没有节点通过 gstatic 测试，本次连接会失败，稍后新连接可重试。
- 「代理节点 → 测延迟」会把成功和失败反馈给 Smart，主动取消除外。完整的 4 MiB 下载测速结果只作辅助参考。
- 「动态策略实况 → 调整」可临时固定或避开某节点。固定后只用该节点，避开时会最后尝试。点「恢复自动」清除本组临时操作，已有连接不受影响。
- 「选路记录」显示最近 80 条站点、协议、节点和选路原因。只有 IP 时会查本地 ASN 表，参考同一自治系统的记录。选路记录和临时操作随内核重启清空。

UDP 发送后约 3 秒无响应时，后续新包可重新选路，旧包不会重复发送。TCP 建连变慢时可提前尝试备用线路。Smart 从收到首字节起记录首个 1 MiB 的传输用时。下载反复变慢会让后续连接尝试其他线路，多线均慢时暂停按此原因换线。只有能读取上游 TCP 样本时才计入重传惩罚。域名节点可使用简单的本地或 HTTPS 引导解析。桌面 TUN、QUIC 和复杂 DNS 路由等情况会跳过这项统计。详见[Smart 使用教程](https://github.com/allexxex/infin/blob/v0.1.0-pre.3/TUTORIAL-zh-CN.md)。


## macOS

发行目录包含对应硬件的控制台、macOS 13 及以上版本的菜单栏应用 `infin.app` 和源码。终端执行 `./infin-console --auto-update --port 18652 --open` 可直接用浏览器管理。双击 `infin.app` 可使用原生菜单。Intel 及 Apple 芯片版本均在 macOS 构建并校验临时签名，未做 Apple 公证。桌面交互待实机验收，系统登录项可能需要单独批准。也可在装有 Xcode 命令行工具的 Mac 上执行 `bash build.sh`，在本机重新生成应用。

## Linux 图形桌面

控制台可直接运行。选择托盘入口时，需要 Python 3、PyGObject、GTK 3 和 AyatanaAppIndicator3 或 AppIndicator3。安装好对应的发行版依赖后用 `python3 infin-tray.py` 打开。若桌面环境没有托盘支持，使用控制台命令打开浏览器。请放在用户长期使用的目录后再选择登录启动。

## 无界面 Linux

只需要已有 sing-box 配置时选择独立的 infin CLI。运行 Smart、轮询、按序故障转移时使用同目录的 infin-console。先从「配置文件 → 导出运行方案」取得明文 JSON，用 `chmod 600 runtime.json` 限制权限，保管好节点凭据。

```sh
./infin-console --core ./sing-box --profile ./runtime.json --check-profile
./infin-console --core ./sing-box --profile ./runtime.json --port 18652
```

支持配置锁定的受管版本和手动指定的外部版本。首次使用受管内核可把 `--core ./sing-box` 换成 `--auto-update`，以后用 `--managed-core`。默认拒绝方案中设置的 TUN 和系统代理，确需此操作时分别添加 `--allow-tun` 和 `--allow-system-proxy`。更新会重启已有内核时，请先停用原实例。终端 Ctrl+C 退出。运行方案包含导出时的节点和策略，不含后台更新机场订阅的任务。

可选的 `infin-profile.service` 是 systemd 用户服务示例，要求已经安装受管内核、程序在 ~/.local/bin/infin-console、私有方案在 ~/.config/infin/runtime.json。需要时再复制到 ~/.config/systemd/user 并执行 `systemctl --user daemon-reload`、`systemctl --user enable --now infin-profile.service`。撤销方式为 `systemctl --user disable --now infin-profile.service`。不应与托盘同时占用相同端口。

在 Linux 本机终端调用 `GET /api/strategies` 查看选路，用 `POST /api/smart` 调整运行中的节点。见[本机令牌与调用示例](https://github.com/allexxex/infin/blob/v0.1.0-pre.3/cli/README.md#在终端临时调整-smart)。

## 测试范围

本次实测和待验项目见 [pre.3 发布说明](https://github.com/allexxex/infin/releases/tag/v0.1.0-pre.3)。此前 Windows 托盘启动、子进程停止和退出管道通过无人值守自测。未在当前用户账户启用登录启动或接管系统网络。Linux x64 无界面版在独立 QEMU 内通过内核和策略测试。macOS 菜单源代码和 Linux GTK 托盘未做桌面会话验收。桌面应用均未配商业代码签名。
