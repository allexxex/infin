## Smart 本地 ASN 数据

本版本的 `asn.bin` 由 [IPtoASN](https://iptoasn.com/) 的 [ip2asn-combined.tsv.gz](https://iptoasn.com/data/ip2asn-combined.tsv.gz) 转换，原表按 [ODC Public Domain Dedication and License 1.0](https://opendatacommons.org/licenses/pddl/1-0/) 提供。2026-12-16 取得的压缩原表 SHA-256 为 `1634a0e449f3ee11088bba85493447a51007b44dff3ac18328f1f2d9127c0a9e`。在主仓库 host 目录运行 `go run ./cmd/asn ip2asn-combined.tsv.gz asn.bin`，随后在仓库根目录执行 `node platforms/apple/Bridge/sync.cjs` 更新 Apple 副本。上游数据会变化。运行时只在本地查表，不上传目标地址。
