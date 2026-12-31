"use strict";

const $ = s => document.querySelector(s);
const all = s => [...document.querySelectorAll(s)];
const root = document.documentElement;
const header = $("#header");
const menu = $("#menu");

function setMenu(open) {
  header.classList.toggle("open", open);
  menu.setAttribute("aria-expanded", String(open));
  menu.setAttribute("aria-label", open ? "关闭导航" : "打开导航");
}
menu.addEventListener("click", () => setMenu(!header.classList.contains("open")));
document.addEventListener("click", event => {
  if (!menu.contains(event.target)) setMenu(false);
});
document.addEventListener("keydown", event => {
  if (event.key === "Escape" && header.classList.contains("open")) {
    setMenu(false);
    menu.focus();
  }
});
header.addEventListener("focusout", event => {
  if (event.relatedTarget && !header.contains(event.relatedTarget)) setMenu(false);
});
const links = all('#nav a[href^="#"]').map(a => [a, document.getElementById(a.hash.slice(1))]);
function updateHeader() {
  const cutoff = header.offsetHeight + 45;
  header.classList.toggle("stuck", scrollY > 30);
  const reachedEnd = scrollY + innerHeight > root.scrollHeight - 6;
  const current = reachedEnd ? links.at(-1) : links.filter(([, target]) => target.getBoundingClientRect().top <= cutoff).at(-1);
  for (const [a] of links) {
    if (a === current?.[0]) a.setAttribute("aria-current", "location");
    else a.removeAttribute("aria-current");
  }
}
window.addEventListener("scroll", updateHeader, {passive:true});
window.addEventListener("resize", () => {
  if (innerWidth > 760) setMenu(false);
  updateHeader();
});

function setSelected(key, selected) {
  for (const button of all("[data-" + key + "]")) {
    button.setAttribute("aria-pressed", String(button.dataset[key] === selected));
  }
}

const previews = {
  windows: ["Windows 概览", "查看实时流量、活跃连接和出站模式", 1375, 805],
  phone: ["手机界面示意", "在同一屏查看当前节点与流量曲线", 402, 874],
  tablet: ["平板界面示意", "对照节点列表与活跃连接，核对每个站点的出口", 1180, 820]
};
let device = "windows";
function dark() { return root.dataset.theme === "dark"; }
function showScreen(next) {
  device = next;
  const [title, description, width, height] = previews[device];
  const suffix = dark() ? "-dark" : (device === "windows" ? "-light" : "");
  const image = $("#screen");
  const src = "assets/" + device + suffix + ".png";
  $(".gallery").dataset.screen = device;
  image.width = width;
  image.height = height;
  if (image.getAttribute("src") !== src) image.src = src;
  image.alt = title + "，" + description;
  $("#caption").textContent = title + " · " + description;
  setSelected("device", device);
}
function reflectTheme() {
  const label = dark() ? "切换至浅色模式" : "切换至深色模式";
  $("#theme").title = label;
  $("#theme").setAttribute("aria-label", label);
  $('meta[name="theme-color"]').content = dark() ? "#091b43" : "#d4e8ff";
  showScreen(device);
}
$("#theme").addEventListener("click", () => {
  root.dataset.theme = dark() ? "light" : "dark";
  try { localStorage.setItem("infin-theme", root.dataset.theme); } catch {}
  reflectTheme();
});
all("[data-device]").forEach(button => button.addEventListener("click", () => showScreen(button.dataset.device)));
const viewer = $("#viewer");
$("#zoom").addEventListener("click", () => {
  $("#full-screen").src = $("#screen").src;
  $("#full-screen").alt = $("#screen").alt;
  viewer.showModal();
});
$("#close").addEventListener("click", () => viewer.close());
viewer.addEventListener("click", e => { if (e.target === viewer) viewer.close(); });

// Illustrative paths only. No requests are made to the named example destinations.
const examples = {
  smart: {
    label: "Smart",
    nodes: ["节点 A", "节点 B", "节点 C"],
    ends: ["网页", "视频", "语音"],
    note: "浏览网页、播放视频和语音通话时，Smart 可根据站点与协议分别选路。图中线路仅为示例。"
  },
  rules: {
    label: "规则模式",
    nodes: ["直连", "节点 A", "Smart"],
    ends: ["打印机", "工作站点", "其他站点"],
    note: "规则从上到下依次匹配。这里的打印机通过局域网直连，工作站点固定走节点 A，其他站点交给 Smart。"
  },
  chain: {
    label: "链式代理",
    nodes: ["Smart", "节点 B"],
    ends: [null, "工作站点", null],
    note: "本机先通过 Smart 选出的入口，再经节点 B 访问工作站点。即使入口变化，出口仍是节点 B。"
  }
};
function showMode(name) {
  const data = examples[name];
  $("#map").dataset.scene = name;
  $("#mode-name").textContent = data.label;
  $("#example").textContent = data.note;
  const paths = $("#routes");
  paths.replaceChildren();
  all(".point").forEach((point, i) => {
    point.hidden = !data.nodes[i];
    point.textContent = data.nodes[i] || "";
  });
  all(".dest").forEach((target, i) => {
    target.hidden = !data.ends[i];
    target.querySelector("span").textContent = data.ends[i] || "";
    target.querySelector("use").setAttribute("href", "assets/icons.svg#" + (name === "rules" && !i ? "router" : "globe"));
    if (target.hidden) return;
    const y = 45 + 105 * i;
    const d = name === "chain" ? "M45 150H445" : "M45 150 C139 150 108 " + y + " 225 " + y + " H430";
    for (const type of ["line","pulse"]) {
      const path = document.createElementNS("http://www.w3.org/2000/svg","path");
      path.setAttribute("d", d);
      path.setAttribute("pathLength","100");
      path.setAttribute("class",type);
      if(type === "pulse") path.style.animationDelay = (-i * .7) + "s";
      paths.append(path);
    }
  });
  setSelected("mode", name);
}
all("[data-mode]").forEach(button => button.addEventListener("click", () => showMode(button.dataset.mode)));

