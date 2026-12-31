import { escapeHTML, makeUUID } from "./config.js";
import { GRAMMAR_LESSON, GRAMMAR_PROGRESS, listLearningLibrary, saveLearningLibraryItem } from "./learning.js";
import {
  DEFAULT_GEMINI_BASE_URL,
  DEFAULT_TUTOR_MODEL,
  parseTutorLessons,
  streamTutorReplyWithCallback,
} from "./tutor_prompts.js";

const COURSE_URL = "./data/grammar_course.json";

let builtinCache = null;

async function loadBuiltinCourse() {
  if (builtinCache) return builtinCache;
  const res = await fetch(COURSE_URL);
  if (!res.ok) throw new Error(`Falha ao carregar curso base (HTTP ${res.status})`);
  builtinCache = await res.json();
  return builtinCache;
}

function statusBadge(st) {
  if (st === "mastered") return "✓ Dominada";
  if (st === "studying") return "● Estudando";
  return "Não iniciada";
}

function normalizeTrack(t) {
  return ["particles", "complements", "structures", "traps", "pronunciation", "custom"].includes(t) ? t : "custom";
}

export function initGrammarModule({ getTutorConfig, playAudio, onSyncRequested }) {
  let activeTrack = "all";
  let searchQ = "";
  let activeLessonID = "";
  let showGenPanel = false;
  let genStatus = "";
  let genError = false;
  let genBusy = false;

  async function loadMerged() {
    const builtin = await loadBuiltinCourse();
    const [customRows, progRows] = await Promise.all([
      listLearningLibrary(GRAMMAR_LESSON),
      listLearningLibrary(GRAMMAR_PROGRESS),
    ]);
    const progMap = new Map();
    for (const p of progRows) {
      if (p?.id) progMap.set(p.id, p);
    }
    const trackMap = new Map((builtin.tracks || []).map((t) => [t.id, t]));
    const customLessons = customRows
      .filter((c) => c && c.title && c.summary)
      .map((c) => ({ ...c, track: normalizeTrack(c.track), isCustom: true }));

    const all = [
      ...(builtin.lessons || []).map((l) => ({ ...l, isCustom: false })),
      ...customLessons,
    ].map((l) => {
      const tMeta = trackMap.get(l.track) || { title: "Aulas Criadas", icon: "🤖" };
      const pr = progMap.get(l.id);
      return {
        ...l,
        trackTitle: tMeta.title,
        trackIcon: tMeta.icon,
        status: pr?.status === "mastered" || pr?.status === "studying" ? pr.status : "not_started",
      };
    });

    const mastered = all.filter((l) => l.status === "mastered").length;
    const pct = all.length ? Math.round((mastered * 100) / all.length) : 0;

    const q = searchQ.trim().toLowerCase();
    const filtered = all.filter((l) => {
      if (activeTrack === "ai" && !l.isCustom) return false;
      if (activeTrack !== "all" && activeTrack !== "ai" && l.track !== activeTrack) return false;
      if (!q) return true;
      const hay = [
        l.title, l.pattern, l.summary, l.pitfall,
        ...(l.tags || []),
        ...(l.examples || []).map((e) => `${e.zh} ${e.pt}`),
      ].join(" ").toLowerCase();
      return hay.includes(q);
    });

    const active = filtered.find((l) => l.id === activeLessonID)
      || all.find((l) => l.id === activeLessonID)
      || filtered[0]
      || null;
    if (active) activeLessonID = active.id;

    return { tracks: builtin.tracks || [], all, filtered, active, mastered, pct, customCount: customLessons.length };
  }

  async function render() {
    const host = document.getElementById("pwa-grammar-host");
    if (!host) return;
    let data;
    try {
      data = await loadMerged();
    } catch (err) {
      host.innerHTML = `<div class="card"><p style="color:#fda4af;">Erro ao abrir curso: ${escapeHTML(err.message)}</p></div>`;
      return;
    }

    const lv = data.active;
    host.innerHTML = `
      <div class="card">
        <div style="display:flex; justify-content:space-between; align-items:flex-start; gap:8px; flex-wrap:wrap; margin-bottom:8px;">
          <div>
            <h2 class="card-title" style="margin:0 0 2px;">🎓 Curso &amp; Gramática</h2>
            <div style="font-size:11.5px; color:var(--muted);">
              ${data.mastered} / ${data.all.length} aulas dominadas (${data.pct}%)
            </div>
          </div>
          <button type="button" class="btn btn-primary btn-sm" id="pwa-gram-gen-toggle">✨ Criar c/ Gemini</button>
        </div>
        <div class="cov-meter-track is-sm" style="margin-bottom:8px;">
          <div class="cov-meter-fill is-reached" style="width:${data.pct}%;"></div>
        </div>
        <input id="pwa-gram-search" class="input" type="search" value="${escapeHTML(searchQ)}" placeholder="Buscar (ex.: 家, 起来, 把, 就 vs 才)…" />

        ${showGenPanel ? `
          <form id="pwa-gram-gen-form" class="gram-gen-panel" style="margin-top:8px;">
            <strong style="font-size:12.5px; color:#ddd6fe; display:block; margin-bottom:6px;">🤖 Gerar Nova Aula (Gemini)</strong>
            <input id="pwa-gram-gen-topic" class="input" type="text" required placeholder="Tema ou dúvida (ex.: palavras com 打, 刚 vs 刚才)…" style="margin-bottom:6px;" />
            <div style="display:flex; gap:6px; flex-wrap:wrap;">
              <select id="pwa-gram-gen-track" class="input" style="flex:1; min-width:130px;">
                <option value="traps">⚠️ Pegadinhas</option>
                <option value="particles">🧩 Partículas</option>
                <option value="complements">🧭 Complementos</option>
                <option value="structures">🏗️ Estruturas</option>
                <option value="pronunciation">🔊 Putonghua</option>
                <option value="custom" selected>🤖 Livre (IA)</option>
              </select>
              <button type="submit" class="btn btn-blue btn-sm" ${genBusy ? "disabled" : ""}>${genBusy ? "⏳ Gerando…" : "✨ Gerar & Salvar"}</button>
            </div>
            ${genStatus ? `<div style="margin-top:6px; font-size:12px; color:${genError ? "#fda4af" : "#86efac"};">${escapeHTML(genStatus)}</div>` : ""}
          </form>` : ""}

        <div class="gram-track-pills" style="margin-top:8px; margin-bottom:0;">
          <button type="button" class="btn btn-sm ${activeTrack === "all" ? "btn-blue" : "btn-ghost"}" data-pgram-track="all">Todas (${data.all.length})</button>
          ${data.tracks
            .filter((t) => data.all.some((l) => l.track === t.id))
            .map((t) => `<button type="button" class="btn btn-sm ${activeTrack === t.id ? "btn-blue" : "btn-ghost"}" data-pgram-track="${t.id}">${t.icon} ${escapeHTML(t.title.split(" ")[0])}</button>`)
            .join("")}
          ${data.customCount ? `<button type="button" class="btn btn-sm ${activeTrack === "ai" ? "btn-blue" : "btn-ghost"}" data-pgram-track="ai">🤖 IA (${data.customCount})</button>` : ""}
        </div>
      </div>

      ${lv ? `
        <div class="card" id="pwa-gram-detail">
          <div style="display:flex; gap:5px; flex-wrap:wrap; margin-bottom:6px;">
            <span class="badge">${lv.trackIcon} ${escapeHTML(lv.trackTitle)}</span>
            ${lv.hsk_level ? `<span class="badge">HSK ${lv.hsk_level === 7 ? "7-9" : lv.hsk_level}</span>` : ""}
            ${lv.isCustom ? `<span class="badge" style="border-color:rgba(167,139,250,0.5); color:#ddd6fe;">🤖 IA</span>` : ""}
            <span class="badge ${lv.status === "mastered" ? "is-gram-ok" : ""}">${statusBadge(lv.status)}</span>
          </div>
          <h3 style="margin:0 0 6px; font-size:18px; color:#f8fafc;">${escapeHTML(lv.title)}</h3>
          ${lv.pattern ? `<div class="gram-pattern-box" style="margin-bottom:8px;">${escapeHTML(lv.pattern)}</div>` : ""}
          <p style="margin:0 0 10px; font-size:13px; color:#e2e8f0; line-height:1.5;">${escapeHTML(lv.summary)}</p>

          <div style="display:flex; gap:6px; flex-wrap:wrap; margin-bottom:10px;">
            <button type="button" class="btn btn-sm ${lv.status === "studying" ? "btn-blue" : "btn-ghost"}" data-pgram-status="studying">● Estudando</button>
            <button type="button" class="btn btn-sm ${lv.status === "mastered" ? "btn-primary" : "btn-ghost"}" data-pgram-status="mastered">✓ Dominada</button>
            ${lv.isCustom ? `<button type="button" class="btn btn-ghost btn-sm" data-pgram-del="${escapeHTML(lv.id)}">🗑️</button>` : ""}
          </div>

          ${(lv.uses || []).length ? `
            <div style="margin-top:8px;">
              <strong style="font-size:12px; color:#93c5fd;">SUB-USOS &amp; NUANCES</strong>
              <div style="display:grid; gap:6px; margin-top:5px;">
                ${lv.uses.map((u) => `<div class="gram-use-card"><strong>${escapeHTML(u.label)}</strong><p>${escapeHTML(u.detail)}</p></div>`).join("")}
              </div>
            </div>` : ""}

          ${(lv.examples || []).length ? `
            <div style="margin-top:10px;">
              <strong style="font-size:12px; color:#93c5fd;">EXEMPLOS PRÁTICOS</strong>
              <div style="display:grid; gap:6px; margin-top:5px;">
                ${lv.examples.map((ex) => `
                  <div class="gram-example-card">
                    <div style="display:flex; justify-content:space-between; align-items:center; gap:6px;">
                      <span class="gram-example-zh" style="font-size:18px;" data-pleco-text tabindex="0">${escapeHTML(ex.zh)}</span>
                      <button type="button" class="btn btn-ghost btn-sm" data-pgram-speak="${escapeHTML(ex.zh)}">🔊</button>
                    </div>
                    ${ex.pinyin ? `<div class="gram-example-py">${escapeHTML(ex.pinyin)}</div>` : ""}
                    <div class="gram-example-pt">${escapeHTML(ex.pt)}</div>
                    ${ex.note ? `<div class="gram-example-note">💡 ${escapeHTML(ex.note)}</div>` : ""}
                  </div>`).join("")}
              </div>
            </div>` : ""}

          ${lv.pitfall ? `
            <div class="gram-pitfall-box">
              <strong>⚠️ Cuidado / Armadilha</strong>
              <p>${escapeHTML(lv.pitfall)}</p>
            </div>` : ""}

          ${(lv.quiz || []).length ? `
            <div style="margin-top:10px;">
              <strong style="font-size:12px; color:#93c5fd;">TESTE RÁPIDO</strong>
              <div style="display:grid; gap:6px; margin-top:5px;">
                ${lv.quiz.map((q, qi) => `
                  <div class="gram-quiz-card" data-pquiz-ans="${q.answer}" data-pquiz-exp="${escapeHTML(q.explain || "")}">
                    <div class="gram-quiz-prompt" style="font-size:12.5px;">${qi + 1}. ${escapeHTML(q.prompt)}</div>
                    <div class="gram-quiz-opts">
                      ${(q.options || []).map((opt, oi) => `<button type="button" class="btn btn-ghost btn-sm pgram-qopt" data-oi="${oi}">${escapeHTML(opt)}</button>`).join("")}
                    </div>
                    <div class="gram-quiz-feedback hidden"></div>
                  </div>`).join("")}
              </div>
            </div>` : ""}
        </div>` : ""}

      <div class="card">
        <strong style="font-size:12px; color:var(--muted); display:block; margin-bottom:6px;">TODAS AS AULAS (${data.filtered.length})</strong>
        <div style="display:grid; gap:5px;">
          ${data.filtered.map((item) => `
            <button type="button" class="gram-lesson-item ${item.id === activeLessonID ? "active" : ""} ${item.status === "mastered" ? "is-mastered" : item.status === "studying" ? "is-studying" : ""}" data-pgram-open="${escapeHTML(item.id)}">
              <span class="gram-item-status">${item.status === "mastered" ? "✓" : item.status === "studying" ? "●" : "○"}</span>
              <span class="gram-item-body">
                <strong>${escapeHTML(item.title)}</strong>
                <span style="font-size:10.5px; color:var(--muted);">${item.trackIcon} ${escapeHTML(item.trackTitle)} ${item.isCustom ? "· 🤖 IA" : ""}</span>
              </span>
            </button>`).join("")}
        </div>
      </div>
    `;

    host.querySelector("#pwa-gram-gen-toggle")?.addEventListener("click", () => {
      showGenPanel = !showGenPanel;
      render();
    });

    const sInp = host.querySelector("#pwa-gram-search");
    sInp?.addEventListener("input", () => {
      searchQ = sInp.value;
      clearTimeout(sInp._t);
      sInp._t = setTimeout(() => render(), 180);
    });

    for (const b of host.querySelectorAll("[data-pgram-track]")) {
      b.addEventListener("click", () => {
        activeTrack = b.dataset.pgramTrack;
        render();
      });
    }
    for (const b of host.querySelectorAll("[data-pgram-open]")) {
      b.addEventListener("click", () => {
        activeLessonID = b.dataset.pgramOpen;
        render();
        host.scrollIntoView({ behavior: "smooth", block: "start" });
      });
    }
    for (const b of host.querySelectorAll("[data-pgram-speak]")) {
      b.addEventListener("click", () => playAudio?.("", b.dataset.pgramSpeak));
    }
    for (const b of host.querySelectorAll("[data-pgram-status]")) {
      b.addEventListener("click", async () => {
        if (!lv) return;
        await saveLearningLibraryItem(GRAMMAR_PROGRESS, lv.id, {
          status: b.dataset.pgramStatus,
          updated_at: new Date().toISOString(),
        });
        onSyncRequested?.();
        render();
      });
    }
    for (const b of host.querySelectorAll("[data-pgram-del]")) {
      b.addEventListener("click", async () => {
        if (!confirm("Remover esta aula do curso?")) return;
        await saveLearningLibraryItem(GRAMMAR_LESSON, b.dataset.pgramDel, null);
        activeLessonID = "";
        onSyncRequested?.();
        render();
      });
    }
    for (const opt of host.querySelectorAll(".pgram-qopt")) {
      opt.addEventListener("click", () => {
        const card = opt.closest(".gram-quiz-card");
        const ans = Number(card.dataset.pquizAns);
        const chosen = Number(opt.dataset.oi);
        card.querySelectorAll(".pgram-qopt").forEach((x) => {
          const i = Number(x.dataset.oi);
          x.classList.remove("is-quiz-right", "is-quiz-wrong");
          if (i === ans) x.classList.add("is-quiz-right");
          else if (i === chosen && chosen !== ans) x.classList.add("is-quiz-wrong");
        });
        const fb = card.querySelector(".gram-quiz-feedback");
        if (fb) {
          fb.classList.remove("hidden", "is-ok", "is-err");
          fb.classList.add(chosen === ans ? "is-ok" : "is-err");
          fb.textContent = (chosen === ans ? "✓ Acertou! " : "✕ Quase! ") + (card.dataset.pquizExp || "");
        }
      });
    }

    host.querySelector("#pwa-gram-gen-form")?.addEventListener("submit", async (e) => {
      e.preventDefault();
      const topic = host.querySelector("#pwa-gram-gen-topic")?.value.trim();
      const track = host.querySelector("#pwa-gram-gen-track")?.value || "custom";
      const cfg = getTutorConfig?.();
      if (!topic) return;
      if (!cfg?.api_key) {
        genStatus = "Configure sua Gemini API Key em Chat → Tutor AI → Opções primeiro.";
        genError = true;
        render();
        return;
      }
      if (!navigator.onLine) {
        genStatus = "Você precisa estar online para gerar uma aula nova com o Gemini.";
        genError = true;
        render();
        return;
      }
      genBusy = true;
      genStatus = "Consultando o Gemini…";
      genError = false;
      render();
      try {
        const sysPrompt = `Você é professor especialista em Mandarim Simplificado (Putonghua Mainland) criando aulas para brasileiros em PT-BR. Responda APENAS com um único bloco :::lesson ... ::: contendo JSON válido:\n:::lesson\n{"title":"Título claro","track":"${track}","hsk_level":2,"pattern":"Fórmula curta","summary":"Explicação prática","uses":[{"label":"Uso 1","detail":"Explicação"}],"examples":[{"zh":"例句。","pinyin":"Lìjù.","pt":"Tradução PT-BR.","note":"Nota."}],"pitfall":"Armadilha comum","quiz":[{"prompt":"Pergunta?","options":["A","B","C"],"answer":0,"explain":"Explicação."}],"tags":["tag1"]}\n:::`;
        const res = await streamTutorReplyWithCallback({
          config: {
            base_url: cfg.base_url || DEFAULT_GEMINI_BASE_URL,
            api_key: cfg.api_key,
            model: cfg.model || DEFAULT_TUTOR_MODEL,
            response_mode: "detailed",
          },
          systemPrompt: sysPrompt,
          messages: [{ role: "user", content: `Crie uma aula completa sobre: ${topic}` }],
          onDelta: () => {},
        });
        const parsed = parseTutorLessons(res.content || "");
        if (!parsed.length) throw new Error("A IA não devolveu a aula em formato :::lesson valido.");
        const lesson = {
          ...parsed[0],
          id: makeUUID(),
          track: normalizeTrack(track),
          source: "tutor_ai",
          created_at: new Date().toISOString(),
        };
        await saveLearningLibraryItem(GRAMMAR_LESSON, lesson.id, lesson);
        activeLessonID = lesson.id;
        genBusy = false;
        genStatus = `✓ Aula "${lesson.title}" criada e sincronizada!`;
        genError = false;
        onSyncRequested?.();
        render();
      } catch (err) {
        genBusy = false;
        genStatus = "Erro: " + err.message;
        genError = true;
        render();
      }
    });
  }

  return { refresh: render };
}
