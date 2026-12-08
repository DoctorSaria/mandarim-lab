import { escapeHTML } from "./config.js";

export function mountWritingPad(containerEl, strokesArray = [], literalFallback = "") {
  if (!containerEl) return;
  const strokes = Array.isArray(strokesArray) ? strokesArray : [];
  const size = 210;

  containerEl.innerHTML = `
    <div class="pwa-pad-wrap">
      <div class="pwa-pad-stage" style="width:${size}px;height:${size}px;">
        ${
          strokes.length > 0
            ? `<svg class="pwa-pad-guide" viewBox="0 0 1024 1024">
                 <line x1="0" y1="512" x2="1024" y2="512" stroke="#334155" stroke-dasharray="18 18" stroke-width="6"/>
                 <line x1="512" y1="0" x2="512" y2="1024" stroke="#334155" stroke-dasharray="18 18" stroke-width="6"/>
                 <g transform="scale(1, -1) translate(0, -900)">
                   ${strokes.map((d, i) => `<path data-stroke="${i}" d="${escapeHTML(d)}" fill="#94a3b8" opacity="0.85"></path>`).join("")}
                 </g>
               </svg>`
            : `<div class="pwa-pad-fallback">${escapeHTML(literalFallback)}</div>`
        }
        <canvas class="pwa-pad-canvas"></canvas>
      </div>
      <div style="display:flex; gap:6px; flex-wrap:wrap; justify-content:center; margin-top:8px;">
        ${strokes.length > 0 ? `<button type="button" class="btn btn-ghost btn-sm" data-pad="animate">▶ Traços</button>` : ""}
        <button type="button" class="btn btn-ghost btn-sm" data-pad="guide">👁 Ocultar Guia</button>
        <button type="button" class="btn btn-ghost btn-sm" data-pad="undo">↩</button>
        <button type="button" class="btn btn-ghost btn-sm" data-pad="clear">Limpar</button>
      </div>
    </div>
  `;

  const canvas = containerEl.querySelector(".pwa-pad-canvas");
  const guide = containerEl.querySelector(".pwa-pad-guide");
  if (!canvas) return;

  const ctx = canvas.getContext("2d");
  const dpr = Math.max(1, window.devicePixelRatio || 1);
  canvas.width = size * dpr;
  canvas.height = size * dpr;
  canvas.style.width = `${size}px`;
  canvas.style.height = `${size}px`;
  ctx.scale(dpr, dpr);
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  ctx.strokeStyle = "#fbbf24";
  ctx.lineWidth = 8;

  const history = [];
  let activeStroke = null;
  let drawing = false;
  let animTimer = null;

  function redraw() {
    ctx.clearRect(0, 0, size, size);
    for (const pts of history) {
      if (!pts.length) continue;
      ctx.beginPath();
      ctx.moveTo(pts[0].x, pts[0].y);
      for (let i = 1; i < pts.length; i++) ctx.lineTo(pts[i].x, pts[i].y);
      if (pts.length === 1) ctx.lineTo(pts[0].x + 0.1, pts[0].y + 0.1);
      ctx.stroke();
    }
  }

  function pointFor(e) {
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
    activeStroke = [pointFor(e)];
    history.push(activeStroke);
    redraw();
  });

  canvas.addEventListener("pointermove", (e) => {
    if (!drawing || !activeStroke) return;
    e.preventDefault();
    activeStroke.push(pointFor(e));
    redraw();
  });

  const end = () => {
    drawing = false;
    activeStroke = null;
  };
  canvas.addEventListener("pointerup", end);
  canvas.addEventListener("pointercancel", end);

  containerEl.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-pad]");
    if (!btn) return;
    const cmd = btn.dataset.pad;
    if (cmd === "clear") {
      history.length = 0;
      redraw();
    } else if (cmd === "undo") {
      history.pop();
      redraw();
    } else if (cmd === "guide" && guide) {
      const hide = guide.dataset.hidden !== "1";
      guide.dataset.hidden = hide ? "1" : "0";
      guide.style.opacity = hide ? "0.06" : "0.35";
      btn.textContent = hide ? "👁 Mostrar Guia" : "👁 Ocultar Guia";
    } else if (cmd === "animate" && guide) {
      clearInterval(animTimer);
      guide.dataset.hidden = "0";
      guide.style.opacity = "0.95";
      const paths = Array.from(guide.querySelectorAll("path[data-stroke]"));
      for (const p of paths) {
        p.setAttribute("fill", "#334155");
        p.setAttribute("opacity", "0.35");
      }
      let idx = 0;
      const step = () => {
        if (idx >= paths.length) {
          clearInterval(animTimer);
          setTimeout(() => {
            if (guide.dataset.hidden !== "1") guide.style.opacity = "0.35";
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
    }
  });
}
