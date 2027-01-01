import { escapeHTML } from "./config.js";
import { idbGetAll } from "./idb.js";

const CORPUS_URL = "./data/frequency_corpus.json";
const MAX_MISSING = 18;
const MAX_KNOWN = 12;

const BAND_DEFS = [
  { start: 1, end: 100, label: "Top 100" },
  { start: 101, end: 300, label: "101–300" },
  { start: 301, end: 600, label: "301–600" },
  { start: 601, end: 1000, label: "601–1.000" },
  { start: 1001, end: 2000, label: "1.001–2.000" },
  { start: 2001, end: 999999, label: "2.001+" },
];

const MILESTONE_DEFS = [
  { target: 50, title: "Primeiros Passos", subtitle: "Pronomes, verbos e partículas essenciais" },
  { target: 75, title: "Base do Cotidiano", subtitle: "Capta o assunto geral de frases curtas" },
  { target: 85, title: "Diálogos Simples", subtitle: "Conversas leves e legendas começam a fluir" },
  { target: 90, title: "Leitura Funcional", subtitle: "Entende a maioria das frases comuns" },
  { target: 95, title: "Leitura Fluente", subtitle: "Limiar confortável (≈ i+1 natural)" },
  { target: 98, title: "Domínio Amplo", subtitle: "Textos e jogos com raros desconhecidos" },
  { target: 99, title: "Quase 100% (Assintótico)", subtitle: "Restam só nomes próprios e termos raros" },
];

const FORMAL_DOWN = new Set([
  "我", "你", "他", "她", "们", "吗", "呢", "吧", "啊", "呀", "嘛", "哦", "哈", "嗯",
  "咱", "咱们", "他们", "我们", "你们", "她们", "谢谢", "再见", "拜托", "喂", "嗨",
]);
const FORMAL_UP = new Set([
  "因此", "然而", "但是", "虽然", "因为", "所以", "如果", "以及", "关于", "根据", "对于",
  "进行", "实现", "发展", "研究", "问题", "社会", "经济", "政府", "国家", "世界", "系统",
  "技术", "影响", "重要", "表示", "认为", "已经", "通过", "建立", "需要", "情况", "活动",
  "计划", "报告", "政策", "市场", "环境", "文化", "教育", "数据", "分析", "管理", "其",
  "之", "于", "为", "与", "或", "并", "将", "被", "由", "及", "则", "而", "亦", "若", "需", "须", "应", "可",
]);
const GAME_BOOST = new Set([
  "战", "斗", "攻", "击", "防", "御", "杀", "死", "血", "伤", "魔", "法", "技", "能", "力", "量", "速", "度",
  "级", "等", "升", "经", "验", "任", "务", "目", "标", "奖", "励", "道", "具", "装", "备", "武", "器", "剑",
  "盾", "护", "甲", "药", "金", "币", "宝", "箱", "门", "关", "卡", "地", "图", "城", "镇", "村", "队", "友",
  "敌", "怪", "兽", "王", "龙", "神", "灵", "魂", "暗", "光", "火", "冰", "雷", "风", "毒", "阵", "符", "咒",
  "唤", "召", "启", "动", "停", "选", "择", "确", "认", "取", "消", "返", "回", "保", "存", "退", "出", "继",
  "续", "胜", "利", "败", "亡", "复", "活", "闪", "避", "暴", "控", "制", "成", "就", "隐", "藏", "追", "踪",
  "探", "索", "收", "集", "打", "破", "战斗", "攻击", "防御", "技能", "任务", "装备", "武器", "道具", "经验",
  "升级", "生命", "魔法", "能量", "敌人", "队友", "世界", "地图", "确认", "取消", "继续", "保存", "胜利",
  "失败", "复活", "探索", "收集", "奖励", "目标", "危险", "保护", "开始", "结束", "力量", "速度", "记忆",
  "秘密", "真相", "命运", "骑士", "精灵", "英雄",
]);

let corpusPromise = null;
let corpusCache = null;
let dictLookupCache = null;

