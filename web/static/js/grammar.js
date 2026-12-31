(function () {
  "use strict";

  function speakZH(text) {
    const clean = String(text || "").trim();
    if (!clean) return;
    if (window.speechSynthesis) {
      try {
        window.speechSynthesis.cancel();
        const utt = new SpeechSynthesisUtterance(clean);
        utt.lang = "zh-CN";
        utt.rate = 0.92;
        window.speechSynthesis.speak(utt);
      } catch {
        // ignore speech synthesis errors
      }
    }
  }

  document.addEventListener("click", async (e) => {
    // Toggle Gemini lesson generator panel.
    if (e.target.closest("#btn-gram-gen-toggle")) {
      const panel = document.getElementById("gram-gen-panel");
      if (panel) {
        panel.classList.toggle("hidden");
        if (!panel.classList.contains("hidden")) {
          document.getElementById("gram-gen-topic")?.focus();
        }
      }
      return;
    }

    // Track pill updates hidden track input so search keeps track context.
    const trackPill = e.target.closest(".gram-track-pills a");
    if (trackPill) {
      const urlObj = new URL(trackPill.getAttribute("href") || "/grammar?track=all", window.location.origin);
      const trackInput = document.getElementById("grammar-track-input");
      if (trackInput) trackInput.value = urlObj.searchParams.get("track") || "all";
    }

    // Move active highlight immediately when selecting a lesson from the sidebar.
    const lessonBtn = e.target.closest(".gram-lesson-item");
    if (lessonBtn) {
      document.querySelectorAll(".gram-lesson-item.active").forEach((el) => el.classList.remove("active"));
      lessonBtn.classList.add("active");
    }

    // TTS speak example button.
    const speakBtn = e.target.closest("[data-gram-speak]");
    if (speakBtn) {
      e.preventDefault();
      speakZH(speakBtn.dataset.gramSpeak);
      return;
    }

    // Interactive mini-quiz option click.
    const optBtn = e.target.closest(".gram-quiz-opt");
    if (optBtn) {
      const card = optBtn.closest(".gram-quiz-card");
      if (!card) return;
      const ans = parseInt(card.dataset.quizAnswer, 10);
      const chosen = parseInt(optBtn.dataset.optIdx, 10);
      const explain = card.dataset.quizExplain || "";
      card.querySelectorAll(".gram-quiz-opt").forEach((b) => {
        const idx = parseInt(b.dataset.optIdx, 10);
        b.classList.remove("is-quiz-right", "is-quiz-wrong");
        if (idx === ans) b.classList.add("is-quiz-right");
        else if (idx === chosen && chosen !== ans) b.classList.add("is-quiz-wrong");
      });
      const fb = card.querySelector(".gram-quiz-feedback");
      if (fb) {
        fb.classList.remove("hidden", "is-ok", "is-err");
        fb.classList.add(chosen === ans ? "is-ok" : "is-err");
        fb.textContent = (chosen === ans ? "✓ Acertou! " : "✕ Quase! ") + explain;
      }
      return;
    }

    // Delete custom/AI lesson.
    const delBtn = e.target.closest("[data-gram-delete]");
    if (delBtn) {
      const id = delBtn.dataset.gramDelete;
      if (!id || !window.confirm("Remover esta aula do seu curso?")) return;
      delBtn.disabled = true;
      try {
        const res = await fetch(`/api/v1/grammar/lessons/${encodeURIComponent(id)}`, { method: "DELETE" });
        if (!res.ok) throw new Error("Falha ao remover aula");
        window.location.href = "/grammar";
      } catch (err) {
        delBtn.disabled = false;
        window.alert("Erro: " + err.message);
      }
    }
  });

  document.addEventListener("submit", async (e) => {
    if (e.target?.id !== "gram-gen-form") return;
    e.preventDefault();
    const topicEl = document.getElementById("gram-gen-topic");
    const trackEl = document.getElementById("gram-gen-track");
    const btn = document.getElementById("gram-gen-submit");
    const status = document.getElementById("gram-gen-status");
    const topic = (topicEl?.value || "").trim();
    if (!topic) return;

    if (btn) {
      btn.disabled = true;
      btn.textContent = "⏳ Gerando aula…";
    }
    if (status) {
      status.className = "gram-gen-status";
      status.textContent = "Consultando o Gemini para montar sub-usos, exemplos, armadilha e quiz…";
    }
    try {
      const res = await fetch("/api/v1/grammar/generate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          topic,
          track: trackEl?.value || "custom",
        }),
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || "Falha ao gerar aula");
      if (status) {
        status.className = "gram-gen-status is-ok";
        status.textContent = `✓ Aula "${data.lesson.title}" criada e salva! Abrindo…`;
      }
      window.location.href = `/grammar?lesson=${encodeURIComponent(data.lesson.id)}`;
    } catch (err) {
      if (status) {
        status.className = "gram-gen-status is-err";
        status.textContent = "Erro: " + err.message;
      }
      if (btn) {
        btn.disabled = false;
        btn.textContent = "✨ Gerar e Salvar Aula";
      }
    }
  });

  // Sync sidebar active item and status icon when #grammar-detail swaps via HTMX.
  document.addEventListener("htmx:afterSwap", (e) => {
    const detail = document.getElementById("grammar-detail");
    if (!detail || (e.detail?.target?.id !== "grammar-detail" && !detail.contains(e.detail?.target))) return;
    const id = detail.dataset.lessonId;
    if (!id) return;
    const badgesText = detail.querySelector(".gram-detail-head")?.textContent || "";
    const isMastered = badgesText.includes("✓ Dominada");
    const isStudying = !isMastered && badgesText.includes("● Estudando");
    document.querySelectorAll(".gram-lesson-item").forEach((btn) => {
      const hxGet = btn.getAttribute("hx-get") || "";
      const match = hxGet.endsWith("/" + encodeURIComponent(id)) || hxGet.endsWith("/" + id);
      if (!match) return;
      document.querySelectorAll(".gram-lesson-item.active").forEach((el) => el.classList.remove("active"));
      btn.classList.add("active");
      btn.classList.toggle("is-mastered", isMastered);
      btn.classList.toggle("is-studying", isStudying);
      const ico = btn.querySelector(".gram-item-status");
      if (ico) ico.textContent = isMastered ? "✓" : isStudying ? "●" : "○";
    });
  });
})();
