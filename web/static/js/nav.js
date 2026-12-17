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

  window.MandarimNav = {
    openDrawer,
    closeDrawer,
    toggleDrawer,
    isDrawerOpen,
  };

  document.addEventListener("click", (e) => {
    const target = e.target;
    if (!target) return;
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
