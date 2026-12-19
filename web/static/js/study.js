(function () {
  "use strict";

  window.__mlabCardShownAt = Date.now();
  let strokeAnimTimer = null;
  let ttsAudio = null;

  function revealAnswer() {
    const back = document.getElementById("card-back");
    const revealBar = document.getElementById("reveal-bar");
    if (!back) return;
    back.classList.remove("hidden");
    if (revealBar) revealBar.classList.add("hidden");
    playCardAudio();
  }

  function playTTS(text) {
    const clean = (text || "").trim();
    if (!clean) return;
    try {
      if (ttsAudio) {
        ttsAudio.pause();
        ttsAudio = null;
      }
      ttsAudio = new Audio(`/api/v1/tts?text=${encodeURIComponent(clean)}`);
      const p = ttsAudio.play();
      if (p && typeof p.catch === "function") {
        p.catch(() => {});
      }
    } catch {
      // Ignore playback errors
    }
  }

  function getCardTTSText() {
    const card = document.querySelector("#study-stage .flashcard");
    if (card && card.dataset && card.dataset.ttsText) {
      return card.dataset.ttsText;
    }
    const btn = document.querySelector("#study-stage [data-play-audio][data-tts-text]");
    return btn ? btn.dataset.ttsText || "" : "";
  }

  function playCardAudio() {
    const ttsText = getCardTTSText();
    const audio = document.getElementById("card-audio");
    if (audio && audio.getAttribute("src")) {
      try {
        audio.currentTime = 0;
        const p = audio.play();
        if (p && typeof p.catch === "function") {
          p.catch(() => {
            if (ttsText) playTTS(ttsText);
          });
        }
        return;
      } catch {
        // Fallback to TTS below
      }
    }
    if (ttsText) {
      playTTS(ttsText);
    }
  }

  function playSentenceAudio() {
    const front = document.querySelector("#study-stage [data-sentence-tts]");
    if (front && front.dataset && front.dataset.sentenceTts) {
      playTTS(front.dataset.sentenceTts);
      return;
    }
    const firstExample = document.querySelector("#card-back .example-zh");
    if (firstExample && firstExample.textContent) {
      playTTS(firstExample.textContent.trim());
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
    playSentenceAudio,
    playTTS,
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
    const sentBtn = e.target.closest("[data-play-sentence]");
    if (sentBtn) {
      playSentenceAudio();
      return;
    }
    const ttsBtn = e.target.closest("[data-play-tts]");
    if (ttsBtn) {
      playTTS(ttsBtn.dataset.playTts || "");
      return;
    }
    const animBtn = e.target.closest("[data-animate-svg]");
    if (animBtn) {
      animateStrokes(animBtn.dataset.animateSvg);
    }
  });

  const RATING_KEY_MAP = {
    "1": "1",
    a: "1",
    "2": "2",
    s: "2",
    "3": "3",
    d: "3",
    "4": "4",
    f: "4",
  };

  document.addEventListener("keydown", (e) => {
    if (e.ctrlKey || e.altKey || e.metaKey) return;
    if (window.MandarimNav && typeof window.MandarimNav.isDrawerOpen === "function" && window.MandarimNav.isDrawerOpen()) {
      return;
    }
    if (window.MandarimPleco && typeof window.MandarimPleco.isOverlayOpen === "function" && window.MandarimPleco.isOverlayOpen()) {
      return;
    }

    const stage = document.getElementById("study-stage");
    if (!stage) return;
    const target = e.target;
    const tag = (target && target.tagName) || "";
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || (target && target.isContentEditable === true)) {
      return;
    }

    const back = document.getElementById("card-back");
    const isRevealed = Boolean(back && !back.classList.contains("hidden"));
    const key = (e.key || "").toLowerCase();

    if (!isRevealed && (e.code === "Space" || e.key === "Enter" || key === "f")) {
      e.preventDefault();
      revealAnswer();
      return;
    }

    if (key === "e" || key === "r") {
      e.preventDefault();
      playCardAudio();
      return;
    }

    if (key === "w") {
      e.preventDefault();
      playSentenceAudio();
      return;
    }

    if (isRevealed && key === "q") {
      const svg = document.getElementById("study-hanzi-svg");
      if (svg) {
        e.preventDefault();
        animateStrokes("study-hanzi-svg");
      }
      return;
    }

    if (isRevealed && RATING_KEY_MAP[key]) {
      const btn = document.getElementById(`rate-btn-${RATING_KEY_MAP[key]}`);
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
