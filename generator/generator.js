"use strict";
const {build, methods, conditions, normalize} = InfinConfig;
const $ = selector => document.querySelector(selector);
const modal = $("#modal");
const presets = new Map([
  ["GitHub", ["github.com", "githubusercontent.com", "githubassets.com"]],
  ["Apple", ["apple.com", "icloud.com", "mzstatic.com"]],
  ["Microsoft", ["microsoft.com", "office.com", "live.com"]],
  ["Google", ["google.com", "googleapis.com", "gstatic.com"]]
]);
const initial = {
  groups:[{id:"s", name:"Smart", type:"smart"}, {id:"g", name:"Global", type:"select"}],
  lan:true, rules:[], final:"s", dns:{mode:"keep", address:""}
};
let state = initial, nextId = 1, file = "", timer;
const historyStack = [];

function element(tag, css, text) {
  const node = document.createElement(tag);
  if (css) node.className = css;
  if (text !== undefined) node.textContent = text;
  return node;
}
function icon(name, local = true) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  const use = document.createElementNS(ns, "use");
  svg.setAttribute("class", local ? "i line" : "i");
  svg.setAttribute("aria-hidden", "true");
  use.setAttribute("href", (local ? "" : "../assets/icons.svg") + "#" + name);
  svg.append(use);
  return svg;
}
function tool(name, label, action, local = true) {
  const button = element("button", "tool");
  button.type = "button";
  button.title = label;
  button.setAttribute("aria-label", label);
  button.append(icon(name, local));
  button.addEventListener("click", action);
  return button;
}
function options(select, choices, selected) {
  select.replaceChildren();
  for (const [value, name] of choices) select.add(new Option(name, value));
  select.value = selected;
}
function dropdown(choices, selected, label) {
  const select = element("select");
  options(select, choices, selected);
  if (label) select.setAttribute("aria-label", label);
  return select;
}
function exits() {
  return [...state.groups.map(g => [g.id, g.name]), ["DIRECT", "直连"], ["REJECT", "拒绝"]];
}
function replaceAt(items, index, value) {
  const next = items.slice();
  next[index] = value;
  return next;
}
function notify(message) {
  clearTimeout(timer);
  $("#feedback").textContent = message;
  timer = setTimeout(() => { $("#feedback").textContent = ""; }, 2700);
}

// Only commit validated changes. The dialog owns unfinished inputs.
function commit(next, focus) {
  const result = build(next);
  if (result.errors.length) {
    if (modal.open) $("#error").textContent = result.errors[0];
    else notify(result.errors[0]);
    return false;
  }
  if (modal.open) modal.close();
  if (historyStack.length >= 30) historyStack.shift();
  historyStack.push(state);
  state = next;
  render(result);
  if (focus) $(focus)?.focus({preventScroll:true});
  return true;
}

function renderGroups() {
  const list = $("#groups");
  list.replaceChildren();
  state.groups.forEach((g, index) => {
    const row = element("div", "row group");
    const badge = element("span", "badge " + g.type);
    const glyph = {smart:"waypoints", select:"globe", "url-test":"route", fallback:"network", "load-balance":"layers"};
    badge.append(icon(glyph[g.type], false));
    const description = element("div", "info");
    const name = element("strong", "", g.name);
    name.title = g.name;
    const scope = g.filter ? "节点名含 " + g.filter : "全部节点";
    description.append(name, element("small", "", (g.id === "g" ? "全局模式 · " : "") + scope));
    const select = dropdown(methods, g.type, g.name + " 的选路方式");
    select.id = "method-" + index;
    select.addEventListener("change", () => {
      const groups = replaceAt(state.groups, index, {...g, type:select.value});
      commit({...state, groups}, "#" + select.id);
    });
    const edit = tool("edit", "编辑策略组 " + g.name, () => groupDialog(index));
    edit.id = "group-" + index;
    row.append(badge, description, select, edit);
    list.append(row);
  });
  $("#add-group").disabled = state.groups.length >= 48;
}

