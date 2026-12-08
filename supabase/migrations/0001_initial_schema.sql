-- ==============================================================================
-- Mandarim Lab — Migration 0001: Initial Schema (PostgreSQL / Supabase)
-- Arquitetura HANZI-FIRST (Caractere -> Palavra -> Classe Gramatical / Frase)
-- Baseado na inspeção real de: "Anki Xiehanzi - New HSK (2025).apkg"
-- + CC-CEDICT + Make Me a Hanzi + FSRS v5 + Sentence Mining
-- ==============================================================================

BEGIN;

-- Extensões úteis no Supabase/PostgreSQL
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- ==============================================================================
-- 1. ENUMS DE DOMÍNIO
-- ==============================================================================

-- Tipo de entidade estudada no card FSRS (Hanzi individual primeiro, depois Palavra/Vocab)
CREATE TYPE card_subject_type AS ENUM (
    'hanzi',
    'vocab'
);

-- Facetas de estudo inspiradas nos 4 notetypes reais do deck Xiehanzi:
-- 'meaning' (Reconhecimento/Significado), 'pinyin' (Pronúncia/Tons),
-- 'audio' (Compreensão Auditiva), 'write' (Escrita de Hanzi), 'sentence' (Frase minerada)
CREATE TYPE card_facet AS ENUM (
    'meaning',
    'pinyin',
    'audio',
    'write',
    'sentence'
);

-- Estados oficiais do algoritmo FSRS (0=New, 1=Learning, 2=Review, 3=Relearning)
CREATE TYPE fsrs_state AS ENUM (
    'new',
    'learning',
    'review',
    'relearning'
);

-- Origem de uma frase/item minerado (extensão web, tradutor de jogos, manual, importação)
CREATE TYPE mining_source_type AS ENUM (
    'anki_import',
    'web_extension',
    'game_ocr',
    'manual'
);

-- ==============================================================================
-- 2. CAMADA LEXICAL COMPARTILHADA (HANZI -> PALAVRA -> TIPO DE PALAVRA)
-- ==============================================================================

