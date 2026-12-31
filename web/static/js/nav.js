(function () {
  "use strict";

  function els() {
    return {
      btn: document.getElementById("btn-app-menu"),
      drawer: document.getElementById("app-drawer"),
      backdrop: document.getElementById("app-drawer-backdrop"),
      closeBtn: document.getElementById("btn-app-drawer-close"),
    };
  }

  function isTypingTarget(el) {
    if (!el) return false;
    const tag = el.tagName;
    return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable === true;
  }

  function isDrawerOpen() {
    const { drawer } = els();
    return Boolean(drawer && drawer.classList.contains("is-open"));
  }

  function openDrawer() {
    const { btn, drawer, backdrop } = els();
    if (!drawer) return;
    drawer.classList.add("is-open");
    drawer.setAttribute("aria-hidden", "false");
    if (backdrop) {
      backdrop.classList.add("is-open");
      backdrop.setAttribute("aria-hidden", "false");
    }
    if (btn) {
      btn.setAttribute("aria-expanded", "true");
    }
  }

  function closeDrawer() {
    const { btn, drawer, backdrop } = els();
    if (!drawer) return;
    drawer.classList.remove("is-open");
    drawer.setAttribute("aria-hidden", "true");
    if (backdrop) {
      backdrop.classList.remove("is-open");
      backdrop.setAttribute("aria-hidden", "true");
    }
    if (btn) {
      btn.setAttribute("aria-expanded", "false");
    }
  }

  function toggleDrawer() {
    if (isDrawerOpen()) {
      closeDrawer();
    } else {
      openDrawer();
    }
  }

  function applyTheme(theme) {
    const t = theme === "paper" ? "paper" : "dark";
    document.documentElement.dataset.theme = t;
    try { localStorage.setItem("mlab_theme", t); } catch {}
    const btn = document.getElementById("btn-theme-toggle");
    if (btn) {
      btn.textContent = t === "paper" ? "🌙 Modo Escuro" : "📜 Papel Quente";
      btn.setAttribute("aria-pressed", String(t === "paper"));
    }
  }

  applyTheme(document.documentElement.dataset.theme || "dark");
  document.addEventListener("click", (ev) => {
    if (ev.target && ev.target.closest("#btn-theme-toggle")) {
      const next = document.documentElement.dataset.theme === "paper" ? "dark" : "paper";
      applyTheme(next);
    }
  });

  window.MandarimNav = {
    openDrawer,
    closeDrawer,
    toggleDrawer,
    isDrawerOpen,
  };

  const studyLink = document.getElementById("nav-study-btn");
  const studyMenu = document.getElementById("study-nav-popover");
  function showStudyMenu(show) {
    if (!studyMenu) return;
    studyMenu.classList.toggle("hidden", !show);
    studyLink.setAttribute("aria-expanded", String(show));
  }
  if (studyMenu) {
    studyLink.setAttribute("aria-controls", studyMenu.id);
    showStudyMenu(false);
  }

  document.addEventListener("click", (e) => {
    const target = e.target;
    if (!target) return;
    if (studyMenu && target.closest("#nav-study-btn") && !e.ctrlKey && !e.metaKey && !e.shiftKey && !e.altKey) {
      e.preventDefault();
      showStudyMenu(studyMenu.classList.contains("hidden"));
      return;
    }
    if (!target.closest("#study-nav-popover")) showStudyMenu(false);
    if (target.closest("#btn-app-menu")) {
      e.preventDefault();
      toggleDrawer();
      return;
    }
    if (target.closest("#btn-app-drawer-close") || target.closest("#app-drawer-backdrop") || target.closest("#app-drawer a")) {
      closeDrawer();
    }
  });

  document.addEventListener("keydown", (e) => {
    if (e.ctrlKey || e.altKey || e.metaKey) return;
    if (document.getElementById("gamepad-menu")?.open) return;
    if (e.key === "Escape" && studyMenu && !studyMenu.classList.contains("hidden")) {
      showStudyMenu(false);
      studyLink.focus();
      return;
    }
    if (studyMenu && !studyMenu.classList.contains("hidden") && e.key === "Tab") return;
    if (e.key === "Tab" && !isTypingTarget(e.target)) {
      e.preventDefault();
      toggleDrawer();
      return;
    }
    if (e.key === "Escape" && isDrawerOpen()) {
      e.preventDefault();
      closeDrawer();
    }
  });
})();
