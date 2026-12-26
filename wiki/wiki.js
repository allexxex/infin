"use strict";
const $ = selector => document.querySelector(selector);
const all = selector => [...document.querySelectorAll(selector)];
const root = document.documentElement;
const theme = $("#theme");
const toc = $("#contents");
const toggle = $(".mobile-nav");
const field = $("#filter");
const mobile = matchMedia("(max-width:800px)");

function updateTheme() {
  const dark = root.dataset.theme === "dark";
  const label = dark ? "切换至浅色模式" : "切换至深色模式";
  theme.setAttribute("aria-label", label);
  theme.title = label;
  $('meta[name="theme-color"]').content = dark ? "#0b1428" : "#ffffff";
}
theme.addEventListener("click", () => {
  root.dataset.theme = root.dataset.theme === "dark" ? "light" : "dark";
  try { localStorage.setItem("infin-theme", root.dataset.theme); } catch {}
  updateTheme();
});
updateTheme();

const chapters = all(".chapters a").map(link => {
  const section = document.getElementById(link.hash.slice(1));
  const body = section.textContent.replace(/\s+/g," ").trim();
  return { link, section, body, title:link.textContent };
});

function showMenu(open) {
  toggle.setAttribute("aria-expanded", String(open));
  toc.classList.toggle("visible", open);
}
toggle.addEventListener("click", () => showMenu(!toc.classList.contains("visible")));
mobile.addEventListener("change", () => showMenu(false));
document.addEventListener("click", event => {
  if ((!toc.contains(event.target) && !toggle.contains(event.target)) || event.target.closest(".chapters a")) showMenu(false);
});
document.addEventListener("focusin", event => {
  if (!toc.contains(event.target) && !toggle.contains(event.target)) showMenu(false);
});

function search() {
  const query = field.value.trim().toLowerCase();
  let count = 0;
  for (const {link, body, title} of chapters) {
    const pos = body.toLowerCase().indexOf(query);
    link.hidden = pos < 0;
    link.textContent = title;
    if (pos < 0) continue;
    count++;
    if (query && pos >= title.length) {
      const snippet = document.createElement("small");
      const start = Math.max(title.length, pos - 9);
      snippet.textContent = (start > title.length ? "…" : "") + body.slice(start,pos+query.length+17) + (pos+query.length+17 < body.length ? "…" : "");
      link.append(snippet);
    }
  }
  all(".nav-group").forEach(group => group.hidden = !!query);
  $("#results").textContent = query ? (count ? "匹配 " + count + " 个章节" : "没有匹配章节，请换个关键词。") : "";
}
field.addEventListener("input", search);
field.addEventListener("keydown", e => {
  if (e.key === "Enter" && !e.isComposing) {
    e.preventDefault();
    chapters.find(c => !c.link.hidden)?.link.click();
  }
});
document.addEventListener("keydown", e => {
  if (e.isComposing || e.metaKey || e.ctrlKey || e.altKey) return;
  if (e.key === "/" && e.target !== field) {
    e.preventDefault();
    if (mobile.matches) showMenu(true);
    field.focus();
    field.select();
  }
  if (e.key === "Escape") {
    if (field.value && e.target === field) {
      field.value = "";
      search();
    } else if (mobile.matches && toc.classList.contains("visible")) {
      showMenu(false);
      toggle.focus();
    } else field.blur();
  }
});
toc.addEventListener("click", e => {
  if (e.target.closest(".chapters a") && field.value) {
    field.value = "";
    search();
  }
});
let current;
function syncChapter() {
  const offset = $("header").offsetHeight + 60;
  let selected = chapters[0];
  for (const c of chapters) if (c.section.getBoundingClientRect().top <= offset) selected = c;
  if (innerHeight + scrollY >= root.scrollHeight - 3) selected = chapters.at(-1);
  if (current === selected) return;
  current?.link.removeAttribute("aria-current");
  current = selected;
  current.link.setAttribute("aria-current", "location");
}
window.addEventListener("scroll", syncChapter, {passive:true});
window.addEventListener("resize", syncChapter);

let timer;
function feedback(text) {
  clearTimeout(timer);
  $("#feedback").textContent = text;
  timer = setTimeout(() => { $("#feedback").textContent = ""; }, 2600);
}
for (const button of all(".copy")) {
  const sample = button.closest("figure");
  const code = sample.querySelector("code");
  const filename = sample.querySelector("a[download]").download;
  button.hidden = false;
  button.setAttribute("aria-label", "复制 " + filename);
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(code.textContent);
      feedback("已复制 " + filename);
    } catch {
      const selection = getSelection();
      const range = document.createRange();
      range.selectNodeContents(code);
      selection.removeAllRanges();
      selection.addRange(range);
      feedback("已选中配置，请使用系统复制命令。");
    }
  });
}

// Only walk the supplied sample's literal domain rules. No DNS or external lookups.
const rules = all("#sample-domains .line").map(row => {
  const [kind, value, target] = row.textContent.split(",");
  return {row,kind,value,target:kind === "FINAL" ? value : target};
});
const hosts = all(".try button");
const labels = { DIRECT:"直连", REJECT:"拒绝连接", Smart:"由 Smart 自动选路", Manual:"使用 Manual 组手选的线路" };
function demonstrate(button) {
  const host = button.textContent;
  const selected = rules.find(({kind,value}) =>
    (kind === "DOMAIN" && host === value) ||
    (kind === "DOMAIN-SUFFIX" && (host === value || host.endsWith("." + value))) ||
    kind === "FINAL");
  hosts.forEach(item => item.setAttribute("aria-pressed", String(item === button)));
  rules.forEach(({row}) => row.classList.toggle("matched",row === selected.row));
  $(".try output").textContent = host + " 命中 " + selected.row.textContent + "，" + labels[selected.target] + "。";
}
hosts.forEach(button => button.addEventListener("click", () => demonstrate(button)));
demonstrate(hosts[0]);
$(".try").hidden = false;
$(".search").hidden = false;
root.classList.add("ready");
syncChapter();
