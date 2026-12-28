(function () {
  "use strict";

  var root = document.documentElement;
  var media = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
  var toggle = document.getElementById("theme-toggle");

  function store(key, value) {
    try {
      if (value === null) localStorage.removeItem(key);
      else localStorage.setItem(key, value);
    } catch (error) {}
  }

  function effectiveTheme() {
    var attr = root.getAttribute("data-bb-theme");
    if (attr === "light" || attr === "dark") return attr;
    return media && media.matches ? "dark" : "light";
  }

  function applyTheme(theme, persist) {
    root.setAttribute("data-bb-theme", theme);
    if (persist) store("bb-theme", theme);
    if (toggle) {
      var next = theme === "dark" ? "light" : "dark";
      toggle.setAttribute("aria-label", "Switch to " + next + " theme");
      toggle.setAttribute("title", "Switch to " + next + " theme");
      toggle.dataset.themeState = theme;
    }
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute("content", theme === "dark" ? "#14181c" : "#f8f5f2");
  }

  applyTheme(effectiveTheme(), false);
  if (toggle) {
    toggle.addEventListener("click", function () {
      applyTheme(effectiveTheme() === "dark" ? "light" : "dark", true);
    });
  }
  if (media && media.addEventListener) {
    media.addEventListener("change", function () {
      if (!root.hasAttribute("data-bb-theme")) applyTheme(effectiveTheme(), false);
    });
  }

  document.querySelectorAll(".code").forEach(function (block) {
    var btn = block.querySelector(".copy");
    if (!btn) return;
    btn.addEventListener("click", function () {
      var pre = block.querySelector("pre");
      navigator.clipboard.writeText(pre.innerText).then(function () {
        btn.textContent = "copied";
        setTimeout(function () { btn.textContent = "copy"; }, 1200);
      });
    });
  });

  var menu = document.querySelector(".menu-btn");
  if (menu) {
    menu.addEventListener("click", function () {
      var open = document.body.classList.toggle("nav-open");
      menu.setAttribute("aria-expanded", open ? "true" : "false");
    });
    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape" && document.body.classList.contains("nav-open")) {
        document.body.classList.remove("nav-open");
        menu.setAttribute("aria-expanded", "false");
      }
    });
  }
})();
