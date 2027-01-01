(function (root) {
  "use strict";

  const YT_ID_RE = /^[A-Za-z0-9_-]{6,20}$/;
  const BILI_BV_RE = /\b(BV[0-9A-Za-z]{8,14})\b/i;
  const LRC_TAG_RE = /\[(\d{1,2}):(\d{2})(?:[.:](\d{1,3}))?\]/g;
  const SRT_TIME_RE = /(\d{2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d{2}):(\d{2}):(\d{2})[,.](\d{1,3})/;
  const META_TAG_RE = /^\[(ti|ar|al|by|offset|re|ve|length|verse|chorus|bridge|intro|outro|hook|pre-chorus|refrao|refrão|ponte)[^\]]*\]$/i;

  function round2(v) {
    const n = Number(v);
    if (!Number.isFinite(n) || n < 0) return 0;
    return Math.round(n * 100) / 100;
  }

  function parseFrac(frac) {
    if (!frac) return 0;
    return parseFloat("0." + frac) || 0;
  }

  function detectVideoTarget(urlString) {
    let u;
    try {
      u = new URL(String(urlString || "").trim());
    } catch {
      return null;
    }
    const host = u.hostname.toLowerCase().replace(/^www\./, "").replace(/^m\./, "");

    if (host === "youtu.be") {
      const id = u.pathname.split("/").filter(Boolean)[0] || "";
      if (YT_ID_RE.test(id)) {
        return {
          platform: "youtube",
          videoId: id,
          trackKey: `youtube:${id}`,
          canonicalUrl: `https://www.youtube.com/watch?v=${id}`,
        };
      }
    }

    if (host === "youtube.com" || host === "music.youtube.com" || host === "youtube-nocookie.com") {
      const v = u.searchParams.get("v") || "";
      if (YT_ID_RE.test(v)) {
        return {
          platform: "youtube",
          videoId: v,
          trackKey: `youtube:${v}`,
          canonicalUrl: `https://www.youtube.com/watch?v=${v}`,
        };
      }
      const parts = u.pathname.split("/").filter(Boolean);
      if (parts.length >= 2 && (parts[0] === "shorts" || parts[0] === "embed" || parts[0] === "live") && YT_ID_RE.test(parts[1])) {
        const id = parts[1];
        return {
          platform: "youtube",
          videoId: id,
          trackKey: `youtube:${id}`,
          canonicalUrl: `https://www.youtube.com/watch?v=${id}`,
        };
      }
    }

    if (host.endsWith("bilibili.com")) {
      const m = u.pathname.match(BILI_BV_RE);
      if (m && m[1]) {
        const bvid = "BV" + m[1].slice(2);
        return {
          platform: "bilibili",
          videoId: bvid,
          trackKey: `bilibili:${bvid}`,
          canonicalUrl: `https://www.bilibili.com/video/${bvid}`,
        };
      }
    }

    return null;
  }

  function parseLRC(raw) {
    const lines = String(raw || "").replace(/\r\n/g, "\n").split("\n");
    const cues = [];
    for (const rawLine of lines) {
      const line = rawLine.trim();
      if (!line) continue;
      LRC_TAG_RE.lastIndex = 0;
      const matches = [...line.matchAll(LRC_TAG_RE)];
      if (!matches.length) continue;
      const last = matches[matches.length - 1];
      const text = line.slice(last.index + last[0].length).trim();
      if (!text) continue;
      for (const m of matches) {
        const mm = parseInt(m[1], 10) || 0;
        const ss = parseInt(m[2], 10) || 0;
        const sec = round2(mm * 60 + ss + parseFrac(m[3]));
        cues.push({ start_sec: sec, end_sec: round2(sec + 4.5), zh: text, pinyin: "", pt: "" });
      }
    }
    cues.sort((a, b) => a.start_sec - b.start_sec);
    for (let i = 0; i < cues.length - 1; i++) {
      if (cues[i + 1].start_sec > cues[i].start_sec) {
        cues[i].end_sec = cues[i + 1].start_sec;
      }
    }
    return cues;
  }

  function parseSRT(raw) {
    const blocks = String(raw || "").trim().replace(/\r\n/g, "\n").split(/\n\n+/);
    const cues = [];
    for (const block of blocks) {
      const lines = block.trim().split("\n");
      if (lines.length < 2) continue;
      let tIdx = -1;
      let match = null;
      for (let i = 0; i < lines.length; i++) {
        const m = lines[i].match(SRT_TIME_RE);
        if (m) {
          tIdx = i;
          match = m;
          break;
        }
      }
      if (tIdx < 0 || !match || tIdx + 1 >= lines.length) continue;
      const toSec = (h, min, s, ms) =>
        round2((parseInt(h, 10) || 0) * 3600 + (parseInt(min, 10) || 0) * 60 + (parseInt(s, 10) || 0) + parseFrac(ms));
      const start = toSec(match[1], match[2], match[3], match[4]);
      let end = toSec(match[5], match[6], match[7], match[8]);
      if (end <= start) end = round2(start + 3.0);
      const text = lines.slice(tIdx + 1).join(" ").trim();
      if (!text) continue;
      cues.push({ start_sec: start, end_sec: end, zh: text, pinyin: "", pt: "" });
    }
    return cues;
  }

  function parsePlainLyrics(raw, durationSec) {
    const lines = String(raw || "")
      .replace(/\r\n/g, "\n")
      .split("\n")
      .map((l) => l.trim())
      .filter((l) => l && !META_TAG_RE.test(l));
    if (!lines.length) return [];
    const dur = Number(durationSec) || 0;
    const step = dur >= lines.length * 1.5 ? dur / lines.length : 4.0;
    return lines.map((zh, i) => ({
      start_sec: round2(i * step),
      end_sec: round2((i + 1) * step),
      zh,
      pinyin: "",
      pt: "",
    }));
  }

  function parseAnyLyrics(raw, durationSec) {
    const text = String(raw || "");
    if (SRT_TIME_RE.test(text)) {
      const srt = parseSRT(text);
      if (srt.length) return srt;
    }
    if (/\[\d{1,2}:\d{2}(?:[.:]\d{1,3})?\]/.test(text)) {
      const lrc = parseLRC(text);
      if (lrc.length) return lrc;
    }
    return parsePlainLyrics(text, durationSec);
  }

  function findActiveCueIndex(cues, currentTime, opts = {}) {
    if (!Array.isArray(cues) || !cues.length) return -1;
    const t = Number(currentTime) || 0;
    const bridgeSec = Number.isFinite(Number(opts.bridgeSec)) ? Math.max(0, Number(opts.bridgeSec)) : 3.5;
    const holdSec = Number.isFinite(Number(opts.holdSec)) ? Math.max(0, Number(opts.holdSec)) : 2.2;
    let lo = 0;
    let hi = cues.length - 1;
    let candidate = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      const start = Number(cues[mid].start_sec) || 0;
      if (start <= t + 0.12) {
        candidate = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    if (candidate < 0) return -1;
    const cue = cues[candidate];
    const start = Number(cue.start_sec) || 0;
    const end = Math.max(start + 0.8, Number(cue.end_sec) || start + 4.5);
    const nextStart = candidate + 1 < cues.length ? Number(cues[candidate + 1].start_sec) : Infinity;

    // Ponte suave: evita piscar/sumir no meio do canto quando o próximo verso está logo ali.
    if (nextStart - end <= bridgeSec) {
      return t < nextStart - 0.04 ? candidate : -1;
    }
    // Antes de pausas/instrumentais longos, segura +holdSec extras para acompanhar sílabas sustentadas.
    const holdUntil = Math.min(nextStart - 0.04, end + holdSec);
    return t <= holdUntil ? candidate : -1;
  }

  function detectPinyinTone(syllable) {
    const s = String(syllable || "");
    if (/[āēīōūǖĀĒĪŌŪǕ]/.test(s)) return 1;
    if (/[áéíóúǘÁÉÍÓÚǗ]/.test(s)) return 2;
    if (/[ǎěǐǒǔǚǍĚǏǑǓǙ]/.test(s)) return 3;
    if (/[àèìòùǜÀÈÌÒÙǛ]/.test(s)) return 4;
    return 5;
  }

  function tokenizePinyinTones(pinyin) {
    const str = String(pinyin || "");
    if (!str) return [];
    const parts = str.split(/(\s+)/);
    const out = [];
    for (const part of parts) {
      if (!part) continue;
      if (/^\s+$/.test(part)) {
        out.push({ text: part, tone: 0 });
      } else {
        out.push({ text: part, tone: detectPinyinTone(part) });
      }
    }
    return out;
  }

  function formatTimestamp(sec) {
    const s = Math.max(0, Math.floor(Number(sec) || 0));
    return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
  }

  function buildTimestampURL(canonicalUrl, platform, sec) {
    const t = Math.max(0, Math.floor(Number(sec) || 0));
    if (!canonicalUrl) return "";
    if (platform === "youtube") {
      return canonicalUrl.includes("?") ? `${canonicalUrl}&t=${t}s` : `${canonicalUrl}?t=${t}s`;
    }
    if (platform === "bilibili") {
      return canonicalUrl.includes("?") ? `${canonicalUrl}&t=${t}` : `${canonicalUrl}?t=${t}`;
    }
    return canonicalUrl;
  }

  function hasHanzi(text) {
    return /[\u3400-\u9fff\uf900-\ufaff]/.test(String(text || ""));
  }

  function shiftCuesOffset(cues, deltaSec) {
    if (!Array.isArray(cues)) return [];
    const delta = Number(deltaSec) || 0;
    return cues.map((c) => {
      const start = round2(Math.max(0, (Number(c.start_sec) || 0) + delta));
      const rawEnd = (Number(c.end_sec) || (Number(c.start_sec) || 0) + 4) + delta;
      const end = round2(Math.max(start + 0.5, rawEnd));
      return { ...c, start_sec: start, end_sec: end };
    });
  }

  const api = {
    detectVideoTarget,
    parseLRC,
    parseSRT,
    parsePlainLyrics,
    parseAnyLyrics,
    findActiveCueIndex,
    formatTimestamp,
    buildTimestampURL,
    hasHanzi,
    shiftCuesOffset,
    detectPinyinTone,
    tokenizePinyinTones,
  };

  if (root) {
    const ext = (root.MandarimLabExt = root.MandarimLabExt || {});
    ext.mediaUtils = api;
  }
  if (typeof module !== "undefined" && module.exports) {
    module.exports = api;
  }
})(typeof globalThis !== "undefined" ? globalThis : this);