export async function loadFrequencyCorpus() {
  if (corpusCache) return corpusCache;
  if (corpusPromise) return corpusPromise;
  corpusPromise = fetch(CORPUS_URL)
    .then((res) => {
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      return res.json();
    })
    .then((raw) => {
      const hanzi = buildEntries(raw.h || [], raw.h_total || 1);
      const words = buildEntries(raw.w || [], raw.w_total || 1);
      const hanziMap = new Map(hanzi.map((e) => [e.text, e]));
      const wordMap = new Map(words.map((e) => [e.text, e]));
      corpusCache = {
        source: raw.source || "Tatoeba Mandarim",
        sentences: raw.sentences || 0,
        hanzi,
        words,
        hanziMap,
        wordMap,
        hMaxPct: hanzi.length ? hanzi[hanzi.length - 1].cumPct : 0,
        wMaxPct: words.length ? words[words.length - 1].cumPct : 0,
      };
      return corpusCache;
    })
    .catch((err) => {
      corpusPromise = null;
      throw err;
    });
  return corpusPromise;
}

export function getHanziFreq(literal) {
  return corpusCache?.hanziMap?.get(literal) || null;
}

export function getWordFreq(word) {
  return corpusCache?.wordMap?.get(word) || null;
}

export function formatFreqBadgeHTML(info, prefix = "📊") {
  if (!info) return "";
  const pct = (info.sharePct >= 0.1 ? info.sharePct.toFixed(2) : info.sharePct.toFixed(3)).replace(".", ",");
  return `<span class="badge cov-freq-badge" title="Rank #${info.rank} no Mandarim · aparece ${pct}% das vezes">${prefix} #${info.rank} · ${pct}%</span>`;
}

async function getDictLookup() {
  if (dictLookupCache) return dictLookupCache;
  try {
    const [hList, vList] = await Promise.all([
      idbGetAll("dict_hanzi"),
      idbGetAll("dict_vocab"),
    ]);
    const hMap = new Map();
    for (const h of hList) {
      if (h?.literal) hMap.set(h.literal, h);
    }
    const vMap = new Map();
    for (const v of vList) {
      if (v?.simplified && !vMap.has(v.simplified)) vMap.set(v.simplified, v);
    }
    dictLookupCache = { hMap, vMap };
  } catch {
    dictLookupCache = { hMap: new Map(), vMap: new Map() };
  }
  return dictLookupCache;
}

export function invalidateCoverageDictCache() {
  dictLookupCache = null;
}

function buildEntries(pairs, total) {
  let cum = 0;
  const out = [];
  for (let i = 0; i < pairs.length; i++) {
    const [text, count] = pairs[i];
    if (!text || !count) continue;
    const sharePct = (count / total) * 100;
    cum += sharePct;
    out.push({ text, rank: i + 1, count, sharePct, cumPct: cum });
  }
  return out;
}

function normalizeProfile(raw) {
  return raw === "formal" || raw === "games" ? raw : "general";
}

