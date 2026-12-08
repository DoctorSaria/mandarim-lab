(function () {
  "use strict";

  function initPad(root) {
    if (!root || root.dataset.padReady === "1") return;
    root.dataset.padReady = "1";

    const canvas = root.querySelector(".js-pad-canvas");
    const guide = root.querySelector(".js-pad-guide");
    if (!canvas) return;

    const ctx = canvas.getContext("2d");
    const dpr = Math.max(1, window.devicePixelRatio || 1);
    const size = Number(root.dataset.size || 220);
    canvas.width = size * dpr;
    canvas.height = size * dpr;
    canvas.style.width = `${size}px`;
    canvas.style.height = `${size}px`;
    ctx.scale(dpr, dpr);
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    ctx.strokeStyle = "#fbbf24";
    ctx.lineWidth = 8;

    const strokesHistory = [];
    let currentStroke = null;
    let drawing = false;
    let animTimer = null;

    function redraw() {
      ctx.clearRect(0, 0, size, size);
      for (const pts of strokesHistory) {
        if (pts.length === 0) continue;
        ctx.beginPath();
        ctx.moveTo(pts[0].x, pts[0].y);
        for (let i = 1; i < pts.length; i++) {
          ctx.lineTo(pts[i].x, pts[i].y);
        }
        if (pts.length === 1) {
          ctx.lineTo(pts[0].x + 0.1, pts[0].y + 0.1);
        }
        ctx.stroke();
      }
    }

    function ptFromEvent(e) {
      const rect = canvas.getBoundingClientRect();
      return {
        x: Math.max(0, Math.min(size, ((e.clientX - rect.left) / rect.width) * size)),
        y: Math.max(0, Math.min(size, ((e.clientY - rect.top) / rect.height) * size)),
      };
    }

    canvas.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      canvas.setPointerCapture?.(e.pointerId);
      drawing = true;
      currentStroke = [ptFromEvent(e)];
      strokesHistory.push(currentStroke);
      redraw();
    });

    canvas.addEventListener("pointermove", (e) => {
      if (!drawing || !currentStroke) return;
      e.preventDefault();
      currentStroke.push(ptFromEvent(e));
      redraw();
    });

    function finishStroke() {
      drawing = false;
      currentStroke = null;
    }

    canvas.addEventListener("pointerup", finishStroke);
    canvas.addEventListener("pointercancel", finishStroke);

    root.querySelector(".js-pad-clear")?.addEventListener("click", () => {
      strokesHistory.length = 0;
      redraw();
    });

    root.querySelector(".js-pad-undo")?.addEventListener("click", () => {
      strokesHistory.pop();
      redraw();
    });

    const guideBtn = root.querySelector(".js-pad-toggle-guide");
    guideBtn?.addEventListener("click", () => {
      if (!guide) return;
      const nextHidden = !guide.classList.contains("is-hidden-guide");
      guide.classList.toggle("is-hidden-guide", nextHidden);
      guide.style.opacity = nextHidden ? "0.06" : "0.35";
      guideBtn.textContent = nextHidden ? "👁 Mostrar Guia" : "👁 Ocultar Guia";
    });

    const animBtn = root.querySelector(".js-pad-animate");
    animBtn?.addEventListener("click", () => {
      if (!guide) return;
      clearInterval(animTimer);
      guide.classList.remove("is-hidden-guide");
      guide.style.opacity = "0.95";
      const paths = Array.from(guide.querySelectorAll("path[data-stroke]"));
      if (paths.length === 0) return;
      for (const p of paths) {
        p.setAttribute("fill", "#334155");
        p.setAttribute("opacity", "0.35");
      }
      let idx = 0;
      const step = () => {
        if (idx >= paths.length) {
          clearInterval(animTimer);
          setTimeout(() => {
            if (!guide.classList.contains("is-hidden-guide")) {
              guide.style.opacity = "0.35";
            }
          }, 900);
          return;
        }
        paths[idx].setAttribute("fill", "#fbbf24");
        paths[idx].setAttribute("opacity", "1");
        if (idx > 0) {
          paths[idx - 1].setAttribute("fill", "#93c5fd");
          paths[idx - 1].setAttribute("opacity", "0.85");
        }
        idx++;
      };
      step();
      animTimer = setInterval(step, 520);
    });
  }

  function scanWritingPads() {
    for (const el of document.querySelectorAll("[data-writing-pad]")) {
      initPad(el);
    }
  }

  document.addEventListener("DOMContentLoaded", scanWritingPads);
  document.body?.addEventListener("htmx:afterSwap", scanWritingPads);
})();
