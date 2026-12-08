-- ==============================================================================
-- Mandarim Lab — Migration 0002: Kangxi Radicals (PT-BR), Confusable Hanzi & Tatoeba Corpus
-- ==============================================================================

BEGIN;

-- 1. Atlas dos 214 Radicais de Kangxi (com variantes gráficas e significado em Português)
CREATE TABLE IF NOT EXISTS public.radicals (
    radical         TEXT PRIMARY KEY,
    kangxi_number   SMALLINT NOT NULL CHECK (kangxi_number BETWEEN 1 AND 214),
    variants        TEXT[] NOT NULL DEFAULT '{}',
    stroke_count    SMALLINT NOT NULL CHECK (stroke_count BETWEEN 1 AND 17),
    pinyin          TEXT NOT NULL,
    name_pt         TEXT NOT NULL,
    meaning_pt      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_radicals_strokes ON public.radicals (stroke_count, kangxi_number);

-- 2. Caracteres Sósias / Confundíveis ("Não Confunda!" — curados globais + confusões pessoais do usuário)
CREATE TABLE IF NOT EXISTS public.hanzi_confusables (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID REFERENCES auth.users(id) ON DELETE CASCADE, -- NULL = par global curado
    hanzi_a     TEXT NOT NULL REFERENCES public.hanzi(literal) ON DELETE CASCADE,
    hanzi_b     TEXT NOT NULL REFERENCES public.hanzi(literal) ON DELETE CASCADE,
    kind        TEXT NOT NULL DEFAULT 'visual' CHECK (kind IN ('visual', 'phonetic', 'user')),
    note_pt     TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_confusable_distinct CHECK (hanzi_a <> hanzi_b),
    UNIQUE NULLS NOT DISTINCT (user_id, hanzi_a, hanzi_b)
);

CREATE INDEX IF NOT EXISTS idx_confusables_lookup ON public.hanzi_confusables (hanzi_a, user_id);

-- 3. Corpus de Frases Reais Tatoeba (Mandarim -> Português / Inglês) com índice GIN para filtro i+1
CREATE TABLE IF NOT EXISTS public.corpus_sentences (
    tatoeba_id      BIGINT PRIMARY KEY,
    chinese_text    TEXT NOT NULL,
    pinyin_text     TEXT NOT NULL,
    translation_pt  TEXT,
    translation_en  TEXT,
    hanzi_chars     TEXT[] NOT NULL,
    char_len        SMALLINT NOT NULL,
    hsk_max_level   SMALLINT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_corpus_sentences_hanzi_gin
    ON public.corpus_sentences USING gin (hanzi_chars);

CREATE INDEX IF NOT EXISTS idx_corpus_sentences_pt
    ON public.corpus_sentences (char_len)
    WHERE translation_pt IS NOT NULL;

-- 4. Row Level Security (RLS)
ALTER TABLE public.radicals ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.hanzi_confusables ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.corpus_sentences ENABLE ROW LEVEL SECURITY;

CREATE POLICY "Radicals readable by authenticated users" ON public.radicals
    FOR SELECT TO authenticated USING (true);

CREATE POLICY "Corpus sentences readable by authenticated users" ON public.corpus_sentences
    FOR SELECT TO authenticated USING (true);

CREATE POLICY "Users read global or own confusables" ON public.hanzi_confusables
    FOR SELECT TO authenticated
    USING (user_id IS NULL OR auth.uid() = user_id);

CREATE POLICY "Users manage own confusables" ON public.hanzi_confusables
    FOR ALL TO authenticated
    USING (auth.uid() = user_id)
    WITH CHECK (auth.uid() = user_id);

COMMIT;
