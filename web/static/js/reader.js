import { playPronunciation } from "./audio.js";

(function () {
  "use strict";

  const prefs = {
    pinyin: localStorage.getItem("mlab_reader_pinyin") || "smart",
    xray: localStorage.getItem("mlab_reader_xray") || "srs",
    size: localStorage.getItem("mlab_reader_size") || "lg",
  };

  function applyReaderPrefs() {
    const paper = document.getElementById("reader-paper");
    if (paper) {
      paper.dataset.pinyin = prefs.pinyin;
      paper.dataset.xray = prefs.xray;
      paper.dataset.fontsize = prefs.size;
    }

    const controls = document.getElementById("reader-controls");
    if (!controls) return;
    for (const btn of controls.querySelectorAll("[data-set-pinyin]")) {
      btn.classList.toggle("active", btn.dataset.setPinyin === prefs.pinyin);
    }
    for (const btn of controls.querySelectorAll("[data-set-xray]")) {
      btn.classList.toggle("active", btn.dataset.setXray === prefs.xray);
    }
    for (const btn of controls.querySelectorAll("[data-set-size]")) {
      btn.classList.toggle("active", btn.dataset.setSize === prefs.size);
    }
  }

  function speakZh(text, audioId) {
    playPronunciation(document.getElementById(audioId), text, { serverTTS: true, voiceRate: 0.92 });
  }

  async function translateSentence(btn) {
    const text = btn.dataset.translateSentence;
    const out = document.getElementById("reader-sentence-translation");
    if (!text || !out) return;

    out.classList.remove("hidden", "is-err");
    out.textContent = "Traduzindo frase localmente...";
    btn.disabled = true;

    try {
      const resp = await fetch("/api/v1/translate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ text, from_lang: "zh", to_lang: "pt" }),
      });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        const errMsg = data?.error || "Sidecar IA offline";
        out.classList.add("is-err");
        out.textContent = `${errMsg} (rode 'mlab-full' no terminal para ativar tradução local CTranslate2).`;
        return;
      }
      const translated = data?.translated_text || data?.target_text || "";
      out.textContent = translated ? `${translated} (${data?.provider || "local"})` : "Sem tradução retornada.";
    } catch {
      out.classList.add("is-err");
      out.textContent = "Não foi possível contatar o tradutor local (verifique se o Sidecar IA está ativo via mlab-full).";
    } finally {
      btn.disabled = false;
    }
  }

  document.addEventListener("click", (e) => {
    const pyBtn = e.target.closest("[data-set-pinyin]");
    if (pyBtn) {
      prefs.pinyin = pyBtn.dataset.setPinyin;
      localStorage.setItem("mlab_reader_pinyin", prefs.pinyin);
      applyReaderPrefs();
      return;
    }

    const xrBtn = e.target.closest("[data-set-xray]");
    if (xrBtn) {
      prefs.xray = xrBtn.dataset.setXray;
      localStorage.setItem("mlab_reader_xray", prefs.xray);
      applyReaderPrefs();
      return;
    }

    const szBtn = e.target.closest("[data-set-size]");
    if (szBtn) {
      prefs.size = szBtn.dataset.setSize;
      localStorage.setItem("mlab_reader_size", prefs.size);
      applyReaderPrefs();
      return;
    }

    const tokBtn = e.target.closest("#reader-paper .r-tok");
    if (tokBtn) {
      for (const old of document.querySelectorAll("#reader-paper .r-tok.is-active-tok")) {
        old.classList.remove("is-active-tok");
      }
      tokBtn.classList.add("is-active-tok");
      return;
    }

    const speakBtn = e.target.closest("[data-speak-zh]");
    if (speakBtn) {
      speakZh(speakBtn.dataset.speakZh, speakBtn.dataset.audioId);
      return;
    }

    const trBtn = e.target.closest("[data-translate-sentence]");
    if (trBtn) {
      translateSentence(trBtn);
    }
  });

  document.addEventListener("DOMContentLoaded", () => {
    applyReaderPrefs();
    try {
      const prefill = sessionStorage.getItem("mlab_reader_prefill");
      if (prefill) {
        sessionStorage.removeItem("mlab_reader_prefill");
        const ta = document.querySelector("#reader-input, textarea[name='text'], textarea[name='content'], main textarea");
        if (ta) {
          ta.value = prefill;
          ta.focus();
          const form = ta.closest("form");
          const btn = form?.querySelector("button[type='submit']");
          if (btn) btn.click();
        }
      }
    } catch {
      // Ignore storage errors
    }
  });
  document.body?.addEventListener("htmx:afterSwap", applyReaderPrefs);
})();
