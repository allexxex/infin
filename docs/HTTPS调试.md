# HTTPS 调试

适用于你拥有或已获授权测试的服务和客户端。无需开启主代理。调试只使用一个临时的本机端口，直接连接上游，不经过已选节点或 Smart。需要经特定网络出口访问的站点可能失败。

## 先用内置验证

1. 打开「配置文件 → HTTPS 调试」。填写测试站点的完整域名，选择时长。示例中的 `api.example.org` 请换成你有权测试的域名。
2. 要试改写时，展开「调试用请求头和响应头」，粘贴下方的两条示例。域名要与上一步一致，正则表达式中的点前保留反斜线。只测连通性时可留空。
3. 阅读并勾选本次授权，点击「开启临时调试」。启动本身不向测试站点发送验证请求。
4. 在「通过本机调试代理验证」中选一个已授权域名并点击验证。内置客户端使用本次账号、临时 CA 和对应域名的公钥，向该站点的根路径发送一次 HTTPS HEAD，最多等待 10 秒。无需下载证书，不带用户登录凭据，不跟随重定向。
5. 看「请求摘要」。收到 302 表示站点返回跳转，收到 403 或 405 也可确认 HTTP 链路有响应。是否允许访问、是否支持 HEAD 取决于服务本身。网络或上游证书校验失败会显示简短原因。
6. 用完点击「停止调试」。只关闭弹窗，已启动的调试会持续到设定时间。停止后再次开启会生成全新的端口、口令和证书。

```ini
[Header Rewrite]
http-request ^https://api\.example\.org/ header-set X-Debug-Mode test
http-response ^https://api\.example\.org/ header-set X-Debug-Result trial
```

可填 1 至 8 个精确域名，用换行或逗号分隔。也能粘贴 `[MITM]` 段的一行 `hostname = api.example.org, cdn.example.org`。不接受星号、IP、端口、路径、内网名或带凭据的地址。规则只对域名和转义后的路径匹配，不包含查询参数。最多 16 条，只允许 `X-Debug-*` 和 `X-Lab-*` 的 `header-set`、`header-add`、`header-del` 和 `header-replace`。只在这次会话内应用，不导入配置中的证书或私钥，不运行脚本。

## 只给一个测试客户端使用

在同一台电脑的测试应用里单独设置界面显示的 HTTP 代理地址和临时账号。点击「保存 CA 公钥」导出 `infin-debug-ca.pem`，只让本次测试使用该文件。不要把它安装成系统根证书，也不要更改系统代理。如果应用不能单独指定代理和 CA，可改用内置验证。不要尝试绕过应用本身的证书固定。

下面的示例适用于 Windows PowerShell 7.1 以上和支持公钥绑定的 Windows Schannel 版 curl。先切到所下载 PEM 文件所在目录。用「显示临时账号」查看用户名、密码和每个域名的公钥。命令中的 `$pin` 是对应域名的 `sha256//…`，与界面上十六进制的 CA 指纹不同。不要把口令写进命令历史。

```powershell
$site = 'api.example.org'               # 换成获授权的测试域名
$proxy = 'http://127.0.0.1:12345'       # 换成本次代理地址
$pin = 'sha256//替换为该域名的本次调试证书公钥'
$password = Read-Host '输入本次调试口令' -MaskInput
try {
    if ($password -cnotmatch '^[a-f0-9]{64}$') { throw '请重新检查本次口令' }
    ('proxy-user = "infin:' + $password + '"') |
        curl.exe -q --config - --http1.1 --head --max-time 10 --proxy $proxy --noproxy no-bypass.invalid --cacert ./infin-debug-ca.pem --pinnedpubkey $pin --ssl-revoke-best-effort "https://$site/"
} finally {
    Remove-Variable password -ErrorAction SilentlyContinue
}
```

临时 CA 没有公开的吊销列表。Windows Schannel 在缺少这个服务时可能报告错误 60。上例按 [curl 对 Schannel 选项的说明](https://curl.se/docs/manpage.html#--ssl-revoke-best-effort)，只在这一次绑定了[测试证书公钥](https://curl.se/docs/manpage.html#--pinnedpubkey)的请求中允许吊销列表缺失或离线。其他 TLS 后端请去掉该选项。证书链和域名依然需要通过验证，不要关闭 TLS 校验。上例用 [curl 的标准输入配置](https://curl.se/docs/manpage.html#--config)传入代理口令。测试结束后取消测试客户端的临时设置，删除导出的公钥文件，清理含有临时口令的剪贴板内容。

## 边界与排查

- 只接受本机回环上的 [CONNECT](https://www.rfc-editor.org/rfc/rfc9110#section-9.3.6) 请求，要求独立的本次口令。仅允许公网域名的 443 端口，模拟地址、私有地址和混合私网解析均被拒绝。HTTP 407 表示端口或代理认证信息需要重新核对。
- 已授权目标只处理 HTTP/1.1，要求 TLS 1.2 或更高。客户端 SNI、CONNECT 目标和 HTTP Host 必须一致。上游单独校验证书和域名，未配置客户端私钥。WebSocket、HTTP/3、双向 TLS、证书固定和未经过本端口的连接都不属于此能力。
- 未选定的公网 HTTPS 域名仅作加密字节透传，不在调试记录里出现。客户端仍需独立信任目标站点的真实证书。建议将测试限定为单个目标。
- 调试过程中，应用自己的请求头、Cookie、令牌和正文仍会随请求转发给目标服务，请只用测试数据。代理认证不会转发给源站。摘要仅保留方法、已授权域名、状态、字节数、计时、命中数和固定错误分类，最近 128 条存在内存中。TLS 失败也会计入失败样本。HTTPS 调试没有明文抓包或请求正文导出功能。
- 会话关闭或到期会释放端口、断开所有通过此端口建立的通道并清除逐条摘要。保留在本机进程中的最近 24 条操作记录和汇总数字不含域名或密码。程序完全退出后清空。调试 CA 私钥仅用于启动时预签所选域名的短期证书，不写入磁盘，不对外提供。

## 本地复测

在源码的 `host` 目录下执行 `go test -race -count=3 -run '^TestHTTPSDebug' -v .`。测试使用本机回环服务与临时证书，不修改设备信任或代理设置，不向第三方域名发送测试流量。2026 年 12 月 17 日在 Windows x64 用 Go 1.26.12、系统 curl 8.22 和 Schannel 复测，11 项连续三轮通过，覆盖显式授权、证书轮换、范围拒绝、透明透传、内置验证、上游拒绝、改写、内容不进入摘要、停止及超时释放。
