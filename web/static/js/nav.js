(function () {
  "use strict";

  function getMenu() {
    return document.getElementById("app-menu-dropdown");
  }

  document.addEventListener("click", (e) => {
    const menu = getMenu();
    if (!menu || !menu.open) return;
    if (!menu.contains(e.target) || e.target.closest(".app-menu-panel a")) {
      menu.open = false;
    }
  });

  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    const menu = getMenu();
    if (menu && menu.open) {
      menu.open = false;
    }
  });
})();
