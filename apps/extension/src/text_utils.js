(function (root) {
  "use strict";

  const SENTENCE_DELIMITERS = new Set(["。", "！", "？", "；", "\n", "\r", "…"]);

  /**
   * Checks whether a single Unicode character (string of 1 code point) is a CJK Hanzi.
   */
  function isHanziChar(ch) {
    if (!ch || typeof ch !== "string") return false;
    const cp = ch.codePointAt(0);
    if (cp === undefined) return false;
    return (
      (cp >= 0x4e00 && cp <= 0x9fff) ||
      (cp >= 0x3400 && cp <= 0x4dbf) ||
      (cp >= 0x20000 && cp <= 0x323af) ||
      (cp >= 0xf900 && cp <= 0xfaff)
    );
  }

  /**
   * Converts a UTF-16 code-unit offset (from DOM Range) to a Unicode rune offset (used by Go).
   */
  function utf16OffsetToRuneOffset(str, utf16Offset) {
    if (!str) return 0;
    const clamped = Math.max(0, Math.min(utf16Offset, str.length));
    return Array.from(str.slice(0, clamped)).length;
  }

  /**
   * Extracts a clean sentence around utf16Offset delimited by Chinese sentence punctuation,
   * clamping to maxLen while preserving the exact relative rune cursor position.
   */
  function extractSentenceContext(fullText, utf16Offset, maxLen = 140) {
    if (!fullText || typeof fullText !== "string") {
      return { sentence: "", cursorRune: 0 };
    }

    const clampedOffset = Math.max(0, Math.min(utf16Offset, fullText.length - 1));

    let start = clampedOffset;
    while (start > 0 && !SENTENCE_DELIMITERS.has(fullText[start - 1])) {
      start--;
    }

    let end = clampedOffset;
    while (end < fullText.length && !SENTENCE_DELIMITERS.has(fullText[end])) {
      end++;
    }
    // Include trailing punctuation mark (e.g. 。) for natural sentence mining context
    if (end < fullText.length && fullText[end] !== "\n" && fullText[end] !== "\r") {
      end++;
    }

    if (end - start > maxLen) {
      const half = Math.floor(maxLen / 2);
      start = Math.max(start, clampedOffset - half);
      end = Math.min(end, start + maxLen);
      if (end - start < maxLen) {
        start = Math.max(0, end - maxLen);
      }
    }

    // Align start/end away from broken UTF-16 surrogate halves
    if (start > 0 && isLowSurrogate(fullText.charCodeAt(start))) {
      start--;
    }
    if (end < fullText.length && isLowSurrogate(fullText.charCodeAt(end))) {
      end++;
    }

    const rawSlice = fullText.slice(start, end);
    const leadingWs = rawSlice.length - rawSlice.trimStart().length;
    const trimmed = rawSlice.trim();
    const relUtf16 = Math.max(0, clampedOffset - start - leadingWs);
    const clampedRel = Math.min(relUtf16, trimmed.length);

    return {
      sentence: trimmed,
      cursorRune: utf16OffsetToRuneOffset(trimmed, clampedRel),
    };
  }

  function isLowSurrogate(codeUnit) {
    return codeUnit >= 0xdc00 && codeUnit <= 0xdfff;
  }

  /**
   * Escapes HTML special characters for safe Shadow DOM template rendering.
   */
  function escapeHTML(str) {
    if (str === null || str === undefined) return "";
    return String(str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  /**
   * Maps FSRS card_status to Portuguese badge label and CSS modifier.
   */
  function stateBadgeMeta(cardStatus) {
    switch (cardStatus) {
      case "new":
        return { label: "Na fila (Novo)", cls: "status-new" };
      case "learning":
      case "relearning":
        return { label: "Aprendendo", cls: "status-learning" };
      case "review":
        return { label: "Dominado", cls: "status-review" };
      default:
        return { label: "Não estudado", cls: "status-none" };
    }
  }

  const api = {
    isHanziChar,
    utf16OffsetToRuneOffset,
    extractSentenceContext,
    escapeHTML,
    stateBadgeMeta,
  };

  if (typeof module !== "undefined" && module.exports) {
    module.exports = api;
  }
  root.MandarimTextUtils = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
