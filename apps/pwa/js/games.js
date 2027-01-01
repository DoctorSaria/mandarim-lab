import { $, escapeHTML, makeUUID } from "./config.js";
import { idbGetAll } from "./idb.js";
import { CUSTOM_SENTENCE, listLearningLibrary, loadGameProgress, saveGameAttempt, saveLearningLibraryItem } from "./learning.js";
import { toSimplified } from "./trad2simp.js";

const COOLDOWN_MS = 7 * 24 * 60 * 60 * 1000;

const FALLBACK_SENTENCES = [
  { tatoeba_id: -1, chinese_text: "我喜欢学习中文。", pinyin_text: "wǒ xǐhuan xuéxí Zhōngwén", translation_pt: "Eu gosto de estudar chinês." },
  { tatoeba_id: -2, chinese_text: "今天天气很好。", pinyin_text: "jīntiān tiānqì hěn hǎo", translation_pt: "O tempo está muito bom hoje." },
  { tatoeba_id: -3, chinese_text: "我明天想去图书馆看书。", pinyin_text: "wǒ míngtiān xiǎng qù túshūguǎn kànshū", translation_pt: "Amanhã quero ir à biblioteca ler livros." },
  { tatoeba_id: -4, chinese_text: "请问，现在几点了？", pinyin_text: "qǐngwèn, xiànzài jǐ diǎn le", translation_pt: "Com licença, que horas são agora?" },
  { tatoeba_id: -5, chinese_text: "我不喜欢喝咖啡，我喜欢喝茶。", pinyin_text: "wǒ bù xǐhuan hē kāfēi, wǒ xǐhuan hē chá", translation_pt: "Eu não gosto de tomar café, eu gosto de tomar chá." },
  { tatoeba_id: -6, chinese_text: "我和朋友一起去公园散步。", pinyin_text: "wǒ hé péngyou yìqǐ qù gōngyuán sànbù", translation_pt: "Vou passear no parque junto com meu amigo." },
];

const MAINLAND_READINGS = {
  "垃圾": "la1 ji1",
  "星期": "xing1 qi1",
  "研究": "yan2 jiu1",
  "企业": "qi3 ye4",
  "质量": "zhi4 liang4",
  "法国": "fa3 guo2",
  "虽然": "sui1 ran2",
  "和": "he2",
  "微": "wei1",
  "室": "shi4",
  "哪儿": "nar3",
  "这儿": "zher4",
  "那儿": "nar4",
  "一点儿": "yi4 dianr3",
  "一会儿": "yi2 huir4",
  "玩儿": "wanr2",
};

function shuffleArray(arr) {
  const cp = [...arr];
  for (let i = cp.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [cp[i], cp[j]] = [cp[j], cp[i]];
  }
  return cp;
}

