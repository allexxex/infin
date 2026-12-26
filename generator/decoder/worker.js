"use strict";

// Local copies of the infin subscription decoder and js-yaml.
// See codec-LICENSE.txt and js-yaml-LICENSE.txt in this directory.
importScripts("./js-yaml.min.js", "./codec.js");

const maxBytes = 4 * 1024 * 1024;
const maxRows = 200;

function displayName(node, index) {
  // The codec synthesizes a tag from the endpoint for unnamed nodes. Avoid
  // exposing those tags, links or credential-like labels to the page.
  const name = node.tag.trim();
  const key = name.normalize("NFKC").toLowerCase();
  const privateValues = [node.server, node.username, node.password, node.uuid,
    node.private_key, node.peers?.[0]?.address];
  const sensitive = privateValues.some(value => typeof value === "string" && value &&
    (value.length >= 4 ? key.includes(value.toLowerCase()) : key === value.toLowerCase()));
  if (!name || sensitive || /[:@/\\%?=#\p{Cc}\p{Cf}]/u.test(key) ||
      /\b(?:password|passwd|token|secret|uuid|bearer|api[-_]?key|authorization)\b|密钥|密码|令牌/.test(key) ||
      /[a-z0-9_-]{28,}|(?:[a-z0-9-]+\.)+[a-z]{2,}\b|(?:\d{1,3}\.){3}\d{1,3}/.test(key)) {
    return "节点 " + (index + 1);
  }
  return name;
}

self.onmessage = event => {
  try {
    const bytes = event.data;
    if (!(bytes instanceof ArrayBuffer) || !bytes.byteLength || bytes.byteLength > maxBytes) {
      self.postMessage({error:"请选择不超过 4 MiB 的非空订阅文件。"});
      return;
    }
    const text = new TextDecoder("utf-8", {fatal:true}).decode(bytes);
    const {format, outbounds, skipped} = InfinCodec.parse(text);
    if (!outbounds.length) {
      self.postMessage({error:"没有找到可用节点，请检查订阅是否包含内联节点或节点分享链接。"});
      return;
    }
    // Never send the decoded outbound objects, raw source or parser diagnostics.
    const nodes = outbounds.slice(0, maxRows).map((node, index) => ({
      name:displayName(node, index),
      protocol:InfinCodec.protocolName(node)
    }));
    self.postMessage({format, count:outbounds.length, skipped, nodes});
  } catch {
    self.postMessage({error:"订阅解析失败，请检查文件格式和 UTF-8 编码。"});
  }
};