function buildProfileSeries(kind, base, wordMap, profile, customTexts, dictLookup) {
  if (profile === "general") {
    return {
      entries: base,
      maxPct: base.length ? base[base.length - 1].cumPct : 0,
    };
  }
  const tailReserve = kind === "words" ? 0.04 : 0.015;
  const customCounts = new Map();
  if (profile === "games" && Array.isArray(customTexts) && customTexts.length) {
    for (const raw of customTexts) {
      const chars = Array.from(String(raw || ""));
      if (kind === "hanzi") {
        for (const ch of chars) {
          if (/[\u4E00-\u9FFF]/.test(ch)) customCounts.set(ch, (customCounts.get(ch) || 0) + 1);
        }
      } else {
        for (let i = 0; i < chars.length;) {
          if (!/[\u4E00-\u9FFF]/.test(chars[i])) {
            i++;
            continue;
          }
          let matched = "";
          for (let l = Math.min(6, chars.length - i); l >= 1; l--) {
            const cand = chars.slice(i, i + l).join("");
            if (wordMap.has(cand)) {
              matched = cand;
              break;
            }
          }
          if (matched) {
            customCounts.set(matched, (customCounts.get(matched) || 0) + 1);
            i += Array.from(matched).length;
          } else {
            i++;
          }
        }
      }
    }
  }

  let sumW = 0;
  const weighted = base.map((e) => {
    let w = e.count;
    if (profile === "formal") {
      if (FORMAL_DOWN.has(e.text)) w *= 0.38;
      else if (FORMAL_UP.has(e.text)) w *= 1.65;
      const meta = kind === "hanzi" ? dictLookup?.hMap?.get(e.text) : dictLookup?.vMap?.get(e.text);
      if ((meta?.hsk_level_min || 0) >= 4) w *= 1.35;
    } else if (profile === "games") {
      if (GAME_BOOST.has(e.text)) w *= 1.8;
      const cc = customCounts.get(e.text) || 0;
      if (cc > 0) w += cc * 120;
    }
    sumW += w;
    return { text: e.text, count: e.count, weight: w };
  });
  weighted.sort((a, b) => b.weight - a.weight || b.count - a.count);

  const totalW = sumW / (1 - tailReserve) || 1;
  let cum = 0;
  const entries = weighted.map((it, i) => {
    const sharePct = (it.weight / totalW) * 100;
    cum += sharePct;
    return { text: it.text, rank: i + 1, count: it.count, sharePct, cumPct: cum };
  });
  return { entries, maxPct: cum };
}

function fmtPct(v) {
  if (v > 0 && v < 10) return `${v.toFixed(2).replace(".", ",")}%`;
  return `${v.toFixed(1).replace(".", ",")}%`;
}

function fmtShare(v) {
  const s = v >= 0.1 ? v.toFixed(2) : v.toFixed(3);
  return `${s.replace(".", ",")}%`;
}

function fmtInt(n) {
  return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ".");
}

function classifyStatus(kind, text, knowledge) {
  if (!knowledge) return "untracked";
  if (kind === "hanzi") {
    if (knowledge.readyHanzi?.has(text)) return "known";
    if (knowledge.hanziWithCard?.has(text)) return "learning";
    return "untracked";
  }
  const isSingle = Array.from(text).length === 1;
  if (knowledge.readyVocab?.has(text) || (isSingle && knowledge.readyHanzi?.has(text))) return "known";
  if (knowledge.vocabWithCard?.has(text) || (isSingle && knowledge.hanziWithCard?.has(text))) return "learning";
  return "untracked";
}

function buildMilestones(knownPct, missingShares) {
  let current = { target: 0, title: "Início da Jornada", subtitle: "Comece pelos Hanzi mais frequentes", reached: true, itemsNeeded: 0 };
  let next = null;
  const list = MILESTONE_DEFS.map((def) => {
    const reached = knownPct >= def.target;
    const progressPct = reached ? 100 : Math.min(99.9, (knownPct / def.target) * 100);
    const remainingPct = reached ? 0 : Math.max(0, def.target - knownPct);
    let itemsNeeded = 0;
    if (!reached) {
      let acc = knownPct;
      itemsNeeded = -1;
      for (let i = 0; i < missingShares.length; i++) {
        acc += missingShares[i];
        if (acc >= def.target) {
          itemsNeeded = i + 1;
          break;
        }
      }
    }
    const m = { ...def, reached, progressPct, remainingPct, itemsNeeded };
    if (reached) current = m;
    else if (!next) next = m;
    return m;
  });
  return { list, current, next };
}

