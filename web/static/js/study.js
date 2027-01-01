import { playPronunciation } from "./audio.js";
import { bindGamepad } from "./gamepad.js";
import { bindStudyDraft } from "./study_draft.js";

(function () {
  "use strict";

  window.__mlabCardShownAt = Date.now();
  let strokeAnimTimer = null;

  function playTTS(text) {
    playPronunciation(null, text, { serverTTS: true });
  }

  function revealAnswer() {
    const back = document.getElementById("card-back");
    const revealBar = document.getElementById("reveal-bar");
    if (!back) return;
    back.classList.remove("hidden");
    if (revealBar) revealBar.classList.add("hidden");
    playCardAudio();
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
    playPronunciation(document.getElementById("card-audio"), getCardTTSText(), { serverTTS: true });
  }

  function playSentenceAudio() {
    if (document.querySelector('#study-stage[data-study-mode="audio"] #card-back.hidden')) return;
    const front = document.querySelector("#study-stage [data-sentence-tts]");
    if (front && front.dataset && front.dataset.sentenceTts) {
      playPronunciation(null, front.dataset.sentenceTts, { serverTTS: true });
      return;
    }
    const firstExample = document.querySelector("#card-back .example-zh");
    if (firstExample && firstExample.textContent) {
      playPronunciation(null, firstExample.textContent, { serverTTS: true });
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
      playTTS(ttsBtn.dataset.playTts);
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
    if (document.getElementById("gamepad-menu")?.open) return;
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

  function stageChanged() {
    window.__mlabCardShownAt = Date.now();
    clearInterval(strokeAnimTimer);
  }

  document.body.addEventListener("htmx:afterSwap", (e) => {
    if (e.detail?.target?.id === "study-stage") stageChanged();
  });
  document.addEventListener("submit", syncReviewDurations, true);
  bindStudyDraft(stageChanged);

  bindGamepad({
    study() {
      if (!document.getElementById("study-stage")) return null;
      return {
        answer(rating) {
          const back = document.getElementById("card-back");
          if (back?.classList.contains("hidden")) revealAnswer();
          else document.getElementById(`rate-btn-${rating}`)?.click();
        },
        audio: playCardAudio,
        undo: () => document.querySelector("[data-review-undo]:not([hidden])")?.click(),
      };
    },
    game() {
      const api = window.MandarimGamesGamepad;
      if (!api || !api.active()) return null;
      return api;
    },
    plecoAudio(layer) {
      const btn = (layer || document).querySelector("[data-pleco-speak]");
      if (btn) {
        btn.click();
        return true;
      }
      return false;
    },
    close(layer) {
      if (layer?.id === "pleco-overlay") return window.MandarimPleco?.closeOverlay();
      if (layer?.id === "app-drawer") return window.MandarimNav?.closeDrawer();
      if (layer?.id === "study-nav-popover") return document.getElementById("nav-study-btn")?.click();
      if (layer?.id === "chat-nav-popover") return document.getElementById("nav-chat-btn")?.click();
      if (layer) return layer.querySelector("[data-gamepad-close], button[aria-label^=Fechar], button[title^=Fechar]")?.click();
      if (document.referrer && new URL(document.referrer).origin === location.origin) history.back();
      else if (location.pathname !== "/") location.assign("/");
    },
  });
})();