function renderRules() {
  $("#lan").checked = state.lan;
  options($("#final"), exits(), state.final);
  const list = $("#rules");
  list.replaceChildren();
  state.rules.forEach((rule, index) => {
    const row = element("div", "row rule");
    const move = delta => {
      const rules = [...state.rules];
      rules.splice(index, 1);
      rules.splice(index + delta, 0, rule);
      commit({...state, rules}, "#rule-" + (index + delta));
      $("#rule-" + (index + delta)).scrollIntoView({block:"nearest"});
    };
    const arrows = element("div", "arrows");
    const up = tool("up", "上移 " + rule.value, () => move(-1));
    const down = tool("down", "下移 " + rule.value, () => move(1));
    up.disabled = index === 0;
    down.disabled = index === state.rules.length - 1;
    arrows.append(up, down);
    const label = element("button", "info");
    label.id = "rule-" + index;
    label.title = "编辑规则 " + rule.value;
    label.setAttribute("aria-label", conditions.get(rule.type)[0] + " " + rule.value);
    label.append(element("strong", "", rule.value), element("small", "", conditions.get(rule.type)[0]));
    label.addEventListener("click", () => ruleDialog(index));
    const select = dropdown(exits(), rule.target, rule.value + " 的出口");
    select.id = "target-" + index;
    select.addEventListener("change", () => {
      const rules = replaceAt(state.rules, index, {...rule, target:select.value});
      commit({...state, rules}, "#" + select.id);
    });
    const remove = tool("x", "删除规则 " + rule.value, () => {
      const rules = state.rules.filter((_, i) => i !== index);
      commit({...state, rules}, rules.length ? "#rule-" + Math.min(index, rules.length - 1) : "#add-rule");
      notify("已删除规则，可撤销");
    }, false);
    row.append(arrows, label, select, tool("edit", label.title, () => ruleDialog(index)), remove);
    list.append(row);
  });
  const added = new Set(state.rules.filter(r => r.type === "DOMAIN-SUFFIX").map(r => r.value));
  const quick = $("#quick");
  quick.replaceChildren();
  for (const [name, hosts] of presets) {
    const missing = hosts.filter(host => !added.has(host));
    const button = element("button", "preset", name);
    button.disabled = !missing.length;
    button.title = button.disabled ? "已添加全部示例域名" : "选择出口并添加 " + missing.join("、");
    button.prepend(icon(button.disabled ? "check" : "plus", false));
    button.addEventListener("click", () => ruleDialog(-1, missing));
    quick.append(button);
  }
}

function render(result = build(state)) {
  renderGroups();
  renderRules();
  $("#reset").disabled = state === initial;
  $("#undo").disabled = !historyStack.length;
  $("#advice").textContent = result.warnings[0] || "";
  $("#advice").hidden = !result.warnings.length;
  renderPreview(result);
  $("#editor").hidden = false;
}

function renderPreview(result = build(state)) {
  const dns = state.dns;
  $("#dns").value = dns.mode;
  $("#resolver").value = dns.address;
  const custom = !["keep", "system"].includes(dns.mode);
  $("#resolvers").hidden = !custom;
  $("#resolver").placeholder = {ip:"1.1.1.1, 9.9.9.9", doh:"https://dns.example.org/dns-query", dot:"tls://dns.example.org"}[dns.mode] || "";
  $("#dns-label").textContent = dns.mode === "ip" ? "服务器 IP，可用逗号分隔多项" : "加密 DNS 服务器地址";
  $("#dns-info").textContent = dns.mode === "keep" ? "保留 infin 中的 DNS 设置。" : "应用后影响整个工作区，切换策略也会保留。可在客户端预览时取消应用。";
  let error = "";
  try { file = InfinHandoff.dnsSection(dns.mode, dns.address) + result.text; }
  catch (e) { error = e.message; file = ""; }
  $("#dns-error").textContent = error;
  $("#resolver").setAttribute("aria-invalid", String(!!error));
  $("#copy-config").disabled = $(".download").disabled = !!error;
  $("#launch-status").textContent = "";
  $("#dns-summary").textContent = error ? "请检查 DNS 地址" : $("#dns").selectedOptions[0].textContent;
  $("#stats").textContent = state.groups.length + " 个组 · " + (state.rules.length + Number(state.lan) + 1) + " 条规则";
  $("#route-summary").textContent = $("#stats").textContent;
  const code = $("#code");
  code.replaceChildren();
  if (error) {
    code.textContent = "  " + error;
    return;
  }
  for (const line of file.trimEnd().split("\n")) {
    const row = element("span", "source");
    if (line.startsWith("[")) row.append(element("span", "section", line));
    else if (line.includes(" = ")) {
      const cut = line.indexOf(" = ");
      row.append(element("span", "name", line.slice(0, cut)), line.slice(cut));
    } else if (line) {
      const parts = line.split(",");
      const end = parts.at(-1) === "no-resolve" ? parts.length - 2 : parts.length - 1;
      parts.forEach((part, i) => {
        if (i) row.append(",");
        row.append(element("span", i === 0 ? "key" : i === end ? "value" : "", part));
      });
    }
    code.append(row, "\n");
  }
}