function evaluateSeries(kind, entries, knowledge, dictLookup) {
  const bands = BAND_DEFS.filter((b) => b.start <= entries.length).map((b) => {
    const end = Math.min(b.end, entries.length);
    const label = b.start === 2001 ? `2.001–${fmtInt(end)}` : b.label;
    return { label, start: b.start, end, total: 0, known: 0, learning: 0, weightPct: 0, knownWeightPct: 0 };
  });

  let knownPct = 0;
  let learningPct = 0;
  let knownCount = 0;
  let learningCount = 0;
  let next10GainPct = 0;
  let missingBatch = 0;
  const missingShares = [];
  const topMissing = [];
  const topKnown = [];

  for (const e of entries) {
    const status = classifyStatus(kind, e.text, knowledge);
    const bIdx = bands.findIndex((b) => e.rank >= b.start && e.rank <= b.end);
    if (bIdx >= 0) {
      bands[bIdx].total++;
      bands[bIdx].weightPct += e.sharePct;
    }

    if (status === "known") {
      knownCount++;
      knownPct += e.sharePct;
      if (bIdx >= 0) {
        bands[bIdx].known++;
        bands[bIdx].knownWeightPct += e.sharePct;
      }
      if (topKnown.length < MAX_KNOWN) topKnown.push({ ...e, status });
    } else if (status === "learning") {
      learningCount++;
      learningPct += e.sharePct;
      missingShares.push(e.sharePct);
      if (bIdx >= 0) bands[bIdx].learning++;
      if (topMissing.length < MAX_MISSING) topMissing.push(hydrateItem(kind, e, status, dictLookup));
    } else {
      missingShares.push(e.sharePct);
      if (missingBatch < 10) {
        next10GainPct += e.sharePct;
        missingBatch++;
      }
      if (topMissing.length < MAX_MISSING) topMissing.push(hydrateItem(kind, e, status, dictLookup));
    }
  }

  for (const b of bands) {
    b.completionPct = b.total > 0 ? (b.known / b.total) * 100 : 0;
  }

  const ms = buildMilestones(knownPct, missingShares);
  return {
    knownPct,
    learningPct,
    totalActivePct: Math.min(100, knownPct + learningPct),
    knownCount,
    learningCount,
    totalTracked: entries.length,
    next10GainPct,
    bands,
    topMissing,
    topKnown,
    milestones: ms.list,
    currentMilestone: ms.current,
    nextMilestone: ms.next,
    curve: buildCurve(entries),
    userX: projectX(knownCount, entries.length),
    userY: projectY(knownPct),
  };
}

function hydrateItem(kind, e, status, dictLookup) {
  let pinyin = "";
  let meaning = "";
  let hsk = 0;
  if (kind === "hanzi") {
    const h = dictLookup?.hMap?.get(e.text);
    if (h) {
      pinyin = Array.isArray(h.pinyin_readings) ? h.pinyin_readings[0] || "" : "";
      meaning = (Array.isArray(h.meanings_en) && h.meanings_en[0]) || "";
      hsk = h.hsk_level_min || 0;
    }
  } else {
    const v = dictLookup?.vMap?.get(e.text);
    if (v) {
      pinyin = v.pinyin || "";
      meaning = (Array.isArray(v.meanings_en) && v.meanings_en[0]) || "";
      hsk = v.hsk_level_min || 0;
    } else if (Array.from(e.text).length === 1) {
      const h = dictLookup?.hMap?.get(e.text);
      if (h) {
        pinyin = Array.isArray(h.pinyin_readings) ? h.pinyin_readings[0] || "" : "";
        meaning = (Array.isArray(h.meanings_en) && h.meanings_en[0]) || "";
        hsk = h.hsk_level_min || 0;
      }
    }
  }
  if (meaning.length > 38) meaning = meaning.slice(0, 37) + "…";
  return { ...e, status, pinyin, meaning, hsk };
}

function buildCurve(entries) {
  const maxRank = entries.length;
  if (!maxRank) return [];
  const samples = [0, 10, 25, 50, 100, 175, 250, 350, 500, 700, 950, 1250, 1600, 2000, 2500, 3200, 4000, 5000];
  const pts = [];
  let addedMax = false;
  for (const r of samples) {
    if (r > maxRank) break;
    if (r === maxRank) addedMax = true;
    const cum = r > 0 ? entries[r - 1].cumPct : 0;
    pts.push({ x: projectX(r, maxRank), y: projectY(cum) });
  }
  if (!addedMax) {
    pts.push({ x: projectX(maxRank, maxRank), y: projectY(entries[maxRank - 1].cumPct) });
  }
  return pts;
}

function projectX(rank, maxRank) {
  if (!maxRank) return 34;
  return Number((34 + (Math.max(0, Math.min(maxRank, rank)) / maxRank) * 374).toFixed(1));
}

