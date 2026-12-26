"use strict";

// A credential-free subset of the infin policy format. IDs stay stable when groups are renamed.
const InfinConfig = (() => {
  const methods = new Map([
    ["smart", "智能选路"], ["select", "手动选择"], ["url-test", "延迟优选"],
    ["fallback", "故障转移"], ["load-balance", "负载均衡"]
  ]);
  const conditions = new Map([
    ["DOMAIN-SUFFIX", ["域名后缀", "example.org", "匹配域名本身和所有子域名。"]],
    ["DOMAIN", ["完整域名", "login.example.org", "只匹配这一域名，不含它的子域名。"]],
    ["DOMAIN-KEYWORD", ["域名关键词", "example", "匹配域名中包含此关键词的请求。"]],
    ["DOMAIN-WILDCARD", ["域名通配符", "*.example.org", "用 * 匹配任意长度，用 ? 匹配一个字符。"]],
    ["IP-CIDR", ["IPv4 地址或网段", "192.0.2.0/24", "只匹配已知 IP，不额外解析域名。"]],
    ["IP-CIDR6", ["IPv6 地址或网段", "2001:db8::/32", "只匹配已知 IP，不额外解析域名。"]],
    ["DEST-PORT", ["目标端口", "443", "填写端口号或连续范围，如 8000-8080。"]],
    ["PROTOCOL", ["网络协议", "tcp", "匹配使用该传输协议的所有连接。"]]
  ]);
  const reserved = new Set("PROXY DIRECT REJECT AUTO GLOBAL MATCH BLOCK REJECT-DROP REJECT-TINYGIF REJECT-NO-DROP PASS COMPATIBLE __PROTO__ PROTOTYPE CONSTRUCTOR".split(" "));
  const ipv4 = value => value.split(".").length === 4 && value.split(".").every(
    part => /^(0|[1-9]\d{0,2})$/.test(part) && Number(part) < 256
  );
  function valid(ok, message) {
    if (!ok) throw new Error(message);
  }

  function groupLine(group, names) {
    const {name, type, filter = ""} = group;
    valid(typeof name === "string" && name.length <= 64 && name === name.trim() &&
      /^[\p{L}\p{N}_-][\p{L}\p{N}\p{M} ._-]*$/u.test(name),
      "组名请使用 1 至 64 个字母、汉字、数字、空格、点、短横线或下划线，以字母、汉字、数字、短横线或下划线开头。");
    const key = name.normalize("NFKC").toUpperCase();
    valid(!reserved.has(key) || name === "Global", "「" + name + "」是保留名称，请更换组名。");
    valid(!names.has(key), "组名「" + name + "」已存在，请换一个名称。");
    valid(methods.has(type), "请选择支持的选路方式。");
    names.add(key);
    let line = name + " = " + type + ", include-all-proxies=true";
    if (filter !== "") {
      // Deliberately accept literal keywords only. Never evaluate a user regex in the page.
      valid(typeof filter === "string" && filter.length <= 128 &&
        filter.split("|").every(word => /^[\p{L}\p{N}\p{M}_ -]+$/u.test(word) && word.trim() === word && word),
        "节点名关键词限汉字、字母、数字、空格、短横线和下划线，用 | 分隔，合计最多 128 个字符。");
      line += ', policy-regex-filter="' + filter + '"';
    }
    return line;
  }

  function normalize(type, value) {
    valid(conditions.has(type), "请选择支持的匹配方式。");
    valid(typeof value === "string" && value.length > 0 && value.length <= 512 &&
      !/[\s,;"'\\#\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]/.test(value),
      "每行填写一个匹配值，不能包含空格、逗号、引号或控制字符。");
    if (type === "DOMAIN" || type === "DOMAIN-SUFFIX") {
      const raw = value.replace(/\.$/, "").replace(type === "DOMAIN-SUFFIX" ? /^\./ : /^$/, "");
      const message = "请输入有效域名，例如 example.org。请去掉协议、端口、路径和通配符。";
      valid(raw && !/[:/?@%*\[\]]/.test(raw), message);
      let host;
      try { host = new URL("https://" + raw).hostname; } catch { throw new Error(message); }
      valid(!ipv4(host) && host.length <= 253 && host.split(".").every(
        part => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(part)
      ), message);
      return host;
    }
    if (type === "DOMAIN-KEYWORD") {
      valid(/^[\p{L}\p{M}\p{N}._-]+$/u.test(value), "关键词仅支持文字、数字、点、短横线和下划线。");
      return value.toLowerCase();
    }
    if (type === "DOMAIN-WILDCARD") {
      valid(/^[a-z0-9*?._-]{1,253}$/i.test(value) && !value.includes("..") && /[*?]/.test(value),
        "请填写包含 * 或 ? 的域名，例如 *.example.org。");
      return value.toLowerCase();
    }
    if (type === "IP-CIDR" || type === "IP-CIDR6") {
      const parts = value.split("/");
      let [ip, bits] = parts;
      const v6 = type === "IP-CIDR6";
      const message = "请输入有效的 " + (v6 ? "IPv6 地址或网段，如 2001:db8::/32。" : "IPv4 地址或网段，如 192.0.2.0/24。");
      valid(parts.length <= 2 && (bits === undefined || (/^\d{1,3}$/.test(bits) && +bits <= (v6 ? 128 : 32))), message);
      if (v6) {
        valid(/^[a-f0-9:.]+$/i.test(ip) && ip.includes(":"), message);
        try { ip = new URL("https://[" + ip + "]/").hostname.slice(1, -1); }
        catch { throw new Error(message); }
      } else valid(ipv4(ip), message);
      return ip + (bits === undefined ? "" : "/" + Number(bits));
    }
    if (type === "DEST-PORT") {
      const ports = value.split("-");
      valid(ports.length <= 2 && ports.every(p => /^[1-9]\d{0,4}$/.test(p) && Number(p) <= 65535) &&
        Number(ports[0]) <= Number(ports.at(-1)), "请填写 1 至 65535 的端口号或从小到大的范围。");
      return value;
    }
    valid(/^(tcp|udp)$/i.test(value), "网络协议请选择 TCP 或 UDP。");
    return value.toLowerCase();
  }

  function build({groups, lan, rules, final}) {
    const lines = ["[Proxy Group]"], names = new Set(), warnings = [];
    const targets = new Map([["DIRECT", "DIRECT"], ["REJECT", "REJECT"]]);
    try {
      valid(groups.length > 0 && groups.length <= 48, "生成器支持 1 至 48 个策略组。");
      for (const group of groups) {
        valid(group.id && !targets.has(group.id), "策略组编号重复或无效。");
        lines.push(groupLine(group, names));
        targets.set(group.id, group.name);
      }
      lines.push("", "[Rule]");
      if (lan) lines.push("RULE-SET,LAN,DIRECT,no-resolve");
      const previous = new Map();
      for (const [i, {type, value, target}] of rules.entries()) {
        const label = "第 " + (i + 1) + " 条自定义规则";
        valid(targets.has(target), label + "缺少有效出口。");
        let match;
        try { match = normalize(type, value); }
        catch (e) { throw new Error(label + " · " + e.message); }
        const pair = type + "," + match;
        valid(!previous.has(pair), label + "与第 " + previous.get(pair) + " 条匹配条件重复。");
        if (type === "DOMAIN" || type === "DOMAIN-SUFFIX") {
          const parts = match.split(".");
          while (parts.length) {
            const earlier = previous.get("DOMAIN-SUFFIX," + parts.join("."));
            if (earlier) {
              warnings.push(label + "已被第 " + earlier + " 条域名后缀覆盖，请把例外移到前面。");
              break;
            }
            parts.shift();
          }
        }
        previous.set(pair, i + 1);
        lines.push(pair + "," + targets.get(target) + (type.startsWith("IP-CIDR") ? ",no-resolve" : ""));
      }
      valid(targets.has(final), "请为其余流量选择有效的默认出口。");
      lines.push("FINAL," + targets.get(final));
      const text = lines.join("\n") + "\n";
      valid(new TextEncoder().encode(text).length <= 1048576, "文件超过 1 MiB，请减少规则数量。");
      return {text, errors:[], warnings};
    } catch (e) {
      return {text:"", errors:[e.message], warnings:[]};
    }
  }
  return {build, methods, conditions, normalize};
})();
if (typeof module !== "undefined") module.exports = InfinConfig;
