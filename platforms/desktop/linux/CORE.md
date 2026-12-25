# infin 0.3.18 配套 Linux 增强内核

此包为 infin 自行构建的增强版，基于 SagerNet sing-box 1.14.9 与本版 infin 的 `core-extensions/`。在本目录运行 `./sing-box version` 应显示 `1.14.9` 与 `infin telemetry v1`。桌面包已内置同架构的相同二进制。终端包需要将本包解压到 `infin-console` 所在目录。

本地构建使用 Go 1.26.12，平台为 Linux，CGO 关闭，amd64 为 v1，arm64 为 v8.0，arm 为 7。使用对应版本的 infin 源码和 [sing-box 1.14.9 上游源码](https://github.com/SagerNet/sing-box/archive/refs/tags/v1.14.9.tar.gz)。保留上游许可证和 GPL 第三版全文。

下面以 amd64 为例，从本版 infin 源码根目录执行。请先把 `sg` 改成已解压的上游源码绝对路径。ARM64 将 GOARCH 设为 arm64，ARMv7 设为 arm，同时保留下方架构级别。

```sh
sg=/path/to/sing-box-1.14.9
out=$(mktemp -d)
node core-extensions/prepare.cjs "$sg" "$out/overlay"
cd "$sg"
export GOOS=linux GOARCH=amd64 GOAMD64=v1 GOARM64=v8.0 GOARM=7 CGO_ENABLED=0 GOWORK=off
tags='with_infin,with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_tailscale,with_ccm,with_ocm,with_purego,badlinkname,tfogo_checklinkname0'
go build -mod=readonly -trimpath -buildvcs=false -overlay "$out/overlay/overlay.json" \
  -tags "$tags" -ldflags '-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=1.14.9 -checklinkname=0' \
  -o "$out/sing-box" ./cmd/sing-box
```