function splitNumbered(raw) {
  return String(raw || "")
    .trim()
    .toLowerCase()
    .replace(/u:/g, "v")
    .replace(/ü/g, "v")
    .split(/[\s']+/)
    .filter(Boolean);
}

function toneFromNumbered(syl) {
  const m = String(syl || "").match(/^([a-z:]+?)([1-5])?$/);
  if (!m) return { base: syl, tone: 5 };
  return { base: m[1], tone: Number(m[2] || 5) };
}

function stripAccentsToNumbered(rawMarks) {
  const map = {
    ā: ["a", 1], á: ["a", 2], ǎ: ["a", 3], à: ["a", 4],
    ē: ["e", 1], é: ["e", 2], ě: ["e", 3], è: ["e", 4],
    ī: ["i", 1], í: ["i", 2], ǐ: ["i", 3], ì: ["i", 4],
    ō: ["o", 1], ó: ["o", 2], ǒ: ["o", 3], ò: ["o", 4],
    ū: ["u", 1], ú: ["u", 2], ǔ: ["u", 3], ù: ["u", 4],
    ǖ: ["v", 1], ǘ: ["v", 2], ǚ: ["v", 3], ǜ: ["v", 4],
  };
  return String(rawMarks || "")
    .trim()
    .toLowerCase()
    .split(/[\s']+/)
    .filter(Boolean)
    .map((tok) => {
      let tone = 5;
      let out = "";
      for (const ch of tok) {
        if (map[ch]) {
          out += map[ch][0];
          tone = map[ch][1];
        } else if (ch === "ü") {
          out += "v";
        } else if ((ch >= "a" && ch <= "z") || (ch >= "1" && ch <= "5")) {
          out += ch;
        }
      }
      if (!out) return "";
      if (/[1-5]$/.test(out)) return out;
      return `${out}${tone}`;
    })
    .filter(Boolean);
}

function buildKnownSnapshot(cards) {
  const knownHanzi = new Map();
  const knownVocab = new Map();
  for (const sc of cards || []) {
    if (sc?.Card?.SubjectType === "hanzi" && sc.Hanzi?.literal) {
      knownHanzi.set(sc.Hanzi.literal, sc.Card);
    } else if (sc?.Card?.SubjectType === "vocab" && sc.Vocab?.Simplified) {
      knownVocab.set(sc.Vocab.Simplified, sc.Card);
    }
  }
  return { knownHanzi, knownVocab };
}

function buildDictMaps(hanziList, vocabList) {
  const hanziMap = new Map();
  for (const h of hanziList || []) {
    if (h?.literal) hanziMap.set(h.literal, h);
  }
  const vocabMap = new Map();
  for (const v of vocabList || []) {
    if (!v?.simplified) continue;
    if (!vocabMap.has(v.simplified) || (v.hsk_level_min || 99) < (vocabMap.get(v.simplified).hsk_level_min || 99)) {
      vocabMap.set(v.simplified, v);
    }
  }
  return { hanziMap, vocabMap };
}

function segmentSentence(text, vocabMap, hanziMap, known) {
  const clean = toSimplified(String(text || "").trim());
  const chars = Array.from(clean);
  const chips = [];
  let hanziTotal = 0;
  let hanziKnown = 0;
  let unknownWords = 0;

  let i = 0;
  while (i < chars.length) {
    if (!/[\u4E00-\u9FFF]/.test(chars[i])) {
      i++;
      continue;
    }
    let matched = "";
    for (let l = Math.min(4, chars.length - i); l >= 2; l--) {
      const sub = chars.slice(i, i + l).join("");
      if (vocabMap.has(sub) || known.knownVocab.has(sub)) {
        matched = sub;
        break;
      }
    }
    if (!matched) matched = chars[i];
    const wordRunes = Array.from(matched);
    const vRec = vocabMap.get(matched);

    let allHKnown = wordRunes.length > 0;
    const hanziDetails = [];
    for (const r of wordRunes) {
      hanziTotal++;
      const hRec = hanziMap.get(r);
      const hc = known.knownHanzi.get(r);
      const isKnown = Boolean(hc && (hc.Reps > 0 || hc.Stability >= 1));
      if (isKnown) hanziKnown++;
      else allHKnown = false;
      hanziDetails.push({
        literal: r,
        pinyin: hRec?.pinyin_readings?.[0] || "",
        meaning: hRec?.meanings_en?.[0] || "",
        hasCard: Boolean(hc),
        isKnown: Boolean(hc),
      });
    }

    const vc = known.knownVocab.get(matched);
    const hasVocabCard = Boolean(vc);
    const inCatalog = Boolean(vRec || (wordRunes.length === 1 && hanziMap.has(matched)));
    const isWordKnown = Boolean(vc || allHKnown);
    if (!isWordKnown) unknownWords++;

    const pinyin =
      vRec?.pinyin ||
      hanziDetails.map((h) => h.pinyin).filter(Boolean).join(" ");
    const pinyinNum =
      MAINLAND_READINGS[matched] ||
      vRec?.pinyin_numbered ||
      stripAccentsToNumbered(pinyin).join(" ");
    const meaning =
      vRec?.meanings_pt?.[0] ||
      vRec?.meanings_en?.[0] ||
      hanziDetails[0]?.meaning ||
      "";

    chips.push({
      text: matched,
      traditional: vRec?.traditional || matched,
      pinyin,
      pinyinNumbered: pinyinNum,
      meaning,
      hskLevel: vRec?.hsk_level_min || 0,
      audioKey: vRec?.audio_storage_key || (wordRunes.length === 1 ? hanziMap.get(matched)?.audio_storage_key || "" : ""),
      isKnown: isWordKnown,
      hasVocabCard,
      inCatalog,
      hanzi: hanziDetails,
      isDistractor: false,
    });
    i += wordRunes.length;
  }

  const knownPercent = hanziTotal > 0 ? Math.round((hanziKnown * 100) / hanziTotal) : 0;
  return { cleanText: clean, chips, knownPercent, unknownWords };
}

function buildSentenceUnits(chips) {
  const units = [];
  for (const ch of chips) {
    const runes = Array.from(ch.text);
    const nums = splitNumbered(ch.pinyinNumbered);
    for (let i = 0; i < runes.length; i++) {
      const syl = nums[i] || nums[0] || "5";
      const { base, tone } = toneFromNumbered(syl);
      units.push({
        hanzi: runes[i],
        base,
        lexicalTone: tone,
        spokenTone: tone,
        isErhua: base.endsWith("r") && base !== "er",
      });
    }
  }
  // Apply basic Mainland sandhi rules: 不, 一, and consecutive 3rd tones
  const notes = [];
  for (let i = 0; i < units.length; i++) {
    const u = units[i];
    const next = units[i + 1];
    if (u.hanzi === "不" && next && next.lexicalTone === 4) {
      u.spokenTone = 2;
      notes.push("不 + 4º tom → bú");
    } else if (u.hanzi === "一" && next) {
      if (next.lexicalTone === 4) {
        u.spokenTone = 2;
        notes.push("一 + 4º tom → yí");
      } else if (next.lexicalTone >= 1 && next.lexicalTone <= 3) {
        u.spokenTone = 4;
        notes.push("一 + 1º/2º/3º tom → yì");
      }
    } else if (u.lexicalTone === 3 && next && next.lexicalTone === 3) {
      u.spokenTone = 2;
      notes.push(`${u.hanzi}+${next.hanzi} (3º+3º → 2º+3º)`);
    }
  }
  return {
    units,
    expectedNumbered: units.map((u) => `${u.base}${u.spokenTone}`).join(" "),
    sandhiNotes: Array.from(new Set(notes)),
  };
}

function checkTypingOffline(q, userRaw) {
  const input = String(userRaw || "").trim();
  if (!input) {
    return { correct: false, feedback: "Digite em Hanzi ou em Pinyin com tons 1–5." };
  }
  const gotHanzi = Array.from(toSimplified(input)).filter((c) => /[\u4E00-\u9FFF]/.test(c));
  if (gotHanzi.length > 0) {
    const expHanzi = Array.from(q.answer).filter((c) => /[\u4E00-\u9FFF]/.test(c));
    const ok = gotHanzi.join("") === expHanzi.join("");
    const diff = expHanzi.map((ch, idx) => ({
      expected: ch,
      got: gotHanzi[idx] || "",
      status: gotHanzi[idx] === ch ? "ok" : gotHanzi[idx] ? "wrong" : "missing",
    }));
    return {
      correct: ok,
      feedback: ok ? "✓ Perfeito em Hanzi!" : "✗ Confira os caracteres abaixo.",
      diff,
    };
  }

  const userToks = input
    .toLowerCase()
    .replace(/u:/g, "v")
    .replace(/ü/g, "v")
    .replace(/[.,!?，。！？]/g, " ")
    .split(/[\s']+/)
    .filter(Boolean);
  const hasDigits = userToks.some((t) => /[1-5]/.test(t));
  if (!hasDigits && q.phon.units.some((u) => u.spokenTone >= 1 && u.spokenTone <= 4)) {
    return {
      correct: false,
      needsTones: true,
      feedback: "Inclua os números dos tons (1–5), ex.: wo3 xiang3 qu4 (ou ative o teclado Hanzi com Alt+Z).",
      diff: [],
    };
  }

  let ok = userToks.length >= q.phon.units.length;
  const diff = q.phon.units.map((u, idx) => {
    const raw = userToks[idx] || "";
    if (!raw) {
      ok = false;
      return { expected: `${u.base}${u.spokenTone}`, got: "", status: "missing" };
    }
    const { base, tone } = toneFromNumbered(raw);
    const sameBase = base === u.base;
    const sameTone = tone === u.spokenTone || tone === u.lexicalTone;
    if (sameBase && sameTone) {
      return { expected: `${u.base}${u.spokenTone}`, got: raw, status: "ok" };
    }
    ok = false;
    return {
      expected: `${u.base}${u.spokenTone}`,
      got: raw,
      status: sameBase ? "wrong_tone" : "wrong",
    };
  });

  return {
    correct: ok,
    feedback: ok ? "✓ Putonghua perfeito!" : "✗ Confira sílabas e tons abaixo.",
    diff,
  };
}

export function initGamesModule({ getCards, playAudio, mineHanzi, mineVocab, onLibraryChange }) {
  let format = "mixed";
  let track = "auto";
  let sessionQuestions = [];
  let qIndex = 0;
  let score = 0;
  let combo = 0;
  let answered = false;
  let chosenIdx = [];
  let typingResult = null;
  let hintVisible = false;
  let customOpen = false;
  let inspectedChipIdx = -1;
  let progress = { xp: 0, level: 1, mastered: 0, history: {} };
  let customSentences = [];

  async function loadPersisted() {
    [progress, customSentences] = await Promise.all([loadGameProgress(), listLearningLibrary(CUSTOM_SENTENCE)]);
  }

  async function recordResult(question, correct) {
    try {
      await saveGameAttempt(question.sentenceKey, question.challengeType, correct);
      onLibraryChange();
      progress = await loadGameProgress();
      return sessionQuestions[qIndex] === question;
    } catch (err) {
      if (sessionQuestions[qIndex] === question) {
        answered = false;
        const feedback = $("pwa-game-fb");
        if (feedback) feedback.textContent = err.message;
      }
      return false;
    }
  }

  function updateHeader() {
    const masteredCnt = progress.mastered;
    const nextXP = progress.level * 250;
    const levelXP = progress.xp % 250;
    if ($("pwa-game-level")) $("pwa-game-level").textContent = String(progress.level);
    if ($("pwa-game-mastered")) $("pwa-game-mastered").textContent = String(masteredCnt);
    if ($("pwa-game-score")) $("pwa-game-score").textContent = String(score);
    if ($("pwa-game-combo")) $("pwa-game-combo").textContent = `${combo}x`;
    if ($("pwa-game-custom-cnt")) $("pwa-game-custom-cnt").textContent = String(customSentences.length);
    if ($("pwa-game-round")) {
      $("pwa-game-round").textContent = sessionQuestions.length
        ? `${Math.min(qIndex + 1, sessionQuestions.length)}/${sessionQuestions.length}`
        : "0/0";
    }
    if ($("pwa-game-xp-bar")) $("pwa-game-xp-bar").style.width = `${Math.min(100, Math.round((levelXP * 100) / 250))}%`;
    if ($("pwa-game-xp-label")) $("pwa-game-xp-label").textContent = `${progress.xp} / ${nextXP} XP`;
  }

  async function buildSession(nextFormat = format, nextTrack = track) {
    format = nextFormat;
    track = nextTrack;
    qIndex = 0;
    score = 0;
    combo = 0;
    answered = false;
    chosenIdx = [];
    typingResult = null;
    hintVisible = false;
    inspectedChipIdx = -1;

    for (const b of document.querySelectorAll("[data-pwa-format]")) {
      b.classList.toggle("active", b.dataset.pwaFormat === format);
    }
    for (const b of document.querySelectorAll("[data-pwa-track]")) {
      b.classList.toggle("active", b.dataset.pwaTrack === track);
    }

    await loadPersisted();
    const [vocabList, hanziList, sentList] = await Promise.all([
      idbGetAll("dict_vocab"),
      idbGetAll("dict_hanzi"),
      idbGetAll("game_sentences"),
    ]);

    const known = buildKnownSnapshot(getCards?.());
    const { hanziMap, vocabMap } = buildDictMaps(hanziList, vocabList);

    const rawCandidates = [
      ...customSentences.map((c) => ({
        sentenceKey: `custom:${c.id}`,
        source: "custom",
        sourceNote: c.source_note || "",
        chinese_text: c.chinese_text,
        pinyin_text: c.pinyin_text || "",
        translation_pt: c.translation_pt || "",
        translation_en: "",
      })),
      ...sentList.map((s) => ({
        sentenceKey: `tat:${s.tatoeba_id}`,
        source: "tatoeba",
        sourceNote: "",
        chinese_text: s.chinese_text,
        pinyin_text: s.pinyin_text || "",
        translation_pt: s.translation_pt || "",
        translation_en: s.translation_en || "",
      })),
    ];

    if (sentList.length === 0 && customSentences.length === 0) {
      for (const f of FALLBACK_SENTENCES) {
        rawCandidates.push({
          sentenceKey: `fallback:${f.tatoeba_id}`,
          source: "tatoeba",
          sourceNote: "Pack inicial",
          ...f,
        });
      }
    }

    const now = Date.now();
    const dedup = new Map();
    const distractorPool = [];

    for (const raw of rawCandidates) {
      const hasPT = Boolean(String(raw.translation_pt || "").trim());
      const hasEN = Boolean(String(raw.translation_en || "").trim());
      if (raw.source !== "custom" && !hasPT && !hasEN) continue;

      const seg = segmentSentence(raw.chinese_text, vocabMap, hanziMap, known);
      const minT = raw.source === "custom" ? 2 : 4;
      const maxT = raw.source === "custom" ? 14 : 9;
      if (seg.chips.length < minT || seg.chips.length > maxT) continue;
      if (raw.source !== "custom" && seg.unknownWords > 4) continue;

      for (const ch of seg.chips) distractorPool.push(ch);

      const hist = progress.history[raw.sentenceKey];
      const onCooldown = Boolean(hist && hist.pass > 0 && now - hist.lastSeen < COOLDOWN_MS);
      const bucket =
        raw.source === "custom"
          ? "custom"
          : seg.knownPercent >= 90 || seg.unknownWords === 0
            ? "consolidation"
            : seg.knownPercent >= 70 && seg.unknownWords <= 2
              ? "expansion"
              : "challenge";

      const candidate = {
        ...raw,
        cleanText: seg.cleanText,
        chips: seg.chips,
        knownPercent: seg.knownPercent,
        unknownWords: seg.unknownWords,
        hasPT,
        onCooldown,
        failBoost: Boolean(hist && hist.fail > hist.pass),
        unseen: !hist,
        bucket,
      };
      const prev = dedup.get(seg.cleanText);
      if (!prev || (!prev.hasPT && candidate.hasPT) || candidate.source === "custom") {
        dedup.set(seg.cleanText, candidate);
      }
    }

    let pool = shuffleArray(Array.from(dedup.values())).sort((a, b) => {
      if (a.onCooldown !== b.onCooldown) return a.onCooldown ? 1 : -1;
      if (a.failBoost !== b.failBoost) return a.failBoost ? -1 : 1;
      if (a.unseen !== b.unseen) return a.unseen ? -1 : 1;
      if (a.hasPT !== b.hasPT) return a.hasPT ? -1 : 1;
      return 0;
    });

    const filtered =
      track === "auto"
        ? pool
        : pool.filter((x) => x.bucket === track).concat(pool.filter((x) => x.bucket !== track));

    const picked = [];
    const seenPick = new Set();
    const take = (list, cap) => {
      for (const item of list) {
        if (picked.length >= 10 || cap <= 0) break;
        if (seenPick.has(item.cleanText)) continue;
        seenPick.add(item.cleanText);
        picked.push(item);
        cap--;
      }
    };
    if (track === "auto") {
      take(pool.filter((x) => x.bucket === "custom"), 2);
      take(pool.filter((x) => x.bucket === "consolidation"), 3);
      take(pool.filter((x) => x.bucket === "expansion"), 4);
      take(pool, 10 - picked.length);
    } else {
      take(filtered, 10);
    }

    const mixedSeq = ["assemble", "cloze", "typing", "assemble", "cloze", "typing", "assemble", "cloze", "typing", "assemble"];
    sessionQuestions = picked.map((ev, i) => {
      let cType = format === "mixed" ? mixedSeq[i % mixedSeq.length] : format;
      if (cType === "assemble" && ev.chips.length < 3) cType = "typing";

      const phon = buildSentenceUnits(ev.chips);
      const q = {
        sentenceKey: ev.sentenceKey,
        source: ev.source,
        sourceNote: ev.sourceNote,
        bucket: ev.bucket,
        challengeType: cType,
        prompt: ev.translation_pt || ev.translation_en || ev.pinyin_text,
        answer: ev.cleanText,
        pinyin: ev.pinyin_text || ev.chips.map((c) => c.pinyin).join(" "),
        tts: ev.cleanText,
        knownPercent: ev.knownPercent,
        unknownWords: ev.unknownWords,
        chips: ev.chips,
        phon,
      };

      if (cType === "assemble") {
        const extras = shuffleArray(distractorPool.filter((d) => !ev.chips.some((c) => c.text === d.text)))
          .slice(0, 2)
          .map((d) => ({ ...d, isDistractor: true }));
        let shuf = shuffleArray([...ev.chips, ...extras]);
        if (shuf.map((c) => c.text).join("") === ev.chips.map((c) => c.text).join("") && shuf.length > 1) {
          [shuf[0], shuf[shuf.length - 1]] = [shuf[shuf.length - 1], shuf[0]];
        }
        q.poolChips = shuf;
      } else if (cType === "cloze") {
        let blankIdx = ev.chips.findIndex((c) => !c.isKnown);
        if (blankIdx < 0) blankIdx = Math.floor(ev.chips.length / 2);
        const target = ev.chips[blankIdx];
        const opts = [target.text];
        for (const d of shuffleArray(distractorPool)) {
          if (opts.length >= 4) break;
          if (!opts.includes(d.text)) opts.push(d.text);
        }
        q.blankIdx = blankIdx;
        q.blankAnswer = target.text;
        q.options = shuffleArray(opts);
      }

      return q;
    });

    updateHeader();
    renderQuestion();
  }

  function renderMiningPanelHTML(q) {
    const chipsHTML = q.chips
      .map(
        (c, i) => `
        <button type="button" class="mine-tok-btn ${c.isKnown ? "is-known" : "is-new"} ${inspectedChipIdx === i ? "is-active" : ""}" data-mine-chip="${i}" data-pleco-word="${escapeHTML(c.text)}" data-pleco-sentence="${escapeHTML(q.tts || q.answer)}">
          <span>${escapeHTML(c.text)}</span>
          ${c.pinyin ? `<small>${escapeHTML(c.pinyin)}</small>` : ""}
          ${!c.isKnown ? `<em class="mine-dot">+</em>` : ""}
        </button>`
      )
      .join("");

    let inspectorHTML = "";
    if (inspectedChipIdx >= 0 && q.chips[inspectedChipIdx]) {
      const ch = q.chips[inspectedChipIdx];
      inspectorHTML = `
        <div class="mine-inspector">
          <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; flex-wrap:wrap;">
            <div>
              <strong style="font-size:20px; color:#fef3c7;">${escapeHTML(ch.text)}</strong>
              <span style="margin-left:6px; color:#93c5fd;">${escapeHTML(ch.pinyin)}</span>
            </div>
            <div style="display:flex; gap:6px; align-items:center;">
              <button type="button" class="btn btn-ghost btn-sm" id="pwa-mine-chip-audio">🔊</button>
              ${
                ch.hasVocabCard
                  ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Já nos cards</span>`
                  : ch.inCatalog
                    ? `<button type="button" class="btn btn-primary btn-sm" id="pwa-mine-chip-vocab">＋ Puxar p/ Estudar${ch.hskLevel ? ` (HSK ${ch.hskLevel === 7 ? "7-9" : ch.hskLevel})` : ""}</button>`
                    : `<span class="badge">Fora do catálogo</span>`
              }
            </div>
          </div>
          ${ch.meaning ? `<div style="font-size:12.5px; color:#cbd5e1; margin-top:4px;">${escapeHTML(ch.meaning)}</div>` : ""}
          <div style="display:flex; gap:6px; flex-wrap:wrap; margin-top:8px;">
            ${ch.hanzi
              .map((h) =>
                h.hasCard
                  ? `<span class="badge" style="border-color:rgba(34,197,94,0.45); color:#86efac;"><strong>${escapeHTML(h.literal)}</strong> (${escapeHTML(h.pinyin)}) ✓ Nos cards</span>`
                  : `<button type="button" class="btn btn-ghost btn-sm" data-mine-hanzi="${escapeHTML(h.literal)}"><strong>${escapeHTML(h.literal)}</strong> (${escapeHTML(h.pinyin)}) · ＋ Estudar Hanzi</button>`
              )
              .join("")}
          </div>
          <div id="pwa-game-mine-msg" style="margin-top:6px;"></div>
        </div>
      `;
    }

    return `
      <div class="mine-box">
        <div style="font-size:11.5px; font-weight:700; color:#93c5fd; margin-bottom:6px;">
          ✨ Toque em qualquer palavra para estudar no SRS:
        </div>
        <div class="mine-tok-row">${chipsHTML}</div>
        ${inspectorHTML}
      </div>
    `;
  }

  function wireMiningEvents(q) {
    for (const btn of document.querySelectorAll("[data-mine-chip]")) {
      btn.addEventListener("click", () => {
        const idx = Number(btn.dataset.mineChip);
        inspectedChipIdx = inspectedChipIdx === idx ? -1 : idx;
        renderQuestion();
      });
    }
    const ch = inspectedChipIdx >= 0 ? q.chips[inspectedChipIdx] : null;
    if (!ch) return;
    $("pwa-mine-chip-audio")?.addEventListener("click", () => playAudio("", ch.text));
    $("pwa-mine-chip-vocab")?.addEventListener("click", async () => {
      const msg = $("pwa-game-mine-msg");
      try {
        const res = await mineVocab({
          simplified: ch.text,
          traditional: ch.traditional || ch.text,
          pinyin: ch.pinyin || "",
          pos_tags: [],
          meanings_en: ch.meaning ? [ch.meaning] : [],
          sentence: q.tts,
        });
        ch.isKnown = true;
        ch.hasVocabCard = true;
        for (const h of ch.hanzi || []) h.hasCard = true;
        renderQuestion();
        const msgAfter = $("pwa-game-mine-msg");
        if (msgAfter) msgAfter.innerHTML = `<div class="msg-ok">${escapeHTML(res)}</div>`;
      } catch (err) {
        if (msg) msg.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
      }
    });
    for (const hBtn of document.querySelectorAll("[data-mine-hanzi]")) {
      hBtn.addEventListener("click", async () => {
        const lit = hBtn.dataset.mineHanzi;
        const msg = $("pwa-game-mine-msg");
        try {
          const res = await mineHanzi(lit, q.tts);
          for (const h of ch.hanzi || []) {
            if (h.literal === lit) h.hasCard = true;
          }
          renderQuestion();
          const msgAfter = $("pwa-game-mine-msg");
          if (msgAfter) msgAfter.innerHTML = `<div class="msg-ok">${escapeHTML(res)}</div>`;
        } catch (err) {
          if (msg) msg.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
        }
      });
    }
  }

  function renderQuestion() {
    const stage = $("pwa-games-stage");
    if (!stage) return;
    updateHeader();

    if (sessionQuestions.length === 0) {
      stage.innerHTML = `
        <div class="card" style="text-align:center;">
          <p style="color:var(--muted); margin:0 0 8px;">
            Nenhuma frase encontrada nesta faixa. Use <strong>＋ Adicionar Frase</strong> ou baixe o pacote offline em <strong>Menu → Sync</strong>.
          </p>
        </div>`;
      return;
    }

    if (qIndex >= sessionQuestions.length) {
      stage.innerHTML = `
        <div class="card" style="text-align:center;">
          <h3 style="margin:0 0 6px; color:#fbbf24;">Sessão Concluída!</h3>
          <p style="color:var(--muted); margin-bottom:12px;">
            Pontuação: <strong style="color:#86efac;">${score}</strong> · Nível ${progress.level}
          </p>
          <button type="button" class="btn btn-primary" id="pwa-game-replay">🔁 Nova Jornada</button>
        </div>`;
      $("pwa-game-replay")?.addEventListener("click", () => buildSession(format, track));
      return;
    }

    const q = sessionQuestions[qIndex];
    const badgeLabel =
      q.challengeType === "assemble"
        ? "🧩 Montagem"
        : q.challengeType === "cloze"
          ? "🕳️ Lacuna"
          : "⌨️ Digitação";

    let bodyHTML = "";
    if (q.challengeType === "assemble") {
      const trayHTML = chosenIdx.length
        ? chosenIdx
            .map(
              (pi, slot) =>
                `<button type="button" class="btn btn-ghost btn-sm" data-rm="${slot}" style="font-size:18px;" ${answered ? "disabled" : ""}>${escapeHTML(q.poolChips[pi].text)}</button>`
            )
            .join("")
        : `<span style="color:var(--muted); font-size:12.5px;">Toque nas palavras na ordem do Mandarim...</span>`;
      const poolHTML = q.poolChips
        .map(
          (ch, pi) =>
            `<button type="button" class="btn btn-ghost btn-sm" data-pick="${pi}" style="font-size:18px; ${chosenIdx.includes(pi) ? "opacity:0.35;" : ""}" ${chosenIdx.includes(pi) || answered ? "disabled" : ""}>${escapeHTML(ch.text)}</button>`
        )
        .join("");

      bodyHTML = `
        <div class="sb-tray" id="pwa-sb-tray">${trayHTML}</div>
        <div class="sb-pool" id="pwa-sb-pool">${poolHTML}</div>
        ${
          !answered
            ? `<div style="display:flex; gap:8px; margin-top:10px;">
                 <button type="button" class="btn btn-primary btn-sm" id="pwa-sb-check">✓ Verificar</button>
                 <button type="button" class="btn btn-ghost btn-sm" id="pwa-sb-clear">Limpar</button>
               </div>`
            : ""
        }
      `;
    } else if (q.challengeType === "cloze") {
      const sentenceLine = q.chips
        .map((ch, idx) =>
          idx === q.blankIdx
            ? `<span class="cloze-blank">${answered ? escapeHTML(q.blankAnswer) : "_____"}</span>`
            : `<span>${escapeHTML(ch.text)}</span>`
        )
        .join(" ");
      bodyHTML = `
        <div class="cloze-sentence">${sentenceLine}</div>
        <div style="display:grid; grid-template-columns:1fr 1fr; gap:8px; margin-top:10px;" id="pwa-cloze-grid">
          ${q.options
            .map(
              (opt, idx) =>
                `<button type="button" class="btn btn-ghost" data-cloze-opt="${idx}" style="font-size:19px; padding:12px;" ${answered ? "disabled" : ""}>${escapeHTML(opt)}</button>`
            )
            .join("")}
        </div>
      `;
    } else {
      const diffHTML = typingResult?.diff?.length
        ? `<div class="diff-row">${typingResult.diff
            .map(
              (d) =>
                `<span class="diff-chip is-${escapeHTML(d.status)}">${escapeHTML(d.got || "∅")}${d.status !== "ok" ? ` → ${escapeHTML(d.expected)}` : ""}</span>`
            )
            .join("")}</div>`
        : "";
      bodyHTML = `
        <div style="display:flex; gap:6px; flex-wrap:wrap; margin-top:8px;">
          <input id="pwa-typing-input" class="input" style="flex:1; min-width:200px;" type="text" autocomplete="off" ${answered ? "disabled" : ""} />
        </div>
        ${
          !answered
            ? `<div style="display:flex; gap:6px; flex-wrap:wrap; margin-top:8px;">
                 <button type="button" class="btn btn-primary btn-sm" id="pwa-typing-check">✓ Conferir</button>
                 <button type="button" class="btn btn-ghost btn-sm" id="pwa-typing-hint">💡 Dica</button>
                 <button type="button" class="btn btn-ghost btn-sm ime-inline-btn" data-pwa-ime-toggle="1">⌨️ <span data-pwa-ime-label-long>Hanzi: OFF (Alt+Z)</span></button>
               </div>`
            : ""
        }
        <div id="pwa-typing-hint-box" class="typing-hint ${hintVisible ? "" : "hidden"}">
          Putonghua: <strong>${escapeHTML(q.phon.expectedNumbered)}</strong> (${escapeHTML(q.pinyin)})
          ${q.phon.sandhiNotes.length ? `<div style="margin-top:4px; color:#93c5fd;">Sandhi: ${escapeHTML(q.phon.sandhiNotes.join(" · "))}</div>` : ""}
        </div>
        ${diffHTML}
      `;
    }

    const answerBanner = answered
      ? `
        <div style="margin-top:10px;" id="pwa-game-fb"></div>
        ${renderMiningPanelHTML(q)}
        <div style="display:flex; gap:8px; flex-wrap:wrap; align-items:center; margin-top:12px;">
          <button type="button" class="btn btn-ghost btn-sm" id="pwa-game-audio">🔊 Ouvir (E/R)</button>
          <button type="button" class="btn btn-primary btn-sm" id="pwa-game-next">Próxima →</button>
        </div>
      `
      : `<div id="pwa-game-fb" style="margin-top:10px;"></div>`;

    stage.innerHTML = `
      <div class="card">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:6px; margin-bottom:6px;">
          <span class="badge">${badgeLabel}</span>
          ${q.source === "custom" ? `<span class="badge">Minha frase${q.sourceNote ? " · " + escapeHTML(q.sourceNote) : ""}</span>` : ""}
          <span class="badge">${q.knownPercent}% conhecido</span>
        </div>
        <div style="font-size:17.5px; font-weight:700; margin-bottom:10px;">${escapeHTML(q.prompt)}</div>
        ${bodyHTML}
        ${answerBanner}
      </div>
    `;

    // Wire per-mode events
    if (q.challengeType === "assemble") {
      $("pwa-sb-tray")?.addEventListener("click", (e) => {
        if (answered) return;
        const b = e.target.closest("[data-rm]");
        if (!b) return;
        const removed = chosenIdx[Number(b.dataset.rm)];
        chosenIdx.splice(Number(b.dataset.rm), 1);
        renderQuestion();
        restorePWAGameFocus(stage, "remove-answer", removed);
      });
      $("pwa-sb-pool")?.addEventListener("click", (e) => {
        if (answered) return;
        const b = e.target.closest("[data-pick]");
        if (!b) return;
        const idx = Number(b.dataset.pick);
        chosenIdx.push(idx);
        renderQuestion();
        restorePWAGameFocus(stage, "pick-pool", idx);
      });
      $("pwa-sb-clear")?.addEventListener("click", () => {
        chosenIdx = [];
        renderQuestion();
        restorePWAGameFocus(stage, "next-round", 0);
      });
      $("pwa-sb-check")?.addEventListener("click", async () => {
        if (answered) return;
        const built = chosenIdx.map((pi) => q.poolChips[pi].text).join("");
        const ok = built === q.chips.map((c) => c.text).join("");
        answered = true;
        if (!await recordResult(q, ok)) return;
        if (ok) {
          combo++;
          score += 100 + combo * 15;
        } else {
          combo = 0;
        }
        renderQuestion();
        $("pwa-game-fb").innerHTML = ok
          ? `<div class="msg-ok">✓ ${escapeHTML(q.answer)} (${escapeHTML(q.pinyin)})</div>`
          : `<div class="msg-err">✗ Esperado: ${escapeHTML(q.answer)} (${escapeHTML(q.pinyin)})</div>`;
        playAudio("", q.tts);
        restorePWAGameFocus(stage, "verify");
      });
    } else if (q.challengeType === "cloze") {
      $("pwa-cloze-grid")?.addEventListener("click", async (e) => {
        if (answered) return;
        const b = e.target.closest("[data-cloze-opt]");
        if (!b) return;
        const picked = q.options[Number(b.dataset.clozeOpt)];
        const ok = picked === q.blankAnswer;
        answered = true;
        if (!await recordResult(q, ok)) return;
        if (ok) {
          combo++;
          score += 110 + combo * 15;
        } else {
          combo = 0;
        }
        renderQuestion();
        $("pwa-game-fb").innerHTML = ok
          ? `<div class="msg-ok">✓ ${escapeHTML(q.answer)} (${escapeHTML(q.pinyin)})</div>`
          : `<div class="msg-err">✗ Era "${escapeHTML(q.blankAnswer)}" → ${escapeHTML(q.answer)} (${escapeHTML(q.pinyin)})</div>`;
        playAudio("", q.tts);
      });
    } else if (q.challengeType === "typing") {
      const inp = $("pwa-typing-input");
      const checkNow = async () => {
        if (answered) return;
        const val = inp ? inp.value : "";
        const res = checkTypingOffline(q, val);
        typingResult = res;
        if (res.needsTones) {
          renderQuestion();
          $("pwa-game-fb").innerHTML = `<div class="msg-err">${escapeHTML(res.feedback)}</div>`;
          return;
        }
        answered = true;
        if (!await recordResult(q, res.correct)) return;
        if (res.correct) {
          combo++;
          score += 130 + combo * 20;
        } else {
          combo = 0;
        }
        renderQuestion();
        $("pwa-game-fb").innerHTML = res.correct
          ? `<div class="msg-ok">${escapeHTML(res.feedback)} ${escapeHTML(q.answer)} (${escapeHTML(q.pinyin)})</div>`
          : `<div class="msg-err">${escapeHTML(res.feedback)} Esperado: ${escapeHTML(q.answer)} (${escapeHTML(q.pinyin)})</div>`;
        playAudio("", q.tts);
      };

      if (!answered && inp) {
        inp.focus();
        inp.addEventListener("keydown", (e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            checkNow();
          }
        });
        $("pwa-typing-check")?.addEventListener("click", checkNow);
        $("pwa-typing-hint")?.addEventListener("click", () => {
          hintVisible = !hintVisible;
          $("pwa-typing-hint-box")?.classList.toggle("hidden", !hintVisible);
        });
      }
    }

    if (answered) {
      $("pwa-game-audio")?.addEventListener("click", () => playAudio("", q.tts));
      $("pwa-game-next")?.addEventListener("click", () => {
        qIndex++;
        answered = false;
        chosenIdx = [];
        typingResult = null;
        hintVisible = false;
        inspectedChipIdx = -1;
        renderQuestion();
        restorePWAGameFocus(stage, "next-round", 0);
      });
      wireMiningEvents(q);
    }
    window.dispatchEvent(new CustomEvent("mlab:pwa-dom-updated"));
  }

  function restorePWAGameFocus(stage, action, refIdx = 0) {
    if (!stage) return;
    if (!document.documentElement.classList.contains("gamepad-active")) return;
    let target = null;
    if (action === "verify") {
      target = stage.querySelector("#pwa-game-next");
    } else if (action === "remove-answer") {
      target = stage.querySelector(`[data-pick="${refIdx}"]:not(:disabled)`) ||
        stage.querySelector("[data-rm]") ||
        stage.querySelector("#pwa-sb-pool button:not(:disabled)");
    } else if (action === "pick-pool") {
      const avail = [...stage.querySelectorAll("#pwa-sb-pool button[data-pick]:not(:disabled)")];
      if (avail.length) {
        target = avail.find((b) => Number(b.dataset.pick) > refIdx) || avail[0];
      } else {
        target = stage.querySelector("#pwa-sb-check");
      }
    } else if (action === "next-round") {
      target = stage.querySelector("#pwa-sb-pool button:not(:disabled), #pwa-cloze-grid button:not(:disabled), #pwa-typing-input:not(:disabled), #pwa-game-replay");
    }
    if (target) {
      try {
        target.focus({ preventScroll: true });
        target.scrollIntoView({ block: "nearest", inline: "nearest" });
      } catch {
        target.focus();
      }
    }
  }

  async function renderCustomList() {
    const listEl = $("pwa-custom-list");
    if (!listEl) return;
    if (!customSentences.length) {
      listEl.innerHTML = `<div style="font-size:12px; color:var(--muted);">Nenhuma frase personalizada salva ainda.</div>`;
      return;
    }
    listEl.innerHTML = customSentences
      .map(
        (c) => `
      <div class="custom-sent-row">
        <div>
          <strong style="color:#fef3c7;">${escapeHTML(c.chinese_text)}</strong>
          ${c.translation_pt ? `<div style="font-size:12px; color:var(--muted);">${escapeHTML(c.translation_pt)}</div>` : ""}
        </div>
        <button type="button" class="btn btn-ghost btn-sm" data-del-custom="${escapeHTML(c.id)}">✕</button>
      </div>`
      )
      .join("");
    for (const del of listEl.querySelectorAll("[data-del-custom]")) {
      del.addEventListener("click", async () => {
        del.disabled = true;
        try {
          const id = del.dataset.delCustom;
          await saveLearningLibraryItem(CUSTOM_SENTENCE, id, null);
          customSentences = customSentences.filter((item) => item.id !== id);
          const key = "custom:" + id;
          const current = sessionQuestions[qIndex];
          qIndex -= sessionQuestions.slice(0, qIndex).filter((q) => q.sentenceKey === key).length;
          sessionQuestions = sessionQuestions.filter((q) => q.sentenceKey !== key);
          if (current?.sentenceKey === key) {
            chosenIdx = [];
            answered = false;
            renderQuestion();
          }
          onLibraryChange();
          updateHeader();
          await renderCustomList();
          if ($("pwa-custom-msg")) $("pwa-custom-msg").textContent = "Frase removida.";
        } catch (err) {
          if ($("pwa-custom-msg")) $("pwa-custom-msg").textContent = err.message;
          del.disabled = false;
        }
      });
    }
  }

  for (const btn of document.querySelectorAll("[data-pwa-format]")) {
    btn.addEventListener("click", () => buildSession(btn.dataset.pwaFormat, track));
  }
  for (const btn of document.querySelectorAll("[data-pwa-track]")) {
    btn.addEventListener("click", () => buildSession(format, btn.dataset.pwaTrack));
  }
  $("pwa-btn-custom-toggle")?.addEventListener("click", async () => {
    customOpen = !customOpen;
    $("pwa-custom-panel")?.classList.toggle("hidden", !customOpen);
    if (customOpen) {
      await loadPersisted();
      await renderCustomList();
    }
  });
  $("pwa-custom-save")?.addEventListener("click", async (event) => {
    const button = event.currentTarget;
    const zh = toSimplified(($("pwa-custom-zh")?.value || "").trim());
    const pt = ($("pwa-custom-pt")?.value || "").trim();
    const note = ($("pwa-custom-note")?.value || "").trim();
    const msg = $("pwa-custom-msg");
    const chars = Array.from(zh);
    if (chars.filter((ch) => /\p{Unified_Ideograph}/u.test(ch)).length < 2 || chars.length > 120) {
      if (msg) msg.textContent = "Informe pelo menos 2 Hanzi, com até 120 caracteres.";
      return;
    }
    button.disabled = true;
    try {
      await saveLearningLibraryItem(CUSTOM_SENTENCE, makeUUID(), {
        chinese_text: zh, translation_pt: pt, source_note: note, created_at: new Date().toISOString(),
      });
      onLibraryChange();
      await loadPersisted();
      for (const id of ["pwa-custom-zh", "pwa-custom-pt", "pwa-custom-note"]) $(id).value = "";
      if (msg) msg.textContent = "Minha frase salva na Jornada.";
      updateHeader();
      await renderCustomList();
    } catch (err) {
      if (msg) msg.textContent = err.message;
    } finally {
      button.disabled = false;
    }
  });
  $("pwa-btn-play-custom")?.addEventListener("click", () => buildSession(format, "custom"));

  return {
    start: () => buildSession(format, track),
    refreshLibrary: async () => {
      await loadPersisted();
      updateHeader();
      if (customOpen) await renderCustomList();
    },
    gamepad: {
      active: () => Boolean(sessionQuestions.length > 0 && $("pwa-games-stage")),
      stageRoot: () => $("pwa-games-stage"),
      undo: () => {
        const q = sessionQuestions[qIndex];
        if (!answered && q?.challengeType === "assemble" && chosenIdx.length > 0) {
          const removed = chosenIdx.pop();
          renderQuestion();
          restorePWAGameFocus($("pwa-games-stage"), "remove-answer", removed);
          return true;
        }
        return false;
      },
      submitOrNext: () => {
        const nextBtn = $("pwa-game-next");
        if (nextBtn) {
          nextBtn.click();
          return true;
        }
        const checkBtn = $("pwa-sb-check") || $("pwa-typing-check");
        if (checkBtn) {
          checkBtn.click();
          return true;
        }
        const replay = $("pwa-game-replay");
        if (replay) {
          replay.click();
          return true;
        }
        return false;
      },
      audio: () => {
        const q = sessionQuestions[qIndex];
        if (!q) return false;
        playAudio("", q.tts);
        return true;
      },
    },
    handleKey: (e) => {
      const q = sessionQuestions[qIndex];
      if (!q) return false;
      const k = (e.key || "").toLowerCase();
      if (e.key === "Enter" || (answered && e.code === "Space")) {
        if (answered) {
          e.preventDefault();
          $("pwa-game-next")?.click();
          return true;
        }
        if (q.challengeType === "assemble" && chosenIdx.length > 0) {
          e.preventDefault();
          $("pwa-sb-check")?.click();
          return true;
        }
      } else if ((k === "e" || k === "r") && answered) {
        e.preventDefault();
        playAudio("", q.tts);
        return true;
      }
      return false;
    },
  };
}