function projectY(pct) {
  const clamped = Math.max(0, Math.min(100, pct));
  return Number((12 + 114 - (clamped / 100) * 114).toFixed(1));
}

export async function evaluateCoverage(knowledge, opts = {}) {
  const profile = normalizeProfile(opts.profile);
  const customTexts = Array.isArray(opts.customTexts) ? opts.customTexts : [];
  const [corpus, dictLookup] = await Promise.all([
    loadFrequencyCorpus(),
    getDictLookup(),
  ]);
  const hSeries = buildProfileSeries("hanzi", corpus.hanzi, corpus.wordMap, profile, customTexts, dictLookup);
  const wSeries = buildProfileSeries("words", corpus.words, corpus.wordMap, profile, customTexts, dictLookup);
  const profileNote = profile === "formal"
    ? "Reponderado p/ artigos: atenua pronomes orais e reforça conectivos/HSK 4–7."
    : profile === "games"
      ? (customTexts.length ? `Prioriza vocabulário RPG/ação + ${customTexts.length} frases suas.` : "Prioriza vocabulário RPG/ação/UI/diálogo.")
      : "Frequência base do corpus Tatoeba Mandarim (diálogos naturais).";

  return {
    source: corpus.source,
    profile,
    profileNote,
    hMaxPct: hSeries.maxPct,
    wMaxPct: wSeries.maxPct,
    hanzi: evaluateSeries("hanzi", hSeries.entries, knowledge, dictLookup),
    words: evaluateSeries("words", wSeries.entries, knowledge, dictLookup),
  };
}

export function renderCoverageMiniWidget(report) {
  if (!report) return "";
  const h = report.hanzi;
  const w = report.words;
  const nextTxt = h.nextMilestone
    ? ` · faltam <strong>${fmtPct(h.nextMilestone.remainingPct)}</strong> p/ ${h.nextMilestone.target}%`
    : "";
  return `
    <div class="card cov-mini-card">
      <div class="cov-mini-head">
        <div>
          <h2 class="card-title" style="margin:0 0 2px;">📊 Cobertura do Mandarim</h2>
          <div style="font-size:11.5px; color:var(--muted);">
            Marco: <strong>${escapeHTML(h.currentMilestone.title)}</strong>${nextTxt}
          </div>
        </div>
        <button type="button" class="btn btn-blue btn-sm" data-home-go="coverage">Radar →</button>
      </div>
      <div class="cov-mini-meters">
        <div>
          <div class="cov-mini-top">
            <span>Hanzi <strong>${h.knownCount}</strong></span>
            <strong style="color:#fbbf24;">${fmtPct(h.knownPct)}</strong>
          </div>
          <div class="cov-meter-track">
            <div class="cov-meter-learning" style="width:${h.totalActivePct.toFixed(2)}%;"></div>
            <div class="cov-meter-fill is-hanzi" style="width:${h.knownPct.toFixed(2)}%;"></div>
          </div>
        </div>
        <div>
          <div class="cov-mini-top">
            <span>Palavras <strong>${w.knownCount}</strong></span>
            <strong style="color:#60a5fa;">${fmtPct(w.knownPct)}</strong>
          </div>
          <div class="cov-meter-track">
            <div class="cov-meter-learning" style="width:${w.totalActivePct.toFixed(2)}%;"></div>
            <div class="cov-meter-fill is-word" style="width:${w.knownPct.toFixed(2)}%;"></div>
          </div>
        </div>
      </div>
      <div class="cov-mini-foot">
        Próx. 10 Hanzi: <strong>+${fmtShare(h.next10GainPct)}</strong> de leitura real
        ${h.learningPct > 0.01 ? `<span style="color:#fde68a;"> · +${fmtPct(h.learningPct)} estudando</span>` : ""}
      </div>
    </div>
  `;
}

