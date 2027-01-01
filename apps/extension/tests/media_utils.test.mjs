import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const {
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
} = require("../src/media_utils.js");

test("detectVideoTarget recognizes YouTube, YT Music, Shorts and Bilibili", () => {
  const yt = detectVideoTarget("https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=30s");
  assert.equal(yt.platform, "youtube");
  assert.equal(yt.trackKey, "youtube:dQw4w9WgXcQ");

  const ytm = detectVideoTarget("https://music.youtube.com/watch?v=abc123DEF45&list=PL99");
  assert.equal(ytm.trackKey, "youtube:abc123DEF45");

  const shorts = detectVideoTarget("https://www.youtube.com/shorts/xyz789ABC12");
  assert.equal(shorts.trackKey, "youtube:xyz789ABC12");

  const bili = detectVideoTarget("https://www.bilibili.com/video/BV1xx411c7mD/?p=1");
  assert.equal(bili.platform, "bilibili");
  assert.equal(bili.trackKey, "bilibili:BV1xx411c7mD");

  assert.equal(detectVideoTarget("https://example.com/article"), null);
});

test("parseLRC supports multiple tags and sets end times", () => {
  const cues = parseLRC("[00:05.50]你好世界\n[00:12.00][00:40.00]副歌一句\n");
  assert.equal(cues.length, 3);
  assert.equal(cues[0].start_sec, 5.5);
  assert.equal(cues[0].end_sec, 12);
  assert.equal(cues[2].start_sec, 40);
  assert.equal(cues[2].zh, "副歌一句");
});

test("parseSRT and parsePlainLyrics work accurately", () => {
  const srt = "1\n00:00:01,250 --> 00:00:04,500\n今天天气很好\n\n2\n00:00:05,000 --> 00:00:08,000\n我们走吧";
  const sc = parseSRT(srt);
  assert.equal(sc.length, 2);
  assert.equal(sc[0].start_sec, 1.25);
  assert.equal(sc[1].end_sec, 8);

  const pc = parsePlainLyrics("[Chorus]\n月光照在窗前\n我还在想你", 20);
  assert.equal(pc.length, 2);
  assert.equal(pc[0].start_sec, 0);
  assert.equal(pc[1].start_sec, 10);
});

test("parseAnyLyrics auto-detects format", () => {
  assert.equal(parseAnyLyrics("[00:02.00]你好", 0)[0].start_sec, 2);
  assert.equal(parseAnyLyrics("1\n00:00:03,000 --> 00:00:06,000\n再见", 0)[0].start_sec, 3);
  assert.equal(parseAnyLyrics("第一句\n第二句", 10).length, 2);
});

test("findActiveCueIndex, formatTimestamp and buildTimestampURL", () => {
  const cues = [
    { start_sec: 0, end_sec: 5, zh: "A" },
    { start_sec: 7, end_sec: 10, zh: "B" },
    { start_sec: 25, end_sec: 30, zh: "C" },
  ];
  // Gap 5->7 is <= 3.5s so caption holds smoothly across 5.5s until next line.
  assert.equal(findActiveCueIndex(cues, 2.5), 0);
  assert.equal(findActiveCueIndex(cues, 5.5), 0);
  assert.equal(findActiveCueIndex(cues, 7), 1);
  // Gap 10->25 is > 3.5s: holds +2.2s extra (11.5s visible), then hides during long instrumental (15s).
  assert.equal(findActiveCueIndex(cues, 11.5), 1);
  assert.equal(findActiveCueIndex(cues, 15.0), -1);
  assert.equal(formatTimestamp(125), "02:05");
  assert.equal(buildTimestampURL("https://www.youtube.com/watch?v=abc", "youtube", 42), "https://www.youtube.com/watch?v=abc&t=42s");
  assert.equal(buildTimestampURL("https://www.bilibili.com/video/BV1", "bilibili", 42), "https://www.bilibili.com/video/BV1?t=42");
});

test("detectPinyinTone and tokenizePinyinTones classify tones accurately", () => {
  assert.equal(detectPinyinTone("mā"), 1);
  assert.equal(detectPinyinTone("má"), 2);
  assert.equal(detectPinyinTone("mǎ"), 3);
  assert.equal(detectPinyinTone("mà"), 4);
  assert.equal(detectPinyinTone("ma"), 5);
  const toks = tokenizePinyinTones("nǐ hǎo ma");
  assert.deepEqual(
    toks.filter((t) => t.tone > 0).map((t) => t.tone),
    [3, 3, 5]
  );
});

test("hasHanzi and shiftCuesOffset handle multilingual and offset adjustments", () => {
  assert.equal(hasHanzi("望亭台静立"), true);
  assert.equal(hasHanzi("我想要 fly away"), true);
  assert.equal(hasHanzi("Never let go"), false);

  const cues = [
    { start_sec: 1.0, end_sec: 4.0, zh: "A" },
    { start_sec: 5.5, end_sec: 9.0, zh: "B" },
  ];
  const plus = shiftCuesOffset(cues, 2.5);
  assert.equal(plus[0].start_sec, 3.5);
  assert.equal(plus[0].end_sec, 6.5);
  assert.equal(plus[1].start_sec, 8.0);

  const minus = shiftCuesOffset(cues, -3.0);
  assert.equal(minus[0].start_sec, 0);
  assert.equal(minus[0].end_sec, 1.0);
  assert.equal(minus[1].start_sec, 2.5);
});
