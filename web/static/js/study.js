(function () {
  "use strict";

  window.__mlabCardShownAt = Date.now();
  let strokeAnimTimer = null;

  function revealAnswer() {
    const back = document.getElementById("card-back");
    const revealBar = document.getElementById("reveal-bar");
    if (!back) return;
    back.classList.remove("hidden");
    if (revealBar) revealBar.classList.add("hidden");
    playCardAudio();
  }

  function playCardAudio() {
    const audio = document.getElementById("card-audio");
    if (!audio) return;
    try {
      audio.currentTime = 0;
      const p = audio.play();
      if (p && typeof p.catch === "function") {
        p.catch(() => {});
      }
    } catch {
      // Ignore autoplay blocks
    }
  }

  function syncReviewDurations() {
    const elapsed = Math.max(0, Date.now() - (window.__mlabCardShownAt || Date.now()));
    const inputs = document.querySelectorAll(".js-duration-ms");
    for (const inp of inputs) {
      inp.value = String(elapsed);
    }
  }

  function animateStrokes(svgId) {
    const svg = document.getElementById(svgId);
    if (!svg) return;
    clearInterval(strokeAnimTimer);

    const paths = Array.from(svg.querySelectorAll("path[data-stroke]"));
    if (paths.length === 0) return;

    for (const p of paths) {
      p.setAttribute("fill", "#334155");
      p.setAttribute("opacity", "0.35");
    }

    let idx = 0;
    const step = () => {
      if (idx >= paths.length) {
        clearInterval(strokeAnimTimer);
        return;
      }
      paths[idx].setAttribute("fill", "#fbbf24");
      paths[idx].setAttribute("opacity", "1");
      if (idx > 0) {
        paths[idx - 1].setAttribute("fill", "#f8fafc");
        paths[idx - 1].setAttribute("opacity", "0.9");
      }
      idx++;
    };
    step();
    strokeAnimTimer = setInterval(step, 520);
  }

  window.MandarimStudy = {
    revealAnswer,
    playCardAudio,
    animateStrokes,
  };

  document.addEventListener("click", (e) => {
    const revealBtn = e.target.closest("#btn-show-answer");
    if (revealBtn) {
      revealAnswer();
      return;
    }
    const audioBtn = e.target.closest("[data-play-audio]");
    if (audioBtn) {
      playCardAudio();
      return;
    }
    const animBtn = e.target.closest("[data-animate-svg]");
    if (animBtn) {
      animateStrokes(animBtn.dataset.animateSvg);
    }
  });

  document.addEventListener("keydown", (e) => {
    const stage = document.getElementById("study-stage");
    if (!stage) return;
    const tag = (e.target && e.target.tagName) || "";
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;

    const back = document.getElementById("card-back");
    const isRevealed = back && !back.classList.contains("hidden");

    if (e.code === "Space" || e.code === "Enter") {
      if (!isRevealed) {
        e.preventDefault();
        revealAnswer();
      }
      return;
    }

    if (e.key === "r" || e.key === "R") {
      e.preventDefault();
      playCardAudio();
      return;
    }

    if (isRevealed && ["1", "2", "3", "4"].includes(e.key)) {
      const btn = document.getElementById(`rate-btn-${e.key}`);
      if (btn) {
        e.preventDefault();
        syncReviewDurations();
        btn.click();
      }
    }
  });

  document.body.addEventListener("htmx:configRequest", () => {
    syncReviewDurations();
  });

  document.body.addEventListener("htmx:afterSwap", (e) => {
    if (e.detail?.target?.id === "study-stage") {
      window.__mlabCardShownAt = Date.now();
      clearInterval(strokeAnimTimer);
    }
  });
})();
