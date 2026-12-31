#!/usr/bin/env python3
"""Gera o dataset compacto de frequência de Hanzi e palavras do corpus Tatoeba.

Lê data/local/mandarim.db (corpus_sentences, vocab_items, hanzi) e
data/raw/cedict_ts.u8, normaliza Tradicional -> Simplificado, conta
frequências e exporta o mesmo JSON compacto para:
  - internal/coverage/data/frequency_corpus.json
  - apps/pwa/data/frequency_corpus.json
"""

from __future__ import annotations

import collections
import json
import os
import re
import sqlite3
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DB_PATH = ROOT / "data" / "local" / "mandarim.db"
CEDICT_PATH = ROOT / "data" / "raw" / "cedict_ts.u8"
OUT_GO = ROOT / "internal" / "coverage" / "data" / "frequency_corpus.json"
OUT_PWA = ROOT / "apps" / "pwa" / "data" / "frequency_corpus.json"

MAX_HANZI = 3500
MAX_WORDS = 5000
MAX_WORD_LEN = 6
HANZI_TAIL_RESERVE = 0.015  # 1.5% reserva assintótica de cauda longa (Zipf)
WORD_TAIL_RESERVE = 0.040   # 4.0% reserva assintótica de cauda longa (Zipf)

CEDICT_LINE_RE = re.compile(r"^(\S+)\s+(\S+)\s+\[")


def is_cjk(ch: str) -> bool:
    code = ord(ch)
    return 0x4E00 <= code <= 0x9FFF


def build_trad_to_simp_and_vocab(conn: sqlite3.Connection) -> tuple[dict[str, str], set[str]]:
    trad_counts: dict[str, collections.Counter[str]] = collections.defaultdict(collections.Counter)
    vocab: set[str] = set()

    cur = conn.cursor()

    # 1) hanzi table (1:1 literal -> traditional)
    for simp, trad in cur.execute("SELECT literal, traditional FROM hanzi"):
        if simp and trad and len(simp) == 1 and len(trad) == 1 and simp != trad:
            if is_cjk(simp) and is_cjk(trad):
                trad_counts[trad][simp] += 10

    # 2) vocab_items table
    for simp, trad in cur.execute("SELECT simplified, traditional FROM vocab_items"):
        if simp and all(is_cjk(c) for c in simp) and 1 <= len(simp) <= MAX_WORD_LEN:
            vocab.add(simp)
        if simp and trad and len(simp) == len(trad) and simp != trad:
            for s_ch, t_ch in zip(simp, trad):
                if s_ch != t_ch and is_cjk(s_ch) and is_cjk(t_ch):
                    trad_counts[t_ch][s_ch] += 5

    # 3) CC-CEDICT (high coverage for Traditional -> Simplified and word segmentation)
    if CEDICT_PATH.exists():
        with CEDICT_PATH.open("r", encoding="utf-8") as fh:
            for line in fh:
                if not line or line.startswith("#"):
                    continue
                m = CEDICT_LINE_RE.match(line)
                if not m:
                    continue
                trad, simp = m.group(1), m.group(2)
                if simp and all(is_cjk(c) for c in simp) and 1 <= len(simp) <= MAX_WORD_LEN:
                    vocab.add(simp)
                if len(simp) == len(trad) and simp != trad:
                    for s_ch, t_ch in zip(simp, trad):
                        if s_ch != t_ch and is_cjk(s_ch) and is_cjk(t_ch):
                            trad_counts[t_ch][s_ch] += 1

    # Pick most frequent simplified target for each traditional character,
    # excluding known ambiguous characters that are valid common simplified chars themselves.
    common_simp_keep = {
        "后", "面", "发", "干", "复", "台", "准", "里", "只", "松", "系", "游", "回", "云", "钟", "板", "谷", "向", "斗", "丑", "术", "历", "余", "胡", "舍",
        "么", "份", "座", "覆",
    }
    trad_to_simp: dict[str, str] = {}
    for t_ch, counter in trad_counts.items():
        if t_ch in common_simp_keep:
            continue
        best_s, _ = counter.most_common(1)[0]
        if best_s != t_ch:
            trad_to_simp[t_ch] = best_s

    return trad_to_simp, vocab