export function renderCoverageTab(host, report, activeTab, { defaultPace = 10, onTabChange, onProfileChange, onMineItem, onInspect } = {}) {
  if (!host || !report) return;
  const kind = activeTab === "words" ? "words" : "hanzi";
  const s = kind === "words" ? report.words : report.hanzi;
  const maxPct = kind === "words" ? report.wMaxPct : report.hMaxPct;
  const paceInit = Math.max(1, Math.min(50, Number(defaultPace) || 10));
  const polyPts = s.curve.map((p) => `${p.x},${p.y}`).join(" ");
  const areaPts = s.curve.length ? `${s.curve[0].x},126 ${polyPts} ${s.curve[s.curve.length - 1].x},126` : "";
  const simItems = s.milestones.filter((m) => !m.reached && m.itemsNeeded > 0);

  host.innerHTML = `
    <div class="card">
      <div class="cov-head-row">
        <div>
          <h2 class="card-title" style="margin:0 0 3px;">📊 Radar de Cobertura do Mandarim</h2>
          <p style="margin:0; font-size:12px; color:var(--muted);">
            Baseado na <strong>Lei de Zipf</strong> (${escapeHTML(report.source)}). 100% é assintótico por nomes próprios e termos raros.
          </p>
        </div>
        <div style="display:flex; gap:6px; margin-top:8px;">
          <button type="button" class="btn btn-sm ${kind === "hanzi" ? "btn-primary" : "btn-ghost"}" data-cov-tab="hanzi">Hanzi (${fmtPct(report.hanzi.knownPct)})</button>
          <button type="button" class="btn btn-sm ${kind === "words" ? "btn-primary" : "btn-ghost"}" data-cov-tab="words">Palavras (${fmtPct(report.words.knownPct)})</button>
        </div>
      </div>

      <div class="cov-profile-bar">
        <button type="button" class="btn btn-sm ${report.profile === "general" ? "btn-blue" : "btn-ghost"}" data-cov-profile="general">💬 Conversa</button>
        <button type="button" class="btn btn-sm ${report.profile === "formal" ? "btn-blue" : "btn-ghost"}" data-cov-profile="formal">📰 Formal</button>
        <button type="button" class="btn btn-sm ${report.profile === "games" ? "btn-blue" : "btn-ghost"}" data-cov-profile="games">🎮 Jogos</button>
      </div>
      <div style="font-size:11px; color:var(--muted); margin-top:4px;">${escapeHTML(report.profileNote || "")}</div>

      <div class="cov-hero-box" style="margin-top:10px;">
        <div style="display:flex; justify-content:space-between; align-items:center;">
          <span style="font-size:11.5px; color:var(--muted);">${kind === "words" ? "Palavras dominadas" : "Hanzi dominados"}</span>
          <span class="badge">teto ≈ ${fmtPct(maxPct)}</span>
        </div>
        <div style="font-size:32px; font-weight:800; color:${kind === "words" ? "#60a5fa" : "#fbbf24"}; margin:2px 0 6px;">${fmtPct(s.knownPct)}</div>
        <div class="cov-meter-track is-lg">
          <div class="cov-meter-learning" style="width:${s.totalActivePct.toFixed(2)}%;"></div>
          <div class="cov-meter-fill ${kind === "words" ? "is-word" : "is-hanzi"}" style="width:${s.knownPct.toFixed(2)}%;"></div>
        </div>
        <div style="display:flex; justify-content:space-between; flex-wrap:wrap; gap:6px; font-size:11.5px; color:var(--muted); margin-top:6px;">
          <span><strong>${s.knownCount}</strong> dominados · <strong>${s.learningCount}</strong> estudando</span>
          <span>Próx. 10: <strong style="color:#fde68a;">+${fmtShare(s.next10GainPct)}</strong></span>
        </div>
      </div>
      <div id="pwa-cov-msg"></div>
    </div>

    ${simItems.length ? `
      <div class="card cov-sim-card">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; flex-wrap:wrap;">
          <h3 class="card-title" style="margin:0;">⏱️ Simulador de Ritmo</h3>
          <span style="font-size:12px; color:#93c5fd;"><strong id="pwa-cov-sim-pace">${paceInit}</strong> ${kind === "words" ? "pal." : "Hanzi"}/dia</span>
        </div>
        <input id="pwa-cov-sim-slider" type="range" min="1" max="50" value="${paceInit}" style="width:100%; margin:8px 0; accent-color:#60a5fa;" />
        <div class="cov-sim-grid">
          ${simItems.map((m) => `
            <div class="cov-sim-item" data-pwa-sim-needed="${m.itemsNeeded}">
              <div class="cov-sim-target">${m.target}% · ${escapeHTML(m.title)}</div>
              <div class="cov-sim-days js-pwa-sim-days">...</div>
              <div class="cov-sim-sub">faltam ${m.itemsNeeded} itens</div>
            </div>
          `).join("")}
        </div>
      </div>` : ""}

    <div class="card">
      <div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:6px;">
        <h3 class="card-title" style="margin:0;">Curva de Zipf</h3>
        <span class="badge">${s.nextMilestone ? `Alvo ${s.nextMilestone.target}%` : "Máximo!"}</span>
      </div>
      <svg class="cov-zipf-svg" viewBox="0 0 420 150" role="img" aria-label="Curva de Zipf">
        <line x1="34" y1="126" x2="408" y2="126" class="cov-axis"></line>
        <line x1="34" y1="69" x2="408" y2="69" class="cov-gridline"></line>
        <line x1="34" y1="17.7" x2="408" y2="17.7" class="cov-gridline-target"></line>
        <text x="29" y="129" class="cov-axis-lbl" text-anchor="end">0%</text>
        <text x="29" y="72" class="cov-axis-lbl" text-anchor="end">50%</text>
        <text x="29" y="21" class="cov-axis-lbl" text-anchor="end">95%</text>
        <text x="34" y="142" class="cov-axis-lbl" text-anchor="start">0</text>
        <text x="408" y="142" class="cov-axis-lbl" text-anchor="end">${s.totalTracked}</text>
        <polygon points="${areaPts}" class="${kind === "words" ? "cov-curve-area-word" : "cov-curve-area-hanzi"}"></polygon>
        <polyline points="${polyPts}" fill="none" class="${kind === "words" ? "cov-curve-line-word" : "cov-curve-line-hanzi"}"></polyline>
        <circle cx="${s.userX}" cy="${s.userY}" r="5" class="cov-user-dot"></circle>
      </svg>
    </div>

    <div class="card">
      <h3 class="card-title" style="margin-bottom:8px;">Marcos de Leitura</h3>
      <div class="cov-milestones">
        ${s.milestones.map((m) => `
          <div class="cov-ms-row">
            <div class="cov-ms-head">
              <span>${m.reached ? "✓" : "○"} <strong>${m.target}%</strong> · ${escapeHTML(m.title)}</span>
              <span style="font-size:11px; color:${m.reached ? "#86efac" : "var(--muted)"};">${m.reached ? "Alcançado" : `faltam ${fmtPct(m.remainingPct)}`}</span>
            </div>
            <div class="cov-meter-track is-sm">
              <div class="cov-meter-fill ${m.reached ? "is-reached" : kind === "words" ? "is-word" : "is-hanzi"}" style="width:${m.progressPct.toFixed(1)}%;"></div>
            </div>
          </div>
        `).join("")}
      </div>
    </div>

    <div class="card">
      <h3 class="card-title" style="margin-bottom:8px;">Faixas de Frequência</h3>
      <div class="cov-bands-grid">
        ${s.bands.map((b) => `
          <div class="cov-band-card">
            <div style="display:flex; justify-content:space-between; font-size:12px;">
              <strong>${escapeHTML(b.label)}</strong>
              <span style="color:var(--muted);">vale ${fmtPct(b.weightPct)}</span>
            </div>
            <div style="display:flex; justify-content:space-between; font-size:12.5px; margin:4px 0;">
              <span>${b.known} / ${b.total}</span>
              <strong style="color:${kind === "words" ? "#60a5fa" : "#fbbf24"};">${fmtPct(b.completionPct)}</strong>
            </div>
            <div class="cov-meter-track is-sm">
              <div class="cov-meter-fill ${kind === "words" ? "is-word" : "is-hanzi"}" style="width:${b.completionPct.toFixed(1)}%;"></div>
            </div>
          </div>
        `).join("")}
      </div>
    </div>

    <div class="card">
      <h3 class="card-title" style="margin-bottom:6px;">Próximos de Maior Impacto</h3>
      <div class="cov-impact-list">
        ${s.topMissing.map((item) => `
          <div class="cov-impact-row">
            <span class="cov-rank">#${item.rank}</span>
            <button type="button" class="cov-glyph-btn" data-cov-inspect="${escapeHTML(item.text)}">${escapeHTML(item.text)}</button>
            <div class="cov-item-info">
              <div style="font-size:12px; color:#93c5fd;">${escapeHTML(item.pinyin || "")} ${item.hsk ? `<span class="badge">HSK ${item.hsk === 7 ? "7-9" : item.hsk}</span>` : ""}</div>
              <div style="font-size:11.5px; color:var(--muted);">${escapeHTML(item.meaning || (item.status === "learning" ? "Já no SRS" : "Fora do SRS"))}</div>
            </div>
            <div class="cov-share-col">
              <strong>${fmtShare(item.sharePct)}</strong>
              <span>vezes</span>
            </div>
            ${item.status === "untracked"
              ? `<button type="button" class="btn btn-blue btn-sm" data-cov-mine="${escapeHTML(item.text)}" data-cov-kind="${kind}">＋</button>`
              : `<span class="badge" style="font-size:10px;">SRS</span>`}
          </div>
        `).join("")}
      </div>
    </div>

    ${s.topKnown.length ? `
      <div class="card">
        <h3 class="card-title" style="margin-bottom:8px;">Seus Pilares Dominados</h3>
        <div class="cov-pillars-grid">
          ${s.topKnown.map((item) => `
            <button type="button" class="cov-pillar-chip" data-cov-inspect="${escapeHTML(item.text)}">
              <span style="color:#86efac; font-size:10.5px;">#${item.rank}</span>
              <strong>${escapeHTML(item.text)}</strong>
              <span style="color:var(--muted); font-size:10.5px;">${fmtShare(item.sharePct)}</span>
            </button>
          `).join("")}
        </div>
      </div>` : ""}
  `;

  const slider = host.querySelector("#pwa-cov-sim-slider");
  const paceLbl = host.querySelector("#pwa-cov-sim-pace");
  if (slider) {
    const updateSim = () => {
      const pace = Math.max(1, parseInt(slider.value, 10) || 10);
      if (paceLbl) paceLbl.textContent = String(pace);
      const now = Date.now();
      for (const el of host.querySelectorAll("[data-pwa-sim-needed]")) {
        const needed = parseInt(el.dataset.pwaSimNeeded, 10) || 0;
        const days = Math.max(1, Math.ceil(needed / pace));
        const dt = new Date(now + days * 86400000).toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit", year: "2-digit" });
        const months = days / 30;
        const mStr = months.toFixed(1).replace(".", ",");
        const mUnit = mStr === "1,0" ? "mês" : "meses";
        const dur = days <= 1 ? "Amanhã" : days < 45 ? `${days} dias` : `${days} dias (~${mStr} ${mUnit})`;
        const out = el.querySelector(".js-pwa-sim-days");
        if (out) out.textContent = `${dur} (${dt})`;
      }
    };
    slider.addEventListener("input", updateSim);
    updateSim();
  }

  for (const btn of host.querySelectorAll("[data-cov-tab]")) {
    btn.addEventListener("click", () => onTabChange?.(btn.dataset.covTab));
  }
  for (const btn of host.querySelectorAll("[data-cov-profile]")) {
    btn.addEventListener("click", () => onProfileChange?.(btn.dataset.covProfile));
  }
  for (const btn of host.querySelectorAll("[data-cov-mine]")) {
    btn.addEventListener("click", async () => {
      const text = btn.dataset.covMine;
      btn.disabled = true;
      btn.textContent = "…";
      try {
        await onMineItem?.(btn.dataset.covKind, text);
        btn.textContent = "✓";
      } catch {
        btn.disabled = false;
        btn.textContent = "＋";
      }
    });
  }
  for (const btn of host.querySelectorAll("[data-cov-inspect]")) {
    btn.addEventListener("click", () => onInspect?.(btn.dataset.covInspect));
  }
}