-- 2.1 Camada 1 (Base Atômica): Caracteres Hanzi individuais
-- Populado inicialmente com todos os caracteres únicos extraídos do .apkg (~2.9k–3k Hanzi do HSK 1-9)
-- e enriquecido na M2 com Make Me a Hanzi (radicais, decomposição IDS e traços SVG) + CC-CEDICT single-char.
CREATE TABLE hanzi (
    literal             TEXT PRIMARY KEY CHECK (char_length(literal) = 1),
    traditional         TEXT,
    pinyin_readings     TEXT[] NOT NULL DEFAULT '{}', -- Ex.: {"zhōng", "zhòng"}
    zhuyin_readings     TEXT[] NOT NULL DEFAULT '{}', -- Ex.: {"ㄓㄨㄥ", "ㄓㄨㄥˋ"}
    meanings_en         TEXT[] NOT NULL DEFAULT '{}', -- Significados nucleares do caractere isolado
    meanings_pt         TEXT[] NOT NULL DEFAULT '{}', -- Espaço nativo para significados em PT-BR
    pos_tags            TEXT[] NOT NULL DEFAULT '{}', -- Classes gramaticais quando o Hanzi atua como palavra monossilábica
    radical             TEXT,
    stroke_count        SMALLINT,
    decomposition       TEXT,       -- Ideographic Description Sequence (ex.: ⿰亻尔)
    etymology           JSONB,      -- {"type": "pictophonetic", "phonetic": "...", "semantic": "...", "hint": "..."}
    strokes_svg         JSONB,      -- Vetores SVG dos traços e medianas (Make Me a Hanzi graphics.txt)
    audio_storage_key   TEXT,       -- Áudio do caractere isolado quando disponível (ex.: "cmn/cmn-中.mp3")
    hsk_level_min       SMALLINT CHECK (hsk_level_min BETWEEN 1 AND 7), -- Menor nível HSK (1..7) onde este Hanzi aparece
    frequency_rank      INTEGER,
    is_standalone_word  BOOLEAN NOT NULL DEFAULT false, -- true se também existe como entrada de 1 caractere no HSK/dicionário
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hanzi_hsk_min ON hanzi (hsk_level_min);
CREATE INDEX idx_hanzi_radical ON hanzi (radical);

-- 2.2 Base completa do dicionário aberto CC-CEDICT (~120k+ entradas para cobertura 100% no hover/OCR)
CREATE TABLE cedict_entries (
    id              BIGSERIAL PRIMARY KEY,
    simplified      TEXT NOT NULL,
    traditional     TEXT NOT NULL,
    char_length     SMALLINT GENERATED ALWAYS AS (char_length(simplified)) STORED,
    pinyin_numbered TEXT NOT NULL,              -- Formato original CC-CEDICT: "zhong1 guo2"
    pinyin_marks    TEXT NOT NULL,              -- Convertido com marcas tonais: "Zhōngguó"
    pos_tags        TEXT[] NOT NULL DEFAULT '{}', -- Extraído/inferido (ex.: CL/classificador, verbo, nome próprio)
    definitions     TEXT[] NOT NULL,            -- Lista de glosas
    classifiers     TEXT[] NOT NULL DEFAULT '{}',
    variant_of      TEXT,
    raw_line        TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (simplified, traditional, pinyin_numbered)
);

CREATE INDEX idx_cedict_simplified ON cedict_entries (simplified);
CREATE INDEX idx_cedict_traditional ON cedict_entries (traditional);
CREATE INDEX idx_cedict_pinyin_trgm ON cedict_entries USING gin (pinyin_marks gin_trgm_ops);

-- 2.3 Camada 2 & 3: Palavras Compostas / Vocabulário Curado + Classe Gramatical (PoS)
-- Deduplicado das 11.073 entradas do New HSK 2025 por (simplified, traditional, pinyin) + palavras mineradas.
CREATE TABLE vocab_items (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    simplified          TEXT NOT NULL,
    traditional         TEXT NOT NULL,
    pinyin              TEXT NOT NULL,          -- Ex.: "fāzhǎn" (campo [2] Pinyin do .apkg)
    pinyin_numbered     TEXT,                   -- Ex.: "fa1 zhan3"
    zhuyin              TEXT,                   -- Ex.: "ㄈㄚ ㄓㄢˇ" (campo [3] Zhuyin do .apkg)
    pos_tags            TEXT[] NOT NULL DEFAULT '{}', -- Camada 3 (Tipo de Palavra): {"动", "名"} normalizado do campo [4] PoS
    meanings_en         TEXT[] NOT NULL DEFAULT '{}', -- Lista limpa extraída dos <li> do campo [5] Meaning
    meanings_pt         TEXT[] NOT NULL DEFAULT '{}', -- Espaço nativo para traduções PT-BR
    meaning_raw_html    TEXT,                   -- Backup auditável do HTML estruturado original do .apkg
    hsk_level_min       SMALLINT CHECK (hsk_level_min BETWEEN 1 AND 7), -- 1..6 = HSK 1..6; 7 = HSK 7-9
    hsk_levels          SMALLINT[] NOT NULL DEFAULT '{}',               -- Ex.: {1, 7} quando listada em múltiplos níveis
    audio_storage_key   TEXT,                   -- Ex.: "cmn/cmn-发展.mp3" no bucket Supabase Storage
    audio_original_name TEXT,                   -- Ex.: "cmn-发展.mp3" extraído de [sound:cmn-发展.mp3]
    char_length         SMALLINT GENERATED ALWAYS AS (char_length(simplified)) STORED,
    anki_guid           TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (simplified, traditional, pinyin)
);

CREATE INDEX idx_vocab_simplified ON vocab_items (simplified);
CREATE INDEX idx_vocab_traditional ON vocab_items (traditional);
CREATE INDEX idx_vocab_hsk_min ON vocab_items (hsk_level_min);
CREATE INDEX idx_vocab_pos_tags ON vocab_items USING gin (pos_tags);
CREATE INDEX idx_vocab_pinyin_trgm ON vocab_items USING gin (pinyin gin_trgm_ops);

-- 2.4 Grafo Estrutural Palavra <-> Hanzi (Ordem exata de composição)
-- Essencial tanto para:
--  (a) Decompor qualquer palavra em seus Hanzi constituintes no popup de 3 camadas.
--  (b) Regra de Gating "Hanzi-First": verificar se todos os `hanzi_char` de uma palavra já foram aprendidos pelo usuário!
CREATE TABLE vocab_hanzi_map (
    vocab_id    UUID NOT NULL REFERENCES vocab_items(id) ON DELETE CASCADE,
    position    SMALLINT NOT NULL, -- Índice 0-based do caractere dentro de `simplified`
    hanzi_char  TEXT NOT NULL REFERENCES hanzi(literal) ON DELETE RESTRICT,
    PRIMARY KEY (vocab_id, position)
);

CREATE INDEX idx_vocab_hanzi_char ON vocab_hanzi_map (hanzi_char);

-- 2.5 Ocorrências oficiais no New HSK (2025) preservando 100% das 11.073 linhas do .apkg
CREATE TABLE hsk_syllabus_entries (
    id              BIGSERIAL PRIMARY KEY,
    vocab_id        UUID NOT NULL REFERENCES vocab_items(id) ON DELETE CASCADE,
    hsk_level       SMALLINT NOT NULL CHECK (hsk_level BETWEEN 1 AND 7), -- 7 representa "HSK 7-9"
    hsk_label       TEXT NOT NULL,      -- "HSK 1" .. "HSK 6", "HSK 7-9"
    pos_raw         TEXT,               -- Campo [4] PoS exato daquela entrada no nível (ex.: "形、介、（动、量）")
    deck_order      INTEGER NOT NULL,   -- Ordem de aparição no deck original
    anki_note_id    BIGINT,
    UNIQUE (vocab_id, hsk_level, pos_raw)
);

CREATE INDEX idx_hsk_syllabus_level ON hsk_syllabus_entries (hsk_level, deck_order);

-- ==============================================================================
-- 3. CAMADA DO USUÁRIO (HANZI-FIRST SRS, SENTENCE MINING & FSRS v5)
-- ==============================================================================

-- 3.1 Configurações por usuário (incluindo controle do Gating Hanzi-First)
CREATE TABLE user_settings (
    user_id                     UUID PRIMARY KEY REFERENCES auth.users(id) ON DELETE CASCADE,
    daily_new_hanzi_limit       SMALLINT NOT NULL DEFAULT 10,
    daily_new_vocab_limit       SMALLINT NOT NULL DEFAULT 15,
    daily_review_limit          SMALLINT NOT NULL DEFAULT 200,
    -- Regra Hanzi-First: uma palavra composta só é liberada na fila de novos cards quando todos
    -- os seus Hanzi já atingiram pelo menos o estado/estabilidade mínima configurada abaixo:
    enforce_hanzi_first_gate    BOOLEAN NOT NULL DEFAULT true,
    hanzi_unlock_min_stability  DOUBLE PRECISION NOT NULL DEFAULT 1.0, -- Ex.: >= 1 dia de estabilidade FSRS (ou já revisado)
    desired_retention           NUMERIC(4,3) NOT NULL DEFAULT 0.900 CHECK (desired_retention > 0.700 AND desired_retention < 0.990),
    fsrs_weights                DOUBLE PRECISION[] NOT NULL DEFAULT ARRAY[
        0.40255, 1.18385, 3.173, 15.69105, 7.1949, 0.5345, 1.4604, 0.0046,
        1.54575, 0.1192, 1.01925, 1.9395, 0.11, 0.29605, 2.2698, 0.2315,
        2.9898, 0.51655, 0.6621
    ]::DOUBLE PRECISION[], -- Pesos padrão FSRS-5 (19 parâmetros)
    enabled_hanzi_facets        card_facet[] NOT NULL DEFAULT ARRAY['meaning', 'write']::card_facet[],
    enabled_vocab_facets        card_facet[] NOT NULL DEFAULT ARRAY['meaning', 'audio']::card_facet[],
    show_traditional            BOOLEAN NOT NULL DEFAULT true,
    show_zhuyin                 BOOLEAN NOT NULL DEFAULT false,
    created_at                  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 3.2 Frases de Contexto / Sentence Mining (vindas da extensão MV3, futuro Game OCR ou adição manual)
CREATE TABLE sentences (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             UUID REFERENCES auth.users(id) ON DELETE CASCADE, -- NULL se frase pública/global
    target_hanzi        TEXT REFERENCES hanzi(literal) ON DELETE SET NULL,
    target_vocab_id     UUID REFERENCES vocab_items(id) ON DELETE SET NULL,
    chinese_text        TEXT NOT NULL,
    target_word_text    TEXT,               -- Palavra/Hanzi destacado em contexto
    target_pos          TEXT,               -- Classe gramatical observada/selecionada no contexto
    pinyin_text         TEXT,
    translation_text    TEXT,
    audio_storage_key   TEXT,
    screenshot_key      TEXT,               -- Futuro suporte a captura de frame do Game Translator
    source_type         mining_source_type NOT NULL DEFAULT 'manual',
    source_title        TEXT,               -- Título da página web / nome do jogo
    source_url          TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_sentences_user ON sentences (user_id, created_at DESC);
CREATE INDEX idx_sentences_vocab ON sentences (target_vocab_id);
CREATE INDEX idx_sentences_hanzi ON sentences (target_hanzi);

-- 3.3 Cards FSRS Polimórficos (Hanzi Card OU Vocab Card)
-- Garante por constraint CHECK que todo card aponta exatamente para UM `hanzi_literal` (estudo atômico de caractere)
-- OU para UM `vocab_id` (estudo de palavra/frase).
CREATE TABLE cards (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    subject_type    card_subject_type NOT NULL,
    hanzi_literal   TEXT REFERENCES hanzi(literal) ON DELETE CASCADE,
    vocab_id        UUID REFERENCES vocab_items(id) ON DELETE CASCADE,
    sentence_id     UUID REFERENCES sentences(id) ON DELETE SET NULL,
    facet           card_facet NOT NULL DEFAULT 'meaning',

    -- Parâmetros de estado FSRS v5
    state           fsrs_state NOT NULL DEFAULT 'new',
    due_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    stability       DOUBLE PRECISION NOT NULL DEFAULT 0,
    difficulty      DOUBLE PRECISION NOT NULL DEFAULT 0,
    elapsed_days    INTEGER NOT NULL DEFAULT 0,
    scheduled_days  INTEGER NOT NULL DEFAULT 0,
    reps            INTEGER NOT NULL DEFAULT 0,
    lapses          INTEGER NOT NULL DEFAULT 0,
    learning_step   SMALLINT NOT NULL DEFAULT 0,
    last_review_at  TIMESTAMPTZ,

    is_suspended    BOOLEAN NOT NULL DEFAULT false,
    is_buried       BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

    -- Integridade estrita do sujeito polimórfico:
    CONSTRAINT chk_card_subject_target CHECK (
        (subject_type = 'hanzi' AND hanzi_literal IS NOT NULL AND vocab_id IS NULL) OR
        (subject_type = 'vocab' AND vocab_id IS NOT NULL AND hanzi_literal IS NULL)
    ),
    UNIQUE NULLS NOT DISTINCT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id)
);

-- Índices críticos para fila de estudo diária FSRS e checagem rápida do Gate Hanzi-First
CREATE INDEX idx_cards_study_queue
    ON cards (user_id, subject_type, state, due_at)
    WHERE is_suspended = false AND is_buried = false;

CREATE INDEX idx_cards_user_hanzi ON cards (user_id, hanzi_literal) WHERE subject_type = 'hanzi';
CREATE INDEX idx_cards_user_vocab ON cards (user_id, vocab_id) WHERE subject_type = 'vocab';

-- 3.4 View Auxiliar: Verificação de Desbloqueio Hanzi-First para Palavras (`v_user_vocab_readiness`)
-- Para cada usuário e palavra, informa quantos Hanzi compõem a palavra e quantos o usuário já estudou
-- (reps > 0 e stability >= user_settings.hanzi_unlock_min_stability).
CREATE VIEW v_user_vocab_hanzi_progress AS
SELECT
    u.user_id,
    vhm.vocab_id,
    COUNT(DISTINCT vhm.hanzi_char) AS total_unique_hanzi,
    COUNT(DISTINCT vhm.hanzi_char) FILTER (
        WHERE hc.reps > 0 AND hc.stability >= u.hanzi_unlock_min_stability
    ) AS unlocked_hanzi_count,
    BOOL_AND(
        COALESCE(hc.reps > 0 AND hc.stability >= u.hanzi_unlock_min_stability, false)
    ) AS all_hanzi_ready
FROM user_settings u
CROSS JOIN vocab_hanzi_map vhm
LEFT JOIN LATERAL (
    SELECT MAX(c.reps) AS reps, MAX(c.stability) AS stability
    FROM cards c
    WHERE c.user_id = u.user_id
      AND c.subject_type = 'hanzi'
      AND c.hanzi_literal = vhm.hanzi_char
) hc ON true
GROUP BY u.user_id, vhm.vocab_id;

-- 3.5 Histórico Imutável de Revisões (`review_logs`) — compatível com otimizador FSRS
CREATE TABLE review_logs (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    card_id             UUID NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
    user_id             UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    rating              SMALLINT NOT NULL CHECK (rating BETWEEN 1 AND 4), -- 1=Again, 2=Hard, 3=Good, 4=Easy
    state_before        fsrs_state NOT NULL,
    stability_before    DOUBLE PRECISION NOT NULL,
    difficulty_before   DOUBLE PRECISION NOT NULL,
    elapsed_days        INTEGER NOT NULL,
    scheduled_days      INTEGER NOT NULL,
    review_duration_ms  INTEGER CHECK (review_duration_ms >= 0),
    reviewed_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_review_logs_user_date ON review_logs (user_id, reviewed_at DESC);
CREATE INDEX idx_review_logs_card ON review_logs (card_id, reviewed_at DESC);

-- ==============================================================================
-- 4. ROW LEVEL SECURITY (RLS - SUPABASE)
-- ==============================================================================

ALTER TABLE hanzi ENABLE ROW LEVEL SECURITY;
ALTER TABLE cedict_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE vocab_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE vocab_hanzi_map ENABLE ROW LEVEL SECURITY;
ALTER TABLE hsk_syllabus_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE sentences ENABLE ROW LEVEL SECURITY;
ALTER TABLE cards ENABLE ROW LEVEL SECURITY;
ALTER TABLE review_logs ENABLE ROW LEVEL SECURITY;

-- Catálogo lexical é legível por usuários autenticados (escrita restrita a service_role / backend Go)
CREATE POLICY "Lexical catalog readable by authenticated users" ON hanzi
    FOR SELECT TO authenticated USING (true);

CREATE POLICY "CEDICT readable by authenticated users" ON cedict_entries
    FOR SELECT TO authenticated USING (true);

CREATE POLICY "Vocab readable by authenticated users" ON vocab_items
    FOR SELECT TO authenticated USING (true);

CREATE POLICY "Vocab-Hanzi map readable by authenticated users" ON vocab_hanzi_map
    FOR SELECT TO authenticated USING (true);

CREATE POLICY "HSK syllabus readable by authenticated users" ON hsk_syllabus_entries
    FOR SELECT TO authenticated USING (true);

-- Dados pessoais isolados por auth.uid()
CREATE POLICY "Users manage own settings" ON user_settings
    FOR ALL TO authenticated
    USING (auth.uid() = user_id)
    WITH CHECK (auth.uid() = user_id);

CREATE POLICY "Users read public or own sentences" ON sentences
    FOR SELECT TO authenticated
    USING (user_id IS NULL OR auth.uid() = user_id);

CREATE POLICY "Users write own sentences" ON sentences
    FOR ALL TO authenticated
    USING (auth.uid() = user_id)
    WITH CHECK (auth.uid() = user_id);

CREATE POLICY "Users manage own cards" ON cards
    FOR ALL TO authenticated
    USING (auth.uid() = user_id)
    WITH CHECK (auth.uid() = user_id);

CREATE POLICY "Users manage own review logs" ON review_logs
    FOR ALL TO authenticated
    USING (auth.uid() = user_id)
    WITH CHECK (auth.uid() = user_id);

COMMIT;