function field(label, control, hint) {
  const wrap = element("div", "field");
  const caption = element("label", "", label);
  caption.htmlFor = control.id;
  wrap.append(caption, control);
  if (hint) wrap.append(element("small", "", hint));
  return wrap;
}
function showDialog(title, children, onSubmit, saveText = "保存", remove = null) {
  $("#modal-title").textContent = title;
  $("#fields").replaceChildren(...children);
  $("#error").textContent = "";
  $("#remove").hidden = !remove;
  $("#remove").onclick = remove;
  $("#save").textContent = saveText;
  $("#form").onsubmit = event => {
    event.preventDefault();
    onSubmit();
  };
  if (!modal.open) modal.showModal();
  const first = $("#fields").querySelector("input:not([readonly]),select,textarea");
  (first || $("#cancel")).focus();
}
function removeGroup(g, index) {
  const groups = state.groups.filter(item => item.id !== g.id);
  const used = state.final === g.id || state.rules.some(rule => rule.target === g.id);
  const replacement = dropdown(exits().filter(([id]) => id !== g.id), groups[0].id);
  replacement.id = "replacement";
  const intro = element("p", "", used ? "还有规则在使用「" + g.name + "」，请选择替代出口。" : "确认删除「" + g.name + "」？");
  const fields = used ? [intro, field("将引用此组的规则改为", replacement)] : [intro];
  showDialog("删除策略组", fields, () => {
    const rules = state.rules.map(r => r.target === g.id ? {...r, target:replacement.value} : r);
    const final = state.final === g.id ? replacement.value : state.final;
    commit({...state, groups, rules, final}, "#group-" + Math.min(index, groups.length - 1));
  }, "确认删除");
}

function groupDialog(index = -1) {
  const current = state.groups[index];
  const type = dropdown(methods, current?.type || "select");
  type.id = "method";
  const name = element("input");
  name.id = "group-name";
  name.maxLength = 64;
  name.readOnly = current?.id === "g";
  function suggest() {
    const base = new Map([["select","Manual"], ["smart","Smart"], ["url-test","Fast"], ["fallback","Backup"], ["load-balance","Balance"]]).get(type.value);
    let num = 2, proposed = base;
    const taken = value => state.groups.some(g => g.name.toLowerCase() === value.toLowerCase());
    while (taken(proposed)) proposed = base + " " + num++;
    return proposed;
  }
  name.value = current?.name || suggest();
  let autoName = !current;
  name.oninput = () => { autoName = false; };
  type.onchange = () => { if (autoName) name.value = suggest(); };
  const filter = element("input");
  filter.id = "filter";
  filter.value = current?.filter || "";
  filter.maxLength = 128;
  filter.placeholder = "留空使用全部已启用节点";
  const fields = [
    field("组名", name, name.readOnly ? "Global 是全局模式入口，名称固定。" : "请避开节点名称和已有组名。"),
    field("选路方式", type),
    field("节点名关键词（可选）", filter, "用 | 分隔多个关键词，例如 办公|Work。请确认订阅中至少有一个节点名称包含其中任意一项。")
  ];
  showDialog(current ? "编辑策略组" : "添加策略组", fields, () => {
    const group = {id:current?.id || "custom" + nextId, name:name.value.trim(), type:type.value, filter:filter.value.trim()};
    const groups = current ? replaceAt(state.groups, index, group) : [...state.groups, group];
    if (commit({...state, groups}, "#group-" + (current ? index : groups.length - 1)) && !current) {
      nextId++;
      notify("已添加策略组，可在分流规则中选择它");
    }
  }, current ? "保存" : "添加", current && !name.readOnly ? () => removeGroup(current, index) : null);
  if (!name.readOnly) name.select();
}

