import { $, escapeHTML, makeUUID } from "./config.js";
import { CUSTOM_SENTENCE, MEDIA_TRACK, listLearningLibrary, saveLearningLibraryItem } from "./learning.js";

function fmtTime(sec) {
  const s = Math.max(0, Math.floor(Number(sec) || 0));
  return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
}

function platformLabel(plat) {
  if (plat === "youtube") return "▶ YouTube";
  if (plat === "bilibili") return "📺 Bilibili";
  return "🌐 Vídeo";
}

export function initMediaModule({ playAudio, onLibraryChange, openReader }) {
  const root = $("pwa-media-root");
  if (!root) return { refresh: async () => {} };

  let query = "";
  let tracks = [];

  async function refresh() {
    tracks = await listLearningLibrary(MEDIA_TRACK);
    render();
  }

  function render() {
    const q = query.trim().toLowerCase();
    const filtered = tracks.filter(
      (t) =>
        !q ||
        String(t.title || "").toLowerCase().includes(q) ||
        String(t.artist || "").toLowerCase().includes(q) ||
        String(t.url || "").toLowerCase().includes(q)
    );

    const cardsHTML = filtered.length
      ? filtered
          .map((t) => {
            const cues = Array.isArray(t.cues) ? t.cues : [];
            const cuesHTML = cues
              .map(
                (c, ci) => `
                <div style="display:flex; justify-content:space-between; gap:8px; padding:7px 9px; border:1px solid var(--border); border-radius:9px; background:var(--surface-2);">
                  <div style="min-width:0;">
                    <div style="display:flex; gap:6px; align-items:baseline; flex-wrap:wrap;">
                      <span style="font-size:10.5px; color:var(--muted);">${fmtTime(c.start_sec)}</span>
                      <strong style="font-size:15px;">${escapeHTML(c.zh || "")}</strong>
                    </div>
                    ${c.pinyin ? `<div style="font-size:11.5px; color:#93c5fd;">${escapeHTML(c.pinyin)}</div>` : ""}
                    ${c.pt ? `<div style="font-size:12px; color:var(--muted);">${escapeHTML(c.pt)}</div>` : ""}
                  </div>
                  <div style="display:flex; gap:4px; align-items:flex-start; flex-shrink:0;">
                    <button type="button" class="btn btn-ghost btn-sm" data-media-speak="${escapeHTML(c.zh || "")}" aria-label="Ouvir">🔊</button>
                    <button type="button" class="btn btn-ghost btn-sm" data-media-game="${escapeHTML(t.id)}" data-cue-idx="${ci}" aria-label="Enviar para Jogos">🎮</button>
                  </div>
                </div>`
              )
              .join("");

            return `
              <article class="card" style="margin-bottom:10px;">
                <div style="display:flex; justify-content:space-between; gap:8px; flex-wrap:wrap; align-items:flex-start;">
                  <div>
                    <div style="display:flex; gap:5px; flex-wrap:wrap; margin-bottom:4px;">
                      <span class="badge">${platformLabel(t.platform)}</span>
                      <span class="badge hsk">${cues.length} versos</span>
                    </div>
                    <strong style="font-size:15.5px;">${escapeHTML(t.title || t.track_key || "")}</strong>
                    ${t.artist ? `<div style="font-size:12px; color:var(--muted);">${escapeHTML(t.artist)}</div>` : ""}
                  </div>
                  <div style="display:flex; gap:5px; flex-wrap:wrap;">
                    <a class="btn btn-primary btn-sm" href="${escapeHTML(t.url || "#")}" target="_blank" rel="noopener noreferrer">↗ Abrir</a>
                    <button type="button" class="btn btn-ghost btn-sm" data-media-del="${escapeHTML(t.id)}">🗑</button>
                  </div>
                </div>
                ${
                  cues.length
                    ? `<details style="margin-top:8px;">
                         <summary style="cursor:pointer; font-size:12px; font-weight:700; color:var(--gold);">📜 Ver letra traduzida (${cues.length}) ▾</summary>
                         <div style="display:grid; gap:6px; margin-top:8px;">${cuesHTML}</div>
                         <button type="button" class="btn btn-blue btn-sm" style="margin-top:8px;" data-media-reader="${escapeHTML(t.id)}">📖 Abrir no Leitor i+1</button>
                       </details>`
                    : ""
                }
              </article>`;
          })
          .join("")
      : `<div class="card" style="text-align:center; padding:24px 16px; color:var(--muted);">
           <div style="font-size:28px; margin-bottom:6px;">🎧</div>
           Nenhuma música ou vídeo salvo ainda. Traduza vídeos no YouTube/Bilibili pela extensão do PC e eles sincronizam aqui automaticamente!
         </div>`;

    root.innerHTML = `
      <div class="card" style="margin-bottom:10px;">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; margin-bottom:6px;">
          <h2 class="card-title" style="margin:0;">🎵 Músicas &amp; Vídeos</h2>
          <span class="badge hanzi">${tracks.length} salvo(s)</span>
        </div>
        <p style="margin:0 0 8px; font-size:12px; color:var(--muted);">
          Letras e traduções sincronizadas da extensão Language Reactor (YouTube &amp; Bilibili).
        </p>
        <input id="pwa-media-search" class="input" type="search" value="${escapeHTML(query)}" placeholder="Buscar música, artista ou link..." />
      </div>
      <div id="pwa-media-msg"></div>
      <div>${cardsHTML}</div>
    `;

    $("pwa-media-search")?.addEventListener("input", (e) => {
      query = e.target.value;
      render();
      const inp = $("pwa-media-search");
      if (inp) {
        inp.focus();
        inp.setSelectionRange(inp.value.length, inp.value.length);
      }
    });

    root.querySelectorAll("[data-media-speak]").forEach((btn) => {
      btn.addEventListener("click", () => playAudio?.("", btn.dataset.mediaSpeak || ""));
    });

    root.querySelectorAll("[data-media-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm("Remover esta faixa da biblioteca?")) return;
        btn.disabled = true;
        try {
          await saveLearningLibraryItem(MEDIA_TRACK, btn.dataset.mediaDel, null);
          onLibraryChange?.();
          await refresh();
        } catch (err) {
          btn.disabled = false;
          if ($("pwa-media-msg")) $("pwa-media-msg").innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
        }
      });
    });

    root.querySelectorAll("[data-media-game]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const track = tracks.find((t) => t.id === btn.dataset.mediaGame);
        const cue = track?.cues?.[Number(btn.dataset.cueIdx)];
        if (!cue?.zh) return;
        btn.disabled = true;
        try {
          await saveLearningLibraryItem(CUSTOM_SENTENCE, makeUUID(), {
            chinese_text: cue.zh,
            pinyin_text: cue.pinyin || "",
            translation_pt: cue.pt || "",
            source_note: track.title || "Música/Vídeo",
            created_at: new Date().toISOString(),
          });
          onLibraryChange?.();
          btn.textContent = "✓";
        } catch {
          btn.textContent = "!";
        }
      });
    });

    root.querySelectorAll("[data-media-reader]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const track = tracks.find((t) => t.id === btn.dataset.mediaReader);
        if (!track || !Array.isArray(track.cues)) return;
        const text = track.cues.map((c) => c.zh).filter(Boolean).join("\n");
        if (text) openReader?.(text);
      });
    });
  }

  return { refresh };
}
