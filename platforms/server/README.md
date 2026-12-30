# infin Server · Linux 0.3.22 试用版

让无桌面的 Linux 服务器运行代理，在另一台电脑的浏览器里管理订阅、节点、Smart 选路、分流规则、DNS 和连接。包内含增强版 sing-box 1.14.9，无需桌面环境或另装内核。默认只代理明确使用本机端口的应用，不改服务器路由、系统代理或 SSH，不开放公网管理或局域网代理。

## 安装到普通用户账户

在服务器执行 `uname -m`。x86_64 选 amd64 包，aarch64 选 arm64 包。上传对应压缩包和 SHA256SUMS.txt 到同一目录。下面以 amd64 为例，ARM 机器将 amd64 改为 arm64。请使用空目录解压。

```sh
sha256sum -c --ignore-missing SHA256SUMS.txt
mkdir infin-server-0.3.22
tar -xzf infin-server-linux-amd64.tar.gz -C infin-server-0.3.22
cd infin-server-0.3.22
./install-user.sh
systemctl --user status infin-server.service --no-pager
~/.local/opt/infin-server/infin-server token
```

仅在校验成功后继续。安装脚本使用 systemd 用户服务，拒绝覆盖既有安装。若要开机即运行且最后一个 SSH 会话退出后仍常驻，按需执行 `loginctl enable-linger "$(id -un)"`。这会影响该账号的所有用户服务，可能需要管理员授权。

**没有用户 systemd 或只想试一下**，在解压目录执行 `./infin-server run`，保持终端打开。在另一条 SSH 会话里进入同一目录，执行 `./infin-server token`。按 Ctrl+C 可结束前台进程。前台与服务模式共用默认数据目录，请勿同时启动。

## 从电脑访问

在电脑终端执行下面的命令，把 user@host 换成服务器的 SSH 账号和地址。

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18652:127.0.0.1:18652 user@host
```

保持隧道打开。浏览器访问 [http://127.0.0.1:18652/](http://127.0.0.1:18652/)，粘贴上面取得的令牌。不要把令牌放进网址或聊天。管理端口仅绑定回环地址并检查 Host，须使用 127.0.0.1 且两端端口相同。若端口冲突，首次安装或前台启动时在命令前加 `INFIN_PORT=18653`，隧道两端和浏览器地址也改用 18653。

1. 在「概览」导入订阅或手动添加节点。也能在「安全与备份」恢复 infin 导出的加密备份，恢复时会关闭 TUN 和系统代理。
2. 在「策略组」选择 Smart 或手动出口。回到「概览」校验配置，点击「启动代理」。没有节点时可以先切到直连，验证本机端口。
3. 在服务器上让需要代理的应用使用 `http://127.0.0.1:2080` 或 `socks5h://127.0.0.1:2080`。如改过端口，以概览中的运行地址为准。可在服务器用以下命令测试并在「连接」查看分流结果。

```sh
curl -I --proxy http://127.0.0.1:2080 https://example.org/
```

## 保存和维护

- 关闭网页或 SSH 隧道不会停止后台代理。定时刷新订阅、远程策略文件及模块需要保持管理页打开。内核的 Smart 选路、运行中的流量转发不依赖网页。
- 页面自动保存编辑内容。运行期间改动规则或端口后，点「应用更改」。服务重启后恢复上次成功应用的运行方案，保留尚未应用的编辑。网页中点「停止代理」会取消自动恢复。临时固定、避开和选路样本不会跨重启保留。
- 建议只在一个标签页编辑。发生版本冲突时先导出需要保留的加密备份，再重新登录。刷新页面需要重新输入令牌。服务只提供一个管理员身份。请使用可信主机，服务器上其他本机用户也能使用回环代理端口。
- 默认数据目录为 `~/.local/state/infin-server`，设置 XDG_STATE_HOME 时使用其下的 infin-server。可用 `INFIN_SERVER_DIR` 设定专用绝对路径。安装时指定的目录和端口会记录在 `~/.local/opt/infin-server/server.defaults`。请保护私有目录（0700）、`workspace.json` 和 `admin.token`（0600），其中的凭据为明文。轮换令牌时停止服务，将 admin.token 移到私有备份目录，再启动服务生成新令牌。
- 运行 `systemctl --user restart infin-server` 重启服务，`journalctl --user -u infin-server -n 40 --no-pager` 查看服务日志。若上次恢复失败，请在 Web 页检查日志和端口，修正后重新应用。
- 升级前导出备份，停止服务，保留旧安装目录和数据。将新包中的 infin-console、sing-box、infin-server 放入原安装目录并保留执行权限和 server.defaults，再启动服务。停用可运行 `systemctl --user disable --now infin-server`。需要移除时单独移走 `~/.config/systemd/user/infin-server.service` 与安装目录，再运行 `systemctl --user daemon-reload`。数据目录可保留供恢复。

## 源码与许可

控制台、网页、打包脚本见 infin-server-source.tar.gz。增强内核及修改见 infin-server-core-source.tar.gz，遵循 GPL-3.0-or-later。随附 LICENSE 和 third-party 目录。请仅用于已获授权的网络连接。

从解压后的控制台源码目录使用 Go 1.26.12 和 Node.js 构建。按内核源码包说明构建两个架构并放入 bin/server-core/<架构>/sing-box，然后运行 `go run ./platforms/server/package.go -out packages`。仅构建页面可运行 `node build.cjs --console-only host/infin.html`。