def segment_greedy_longest(text: str, vocab: set[str]) -> list[str]:
    tokens: list[str] = []
    n = len(text)
    i = 0
    while i < n:
        ch = text[i]
        if not is_cjk(ch):
            i += 1
            continue
        # Find contiguous CJK span end
        matched = None
        max_len = min(MAX_WORD_LEN, n - i)
        for length in range(max_len, 1, -1):
            cand = text[i : i + length]
            if not all(is_cjk(c) for c in cand):
                continue
            if cand in vocab:
                matched = cand
                break
        if matched is not None:
            tokens.append(matched)
            i += len(matched)
        else:
            tokens.append(ch)
            i += 1
    return tokens


def main() -> None:
    if not DB_PATH.exists():
        raise SystemExit(f"Banco SQLite não encontrado: {DB_PATH}")

    conn = sqlite3.connect(str(DB_PATH))
    try:
        trad_to_simp, vocab = build_trad_to_simp_and_vocab(conn)
        trans_table = str.maketrans(trad_to_simp)

        cur = conn.cursor()
        sentences = [row[0] for row in cur.execute("SELECT chinese_text FROM corpus_sentences WHERE chinese_text IS NOT NULL AND chinese_text != ''")]
    finally:
        conn.close()

    if not sentences:
        raise SystemExit("Nenhuma frase encontrada em corpus_sentences.")

    hanzi_counter: collections.Counter[str] = collections.Counter()
    word_counter: collections.Counter[str] = collections.Counter()

    for raw in sentences:
        norm = raw.translate(trans_table)
        for ch in norm:
            if is_cjk(ch):
                hanzi_counter[ch] += 1
        for tok in segment_greedy_longest(norm, vocab):
            word_counter[tok] += 1

    raw_h_sum = sum(hanzi_counter.values())
    raw_w_sum = sum(word_counter.values())

    h_total = round(raw_h_sum / (1.0 - HANZI_TAIL_RESERVE))
    w_total = round(raw_w_sum / (1.0 - WORD_TAIL_RESERVE))

    top_h = [[ch, cnt] for ch, cnt in hanzi_counter.most_common(MAX_HANZI)]
    top_w = [[w, cnt] for w, cnt in word_counter.most_common(MAX_WORDS)]

    payload = {
        "source": f"Tatoeba Mandarim ({len(sentences) // 1000}k frases) + reserva de cauda longa Zipf",
        "sentences": len(sentences),
        "h_total": h_total,
        "w_total": w_total,
        "h": top_h,
        "w": top_w,
    }

    raw_json = json.dumps(payload, ensure_ascii=False, separators=(",", ":"))

    for out_path in (OUT_GO, OUT_PWA):
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(raw_json, encoding="utf-8")

    h_cov = sum(cnt for _, cnt in top_h) / h_total * 100
    w_cov = sum(cnt for _, cnt in top_w) / w_total * 100

    print(f"Frases processadas: {len(sentences)}")
    print(f"Mapa Trad->Simp: {len(trad_to_simp)} chars | Vocab segmentação: {len(vocab)} termos")
    print(f"Hanzi únicos: {len(hanzi_counter)} | Top {len(top_h)} cobrem {h_cov:.2f}% (h_total={h_total})")
    print(f"Palavras únicas: {len(word_counter)} | Top {len(top_w)} cobrem {w_cov:.2f}% (w_total={w_total})")
    print(f"Top 10 Hanzi: {[(c, n, round(n/h_total*100, 2)) for c, n in top_h[:10]]}")
    print(f"Top 10 Palavras: {[(w, n, round(n/w_total*100, 2)) for w, n in top_w[:10]]}")
    for out_path in (OUT_GO, OUT_PWA):
        size_kb = os.path.getsize(out_path) / 1024.0
        print(f"Salvo: {out_path} ({size_kb:.1f} KB)")


if __name__ == "__main__":
    main()