// Pinned release links keep packages, platform requirements and checksums in sync.
const project = "https://github.com/allexxex/infin";
const stable = "v0.3.30";
const preview = "ios-v0.3.30-r1";
const docs = project + "/blob/" + stable + "/";
const downloads = project + "/releases/download/";
const packages = {
  win: {
    name: "Windows x64",
    text: "支持 Windows 10 22H2 和 Windows 11，需要 WebView2。免安装版请完整解压后打开 infin.exe。两个包均未签名。",
    guide: "docs/Windows.md",
    files: [["免安装 ZIP","infin-0.3.30-windows-x64-portable.zip"],["安装版 MSI","infin-0.3.30-windows-x64.msi"]]
  },
  mac: {
    name: "macOS 13 及以上",
    text: "通用版适用于 Apple 芯片和 Intel 机型。解压后将 infin.app 移入「应用程序」。应用采用临时签名，未经 Apple 公证。",
    guide: "platforms/desktop/macos/README.md",
    files: [["通用版 ZIP","infin-0.3.30-macos-universal.zip"]]
  },
  android: {
    name: "Android 10 及以上",
    text: "不确定设备架构时请选择通用 APK。0.3.17 起的官方版可直接覆盖安装。更早版本请先查看签名迁移说明并导出备份。",
    guide: "platforms/android/README.md",
    files: [["通用 APK","infin-android-universal-preview.apk"],["ARM64 APK","infin-android-arm64-v8a-preview.apk"]]
  },
  linux: {
    name: "Linux 桌面试用版",
    text: "选择对应处理器架构的压缩包，解压到独立、可写的目录，并保留配套程序。命令行版本可在发布页下载。",
    guide: "docs/Linux桌面使用.md",
    files: [["AMD64","infin-desktop-linux-amd64.tar.gz"],["ARM64","infin-desktop-linux-arm64.tar.gz"],["ARMv7","infin-desktop-linux-armv7.tar.gz"]]
  },
  router: {
    name: "OpenWrt 24.10",
    text: "适用于使用 opkg 的路由器。安装管理包后，按设备架构和使用场景配齐内核与策略程序，按指南启动服务。",
    guide: "platforms/openwrt/README.md",
    files: [["管理包 IPK","infin-router_0.3.30-1_all.ipk"],["内核与组件",project + "/releases/tag/" + stable]]
  },
  ios: {
    name: "iOS、iPadOS 与 tvOS 预览版",
    text: "0.3.30 R1 适用于系统版本 17 及以上。IPA 未签名，需自行签名应用和 VPN 扩展。此预览版尚未经过真机验证。",
    guide: "docs/ios-0.3.30-r1.md",
    files: [["查看预览版发布页",project + "/releases/tag/" + preview]]
  }
};
function external(label, href, css) {
  const link = document.createElement("a");
  link.className = css;
  link.href = href;
  link.textContent = label;
  link.target = "_blank";
  link.rel = "noopener noreferrer";
  return link;
}
function showPackage(key) {
  const data = packages[key];
  const folder = downloads + (key === "ios" ? preview : stable) + "/";
  const info = document.createElement("div");
  const title = document.createElement("h3");
  const text = document.createElement("p");
  title.textContent = data.name;
  text.textContent = data.text;
  info.append(title, text, external(key === "ios" ? "签名与安装说明" : "安装与使用指南", docs + data.guide, "more"));
  const actions = document.createElement("div");
  actions.className = "pack-actions";
  data.files.forEach(([label,file],i) => {
    const url = file.startsWith("https:") ? file : folder + file;
    actions.append(external(label, url, "button " + (i ? "secondary" : "primary")));
  });
  $("#package").replaceChildren(info, actions);
  $("#checksum").href = folder + "SHA256SUMS.txt";
  setSelected("select",key);
}
all("[data-select],[data-os]").forEach(item => item.addEventListener("click", () => {
  showPackage(item.dataset.select || item.dataset.os);
}));
function defaultPlatform() {
  const ua = navigator.userAgent;
  if (/Android/i.test(ua)) return "android";
  if (/iPhone|iPod|iPad/i.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1)) return "ios";
  if (/Macintosh/.test(ua)) return "mac";
  if (/Linux/.test(ua)) return "linux";
  return "win";
}
reflectTheme();
showMode("smart");
showPackage(defaultPlatform());
updateHeader();

