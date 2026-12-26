"use strict";

(() => {
  const input = $("#subscription");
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
    $("#node-details").open = false;
    $("#node-details").hidden = true;
    $("#node-list").replaceChildren();
    $("#node-summary").textContent = "";
  }
  function updateSource() {
    cancel();
    clearNodes();
    $("#launch-status").textContent = "";
    $("#clear-sub").hidden = !input.value;
    report("");
    input.removeAttribute("aria-invalid");
    let host = "待填写";
    if (input.value.trim()) {
      try { host = InfinHandoff.source(input.value).host; }
      catch { host = "请核对地址"; }
    }
    $("#origin").textContent = host;
  }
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
    input.value = "";
    updateSource();
    input.focus();
  };
  window.addEventListener("pagehide", () => {
    input.value = "";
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
    const {count, format, skipped, nodes} = data;
    $("#node-summary").textContent = format + " · " + count + " 个节点" +
      (count > nodes.length ? "（显示前 " + nodes.length + " 个）" : "");
    const list = $("#node-list");
    for (const node of nodes) {
      const li = element("li");
      li.append(element("span", "", node.name), element("small", "", node.protocol));
      list.append(li);
    }
    $("#node-details").hidden = false;
    report(skipped ? "另有 " + skipped + " 项无法识别。请先核对来源，客户端可能拒绝不完整的订阅。" :
      "预览只显示节点名称和协议。最终以客户端读取结果为准。", !!skipped);
  }
  read.onclick = async () => {
    const source = validateSource();
    if (!source) return;
    cancel();
    clearNodes();
    const current = {controller:new AbortController()};
    task = current;
    current.timeout = setTimeout(() => {
      if (task !== current) return;
      cancel();
      report("预览超时。可直接点「一键导入 infin」，由客户端读取订阅。");
    }, 15000);
    report("正在直接读取 " + source.host + " …");
    read.disabled = true;
    read.textContent = "读取中…";
    try {
      const response = await fetch(source.href, {
        mode:"cors", credentials:"omit", redirect:"error", cache:"no-store",
        referrerPolicy:"no-referrer", signal:current.controller.signal
      });
      const bytes = await receive(response);
      if (task !== current) return;
      const worker = current.worker = new Worker("decoder/worker.js");
      worker.onmessage = event => {
        if (task !== current) return;
        cancel();
        showNodes(event.data);
      };
      worker.onerror = event => {
        event.preventDefault();
        if (task !== current) return;
        cancel();
        report("无法启动预览解析器，可直接交给 infin 读取。");
      };
      worker.postMessage(bytes, [bytes]);
    } catch (error) {
      if (task !== current) return;
      cancel();
      report(error instanceof RangeError ? "订阅超过 4 MiB，请精简后再试。" :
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
  $("#copy-private").onclick = () => {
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
  if (typeof InfinHandoff !== "undefined" && typeof render === "function") {
    render();
    $("#loading").hidden = true;
    const sticky = $(".mobile-actions");
    new IntersectionObserver(entries => {
      sticky.hidden = entries[0].isIntersecting || entries[0].boundingClientRect.top < 0;
    }, {rootMargin:"0px 0px -90px 0px"}).observe($("#preview"));
  }
})();
