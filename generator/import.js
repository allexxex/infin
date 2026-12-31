"use strict";

(() => {
  const input = $("#subscription");
  const text = $("#sub-text");
  const picker = $("#sub-file");
  const urlHint = $("#sub-note").textContent;
  const privacy = $(".privacy span");
  const urlPrivacy = privacy.textContent;
  let local = false;
  let previewed = false;
  let generation = 0;
  const read = $("#read-sub");
  const status = $("#sub-status");
  const maximum = 4 * 1024 * 1024;
  let task;
  function cancel() {
    if (!task) return;
    clearTimeout(task.timeout);
    task.controller.abort();
    task.worker?.terminate();
    task = null;
    read.disabled = false;
    read.textContent = "解析预览";
  }
  function report(message, invalid = false) {
    status.textContent = message;
    status.classList.toggle("invalid", invalid);
  }
  function clearNodes() {
    previewed = false;
    $("#node-details").open = false;
    $("#node-details").hidden = true;
    $("#node-list").replaceChildren();
    $("#node-summary").textContent = "";
  }
  function updateSource() {
    generation++;
    cancel();
    clearNodes();
    $("#launch-status").textContent = "";
    const current = local ? text : input;
    $("#clear-sub").hidden = !current.value;
    report("");
    current.removeAttribute("aria-invalid");
    if (local) {
      $("#origin").textContent = text.value.trim() ? "本地原文" : "待粘贴";
      return;
    }
    let host = "待填写";
    if (input.value.trim()) {
      try { host = InfinHandoff.source(input.value).host; }
      catch { host = "请核对地址"; }
    }
    $("#origin").textContent = host;
  }
  function setMode(useText) {
    local = useText;
    $("#mode-text").setAttribute("aria-pressed", String(local));
    $("#mode-url").setAttribute("aria-pressed", String(!local));
    $(".sub-input").classList.toggle("local", local);
    input.hidden = $("#compat").hidden = $(".version-tip").hidden = local;
    text.hidden = $("#pick-file").hidden = $("#raw-guide").hidden = !local;
    $("#sub-note").textContent = local ?
      "支持 Clash YAML、sing-box JSON、3X-UI / Xray、Base64 和分享链接。原文仅在本机解析，最大 4 MiB。" : urlHint;
    for (const label of document.querySelectorAll(".launch span"))
      label.textContent = local ? "保存订阅文件" : "一键导入 infin";
    $(".launch .i").classList.toggle("line", local);
    $(".launch .i use").setAttribute("href", local ? "#download" : "../assets/icons.svg#route");
    privacy.textContent = local ? "订阅文件含节点凭据，请妥善保管。" : urlPrivacy;
    updateSource();
    (local ? text : input).focus({preventScroll:true});
  }
  $("#mode-url").onclick = () => setMode(false);
  $("#mode-text").onclick = () => setMode(true);
  text.addEventListener("input", updateSource);
  // Catch multiline data before a single-line input discards its line breaks.
  input.addEventListener("paste", event => {
    const data = event.clipboardData?.getData("text/plain");
    if (!data) return;
    const value = data.trim();
    if (!/[\r\n]/.test(value) && /^(?:https?|sub):/i.test(value)) return;
    if (!/[\r\n]/.test(value) && !/^(?:[\[{]|(?:proxies|proxy-providers)\s*:|[\w+-]+:\/\/|[\w+/-]{32,}={0,2}$)/i.test(value)) return;
    event.preventDefault();
    if (data.length > maximum) {
      cancel();
      clearNodes();
      return report("原文超过 4 MiB，请精简后再试。", true);
    }
    text.value = data;
    setMode(true);
  });
  $("#pick-file").onclick = () => picker.click();
  picker.onchange = async () => {
    const selected = picker.files[0];
    picker.value = "";
    if (!local || !selected) return;
    updateSource();
    const revision = generation;
    if (!selected.size || selected.size > maximum) return report("请选择不超过 4 MiB 的非空文件。", true);
    try {
      const bytes = await selected.arrayBuffer();
      if (revision !== generation) return;
      text.value = new TextDecoder("utf-8", {fatal:true}).decode(bytes);
      updateSource();
      preview();
    } catch {
      if (revision === generation) report("无法打开文件，请检查 UTF-8 编码。", true);
    }
  };
  function validateSource() {
    try {
      const source = InfinHandoff.source(input.value);
      input.removeAttribute("aria-invalid");
      return source;
    } catch (e) {
      input.setAttribute("aria-invalid", "true");
      report(e.message, true);
      input.focus();
      input.scrollIntoView({block:"center"});
      return null;
    }
  }
  input.addEventListener("input", updateSource);
  input.addEventListener("blur", () => {
    if (!input.value.trim()) return;
    try { InfinHandoff.source(input.value); }
    catch (e) { input.setAttribute("aria-invalid", "true"); report(e.message, true); }
  });
  $("#clear-sub").onclick = () => {
    const current = local ? text : input;
    current.value = "";
    updateSource();
    current.focus();
  };
  window.addEventListener("pagehide", () => {
    input.value = text.value = picker.value = "";
    if (modal.open) modal.close();
    updateSource();
  });
  updateSource();

  // Optional preview only. Do not proxy requests, send cookies, follow
  // redirects, or display untrusted response text in error messages.
  async function receive(response) {
    if (!response.ok || !response.body) throw new Error();
    if (Number(response.headers.get("content-length")) > maximum) throw new RangeError();
    const reader = response.body.getReader();
    const chunks = [];
    let total = 0;
    while (true) {
      const {done, value} = await reader.read();
      if (done) break;
      total += value.byteLength;
      if (total > maximum) throw new RangeError();
      chunks.push(value);
    }
    return new Blob(chunks).arrayBuffer();
  }
  function showNodes(data) {
    if (data.error) return report(data.error, true);
    const {count, format, skipped, ignored, nodes} = data;
    previewed = true;
    $("#node-summary").textContent = format + " · " + count + " 个节点" +
      (ignored ? " · 忽略 " + ignored + " 项非节点内容" : "") +
      (count > nodes.length ? "（显示前 " + nodes.length + " 个）" : "");
    const list = $("#node-list");
    for (const node of nodes) {
      const li = element("li");
      li.append(element("span", "", node.name), element("small", "", node.protocol));
      list.append(li);
    }
    $("#node-details").hidden = false;
    if (local) $("#origin").textContent = format + " · " + count + " 个节点";
    report(skipped ? "另有 " + skipped + " 项无法识别。请先核对来源，客户端可能拒绝不完整的订阅。" :
      local ? "解析完成。展开可查看节点名称和协议，保存时将保留原文。" :
      "预览只显示节点名称和协议。最终以客户端读取结果为准。", !!skipped);
  }
  read.onclick = () => preview();
  async function preview(save = false) {
    const source = local ? null : validateSource();
    if (!local && !source) return;
    if (local && !text.value.trim()) {
      text.focus();
      return report("请先粘贴订阅原文或选择本地文件。", true);
    }
    cancel();
    clearNodes();
    const current = {controller:new AbortController()};
    task = current;
    current.timeout = setTimeout(() => {
      if (task !== current) return;
      cancel();
      report(local ? "本地解析超时，请精简订阅后重试。" : "预览超时。可直接点「一键导入 infin」，由客户端读取订阅。");
    }, 15000);
    report(local ? "正在本地解析…" : "正在直接读取 " + source.host + " …");
    read.disabled = true;
    read.textContent = "读取中…";
    try {
      if (local && text.value.length > maximum) throw new RangeError();
      const bytes = local ? new TextEncoder().encode(text.value).buffer : await receive(await fetch(source.href, {
        mode:"cors", credentials:"omit", redirect:"error", cache:"no-store",
        referrerPolicy:"no-referrer", signal:current.controller.signal
      }));
      if (task !== current) return;
      if (bytes.byteLength > maximum) throw new RangeError();
      const worker = current.worker = new Worker("decoder/worker.js?v=3");
      worker.onmessage = event => {
        if (task !== current) return;
        cancel();
        showNodes(event.data);
        if (save && local && previewed) saveSubscription();
      };
      worker.onerror = event => {
        event.preventDefault();
        if (task !== current) return;
        cancel();
        report(local ? "无法启动本地解析器，请刷新重试。" : "无法启动预览解析器，可直接交给 infin 读取。", true);
      };
      worker.postMessage(bytes, [bytes]);
    } catch (error) {
      if (task !== current) return;
      cancel();
      report(error instanceof RangeError ? "订阅超过 4 MiB，请精简后再试。" :
        local ? "本地解析失败，请检查原文或刷新重试。" :
        "浏览器未能读取订阅。订阅方可能限制跨域请求或重定向，你仍可点「一键导入 infin」由客户端读取。");
    }
  };
  function generate() {
      const source = validateSource();
      if (!source) return;
      if (!file) {
        $("#resolver").focus();
        $("#resolver").scrollIntoView({block:"center"});
        return;
      }
      const result = $("#launch-status");
      try { return InfinHandoff.link(source.href, file); }
      catch (e) {
        result.textContent = e.message;
        result.scrollIntoView({block:"center"});
      }
  }
  function saveSubscription() {
    if (!local) return;
    if (!previewed) return preview(true);
    const revision = generation;
    showDialog("保存订阅文件", [
      element("p", "", "infin-subscription.txt 将包含完整原文和节点凭据。仅在自己的设备上保存，导入后请妥善处理文件。"),
      element("p", "", "在 infin 的「订阅 → 添加订阅 → 文件导入」中打开文件。策略和 DNS 另存为 infin.conf。")
    ], () => {
      modal.close();
      if (!local || !previewed || revision !== generation) return;
      const url = URL.createObjectURL(new Blob([text.value], {type:"text/plain;charset=utf-8"}));
      const a = element("a");
      a.href = url;
      a.download = "infin-subscription.txt";
      document.body.append(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 30000);
      notify("请在 infin 的「订阅 → 添加订阅 → 文件导入」中打开文件");
    }, "确认保存");
  }
  $("#copy-private").onclick = () => {
    if (local) return;
    if (!generate()) return;
    showDialog("复制私人导入链接", [
      element("p", "", "链接含完整订阅地址和配置，可能被剪贴板历史或同步功能保留。仅粘贴到自己的 infin，请勿发送给他人。")
    ], async () => {
      const uri = generate();
      if (!uri) { modal.close(); return; }
      try {
        await navigator.clipboard.writeText(uri);
        modal.close();
        notify("已复制，请在 infin 的「网页导入」中粘贴");
      } catch {
        $("#error").textContent = "浏览器不允许复制，请使用网页唤起。";
      }
    }, "确认复制");
  };
  for (const button of document.querySelectorAll(".launch")) {
    button.onclick = () => {
      if (local) return saveSubscription();
      const uri = generate();
      if (!uri) return;
      const result = $("#launch-status");
      cancel();
      if (status.textContent.startsWith("正在直接读取")) report("");
      result.textContent = "请在 infin 核对订阅来源、节点、分流和 DNS，再确认导入。没有弹出窗口时，请检查下方的版本与唤起设置。";
      // The OS, not the page, controls the selected protocol handler.
      // No persistent link in the page or local storage, no automatic clipboard write.
      window.location.assign(uri);
    };
  }
  // Reveal the editor only after both policy controls and the handoff are ready.
  if (typeof InfinHandoff !== "undefined" && typeof InfinCodec !== "undefined" && typeof render === "function") {
    render();
    $("#loading").hidden = true;
    const sticky = $(".mobile-actions");
    new IntersectionObserver(entries => {
      sticky.hidden = entries[0].isIntersecting || entries[0].boundingClientRect.top < 0;
    }, {rootMargin:"0px 0px -90px 0px"}).observe($("#preview"));
  }
})();