function ruleDialog(index = -1, preset = []) {
  const current = state.rules[index];
  const type = dropdown([...conditions].map(([key, [label]]) => [key, label]), current?.type || "DOMAIN-SUFFIX");
  type.id = "condition";
  const values = element("textarea");
  values.id = "values";
  values.rows = 4;
  values.spellcheck = false;
  values.autocapitalize = "off";
  values.value = current?.value || preset.join("\n");
  const protocol = dropdown([["tcp", "TCP"], ["udp", "UDP"]], current?.type === "PROTOCOL" ? current.value : "tcp");
  protocol.id = "protocol";
  const examples = field("匹配值（每行一项）", values);
  const protocols = field("协议", protocol);
  const hint = element("small");
  function reflect() {
    const data = conditions.get(type.value);
    hint.textContent = data[2];
    examples.hidden = type.value === "PROTOCOL";
    protocols.hidden = !examples.hidden;
    values.placeholder = data[1];
  }
  const top = field("匹配方式", type);
  top.append(hint);
  type.onchange = reflect;
  reflect();
  const recent = [...state.groups].reverse().find(g => g.id !== state.final && g.id.startsWith("custom"));
  const target = dropdown(exits(), current?.target || recent?.id || (state.final === "DIRECT" ? state.groups[0].id : "DIRECT"));
  target.id = "destination";
  const fields = [top, examples, protocols, field("出口", target, "按列表顺序匹配，精确的例外规则应排在前面。")];
  showDialog(current ? "编辑分流规则" : "添加分流规则", fields, () => {
    const lines = type.value === "PROTOCOL" ? [protocol.value] : values.value.trim().split(/\r?\n/);
    const count = lines.filter(line => line.trim()).length;
    if (!count || count + state.rules.length - Number(!!current) > 500) {
      $("#error").textContent = count ? "生成器最多编辑 500 条自定义规则。" : "请填写至少一个匹配值。";
      return;
    }
    const added = [];
    for (const [i, line] of lines.entries()) {
      if (!line.trim()) continue;
      try {
        const value = normalize(type.value, line.trim());
        added.push({type:type.value, value, target:target.value});
      } catch (e) {
        $("#error").textContent = "第 " + (i + 1) + " 行 · " + e.message;
        values.focus();
        return;
      }
    }
    const rules = [...state.rules];
    const at = current ? index : rules.length;
    rules.splice(at, current ? 1 : 0, ...added);
    if (commit({...state, rules}, "#rule-" + at)) {
      $("#rule-" + at).scrollIntoView({block:"nearest"});
      if (!current) notify("已添加 " + added.length + " 条分流规则");
    }
  }, current ? "保存" : "添加");
}

$("#close-modal").onclick = $("#cancel").onclick = () => modal.close();
$("#form").oninput = () => { $("#error").textContent = ""; };
$("#add-group").onclick = () => groupDialog();
$("#add-rule").onclick = () => ruleDialog();
$("#lan").onchange = event => commit({...state, lan:event.target.checked});
$("#final").onchange = event => commit({...state, final:event.target.value});
$("#undo").onclick = () => {
  if (historyStack.length) {
    state = historyStack.pop();
    render();
    notify("已撤销上一步");
  }
};
$("#reset").onclick = () => showDialog("恢复默认配置", [
  element("p", "", "保留订阅地址，恢复默认策略和分流，DNS 改为沿用客户端设置。可撤销这次操作。")
], () => commit(initial, "#add-group"), "恢复默认");

$("#copy-config").onclick = async () => {
  try {
    await navigator.clipboard.writeText(file);
    notify("已复制配置文件内容");
  } catch {
    const range = document.createRange();
    range.selectNodeContents($("#code"));
    const selection = window.getSelection();
    selection.removeAllRanges();
    selection.addRange(range);
    notify("已选中配置内容，请手动复制");
  }
};
for (const button of document.querySelectorAll(".download")) {
  button.onclick = () => {
    if (!file) return;
    const url = URL.createObjectURL(new Blob([file], {type:"text/plain;charset=utf-8"}));
    const a = element("a");
    a.href = url;
    a.download = "infin.conf";
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 30000);
    notify("已生成 infin.conf");
  };
}
$("#dns").onchange = event => {
  const mode = event.target.value;
  commit({...state, dns:{mode, address:""}});
  if (!$("#resolvers").hidden) $("#resolver").focus();
};
$("#resolver").oninput = event => {
  state = {...state, dns:{...state.dns, address:event.target.value}};
  renderPreview();
};
render();
const sticky = $(".mobile-actions");
new IntersectionObserver(entries => {
  sticky.hidden = entries[0].isIntersecting || entries[0].boundingClientRect.top < 0;
}, {rootMargin:"0px 0px -90px 0px"}).observe($("#preview"));
