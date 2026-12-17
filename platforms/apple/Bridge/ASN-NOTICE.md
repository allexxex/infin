## 本地 ASN 与 IP 国家和地区数据

`country.bin` 来自 [IPtoASN](https://iptoasn.com/) 的 [IPv4 表](https://iptoasn.com/data/ip2country-v4.tsv.gz) 和 [IPv6 表](https://iptoasn.com/data/ip2country-v6.tsv.gz)，按 [ODC Public Domain Dedication and License 1.0](https://opendatacommons.org/licenses/pddl/1-0/) 提供。2026-12-17 获取的原表与转换结果摘要如下。

| 文件 | SHA-256 |
| --- | --- |
| `ip2country-v4.tsv.gz` | `9446afca23ef58321db44881c32cc90bec1bd2972c930c3a6169e00a6650a3d9` |
| `ip2country-v6.tsv.gz` | `124bdd64f430a658384bdd2a5c49608b9ea313dc783e782985e2291ea5be7bcf` |
| `country.bin` | `a9ebf1294e06d19806979ff6f4efc570db8709209747bc4fcc93a8eca911cfb5` |
| `asn.bin` | `a9f3f8aae821f6dde7aba5bc3ae96a4db16751834a1510491ceb51d9f60d9131` |

在主仓库 host 目录运行 `go run ./cmd/asn ip2country-v4.tsv.gz ip2country-v6.tsv.gz country.bin` 可生成地区表。内置数据只反映采集时的 IP 地址段归属。

本版本的 `asn.bin` 由 [IPtoASN](https://iptoasn.com/) 的 [ip2asn-combined.tsv.gz](https://iptoasn.com/data/ip2asn-combined.tsv.gz) 转换，原表按 [ODC Public Domain Dedication and License 1.0](https://opendatacommons.org/licenses/pddl/1-0/) 提供。2026-12-16 取得的压缩原表 SHA-256 为 `1634a0e449f3ee11088bba85493447a51007b44dff3ac18328f1f2d9127c0a9e`。在主仓库 host 目录运行 `go run ./cmd/asn ip2asn-combined.tsv.gz asn.bin`，随后在仓库根目录执行 `node platforms/apple/Bridge/sync.cjs` 更新 Apple 副本。上游数据会变化。运行时只在本地查表，不上传目标地址。
