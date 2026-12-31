"use strict";

// The draft is sent to a local protocol handler, never to a hosting API.
// Base64url is transport encoding, not encryption. Do not log or display it.
const InfinHandoff = (() => {
  function check(condition, message) {
    if (!condition) throw new Error(message);
  }
  function ipv4(value) {
    return value.split(".").length === 4 && value.split(".").every(s => /^(0|[1-9]\d{0,2})$/.test(s) && +s < 256);
  }
  function ip(address) {
    if (ipv4(address)) return address;
    if (/^[0-9a-f:.]+$/i.test(address) && address.includes(":")) {
      try { return new URL("https://[" + address + "]/").hostname.slice(1, -1); } catch {}
    }
    throw new Error("请输入 IPv4 或 IPv6 地址，多项用英文逗号分隔。");
  }
  function validDomain(host) {
    return host.length <= 253 && host.split(".").every(x => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(x));
  }
  function source(text) {
    const message = "请填写公网 HTTPS 订阅链接，不含用户名、密码或 # 片段。";
    // Unwrap locally, then enforce the same public URL checks as a direct link.
    const raw = /^sub:/i.test(text.trim()) ? InfinCodec.subscriptionURL(text) : text.trim();
    check(raw, "请先填写订阅链接。");
    check(raw.length <= 4096 && /^https:\/\/[^/]/i.test(raw) &&
      !/[\s\\#\x00-\x1f\x7f\ufffd\u202a-\u202e\u2066-\u2069\p{Cs}]|%(?![\da-f]{2})/iu.test(raw), message);
    let url;
    try { url = new URL(raw); } catch { throw new Error(message); }
    check(url.href.length <= 4096 && !url.username && !url.password && url.port !== "0" &&
      !raw.split("/")[2].includes("@"), message);
    const host = url.hostname.replace(/^\[|\]$/g, "").replace(/\.$/, "");
    if (ipv4(host)) {
      const [a,b,c] = host.split(".").map(Number);
      check(a && a !== 10 && a !== 127 && a < 224 && !(a === 100 && b >= 64 && b < 128) &&
        !(a === 169 && b === 254) && !(a === 172 && b >= 16 && b <= 31) &&
        !(a === 192 && (b === 168 || b === 0 || b === 88 && c === 99)) &&
        !(a === 198 && (b === 18 || b === 19 || b === 51 && c === 100)) &&
        !(a === 203 && b === 0 && c === 113), message);
    } else if (host.includes(":")) {
      check(/^[23][\da-f]{3}:/.test(host) &&
        !/^(?:2002:|2001:(?:0:|:|db8:|1[0-9a-f]:|2[0-9a-f]:)|3fff:)/.test(host), message);
    } else {
      check(host.includes(".") && validDomain(host) &&
        !/(^|\.)(localhost|local|lan|internal|home|arpa|onion|test|invalid)$/.test(host), message);
    }
    return url;
  }
  function dnsSection(mode, input = "") {
    if (mode === "keep") return "";
    if (mode === "system") return "[General]\ndns-server = system\n\n";
    if (mode === "ip") {
      const addresses = input.split(/[,，]/).map(s => ip(s.trim()));
      check(addresses.length <= 8, "最多可以填写 8 个 DNS 服务器。");
      return "[General]\ndns-server = " + [...new Set(addresses)].join(", ") + "\n\n";
    }
    const scheme = mode === "doh" ? "https" : mode === "dot" ? "tls" : "";
    const message = mode === "doh" ? "请填写有效的 https:// DNS 地址，不含查询参数或凭据。" : "请填写 tls:// 服务器地址，不含路径或凭据。";
    const value = input.trim();
    check(scheme && value.startsWith(scheme + "://") && value.length <= 512 &&
      !/[\s,;#?@"'\\\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]/.test(value), message);
    const body = value.slice(scheme.length + 3);
    const parts = /^(\[[\da-f:.]+\]|[\p{L}\p{N}.-]+)(?::(\d{1,5}))?(\/.*)?$/iu.exec(body);
    check(parts && (!parts[2] || (+parts[2] >= 1 && +parts[2] <= 65535)) &&
      (scheme === "https" || !parts[3] || parts[3] === "/"), message);
    let parsed;
    try { parsed = new URL("https://" + body); } catch { throw new Error(message); }
    check(parsed.hostname.startsWith("[") || validDomain(parsed.hostname), message);
    const port = parts[2] ? ":" + Number(parts[2]) : "";
    const path = scheme === "https" ? (parsed.pathname === "/" ? "/dns-query" : parsed.pathname) : "";
    return "[General]\nencrypted-dns-server = " + scheme + "://" + parsed.hostname + port + path + "\n\n";
  }
  function link(raw, policy) {
    const url = source(raw);
    const bytes = new TextEncoder().encode(JSON.stringify([1, url.href, policy]));
    const message = "内容超过唤起链接的长度限制，请精简规则，或分别导入订阅和策略文件。";
    check(bytes.length <= 6144, message);
    const payload = btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    const uri = "infin://import?draft=" + payload;
    check(uri.length <= 8192, message);
    return uri;
  }
  return {source, dnsSection, link};
})();
if (typeof module !== "undefined") module.exports = InfinHandoff;
