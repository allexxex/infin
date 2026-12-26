"use strict";
(() => {
  const root = document.documentElement;
  try { if (localStorage.getItem("infin-theme") === "dark") root.dataset.theme = "dark"; } catch {}
  document.addEventListener("DOMContentLoaded", () => {
    const button = document.getElementById("theme");
    function update() {
      const dark = root.dataset.theme === "dark";
      const label = dark ? "切换至浅色模式" : "切换至深色模式";
      button.setAttribute("aria-label", label);
      button.title = label;
      document.querySelector('meta[name="theme-color"]').content = dark ? "#0b1428" : "#ffffff";
    }
    button.addEventListener("click", () => {
      root.dataset.theme = root.dataset.theme === "dark" ? "light" : "dark";
      try { localStorage.setItem("infin-theme", root.dataset.theme); } catch {}
      update();
    });
    update();
  });
})();
