-- ==============================================================================
-- Mandarim Lab — Migration 0005: Mobile Pleco Dictionary, Offline Pack & Games
-- RPCs seguras para busca híbrida (online 125k+ / offline HSK), escrita SVG,
-- mineração em 1 clique no celular e geração offline dos 3 mini-games.
-- ==============================================================================

BEGIN;

CREATE OR REPLACE FUNCTION public.strip_pinyin_search(p_text TEXT)
RETURNS TEXT
LANGUAGE sql
IMMUTABLE
AS $$
    SELECT translate(
        lower(regexp_replace(COALESCE(p_text, ''), '[0-9[:space:]''’·.,-]+', '', 'g')),
        'āáǎàēéěèīíǐìōóǒòūúǔùǖǘǚǜüv',
        'aaaaeeeeiiiioooouuuuuuuuuu'
    );
$$;

GRANT EXECUTE ON FUNCTION public.strip_pinyin_search(TEXT) TO authenticated;

-- 1. Busca Universal Online no Dicionário (HSK Vocab + Hanzi + 125k CC-CEDICT)
CREATE OR REPLACE FUNCTION public.search_mobile_dictionary(
    p_query TEXT,
    p_limit INT DEFAULT 25
)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY INVOKER
AS $$
DECLARE
    v_uid    UUID := auth.uid();
    v_q      TEXT := btrim(COALESCE(p_query, ''));
    v_limit  INT  := LEAST(GREATEST(COALESCE(p_limit, 25), 1), 60);
    v_py     TEXT;
    v_hits   JSONB := '[]'::jsonb;
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;
    IF v_q = '' THEN
        RETURN jsonb_build_object('query', v_q, 'hits', '[]'::jsonb);
    END IF;

    v_py := public.strip_pinyin_search(v_q);

    WITH combined AS (
        SELECT
            'vocab'::text AS kind,
            ''::text AS literal,
            v.simplified,
            v.traditional,
            v.pinyin,
            to_jsonb(v.meanings_en) AS meanings_en,
            to_jsonb(v.meanings_pt) AS meanings_pt,
            to_jsonb(v.pos_tags) AS pos_tags,
            ''::text AS radical,
            0::smallint AS stroke_count,
            COALESCE(v.hsk_level_min, 0) AS hsk_level_min,
            public.safe_audio_storage_key(COALESCE(v.audio_storage_key, '')) AS audio_key,
            COALESCE((
                SELECT c.state::text FROM public.cards c
                WHERE c.user_id = v_uid AND c.subject_type = 'vocab' AND c.vocab_id = v.id
                ORDER BY c.stability DESC LIMIT 1
            ), 'none') AS card_status,
            CASE
                WHEN v.simplified = v_q OR v.traditional = v_q THEN 1000
                WHEN v.simplified LIKE v_q || '%' THEN 880
                WHEN v_py <> '' AND public.strip_pinyin_search(v.pinyin) = v_py THEN 840
                WHEN v_py <> '' AND public.strip_pinyin_search(v.pinyin) LIKE v_py || '%' THEN 700
                ELSE 600
            END AS score
        FROM public.vocab_items v
        WHERE v.simplified = v_q
           OR v.traditional = v_q
           OR v.simplified LIKE '%' || v_q || '%'
           OR v.traditional LIKE '%' || v_q || '%'
           OR (v_py <> '' AND public.strip_pinyin_search(v.pinyin) LIKE v_py || '%')
           OR EXISTS (SELECT 1 FROM unnest(v.meanings_en) m WHERE m ILIKE '%' || v_q || '%')
           OR EXISTS (SELECT 1 FROM unnest(v.meanings_pt) m WHERE m ILIKE '%' || v_q || '%')

        UNION ALL

        SELECT
            'hanzi'::text AS kind,
            h.literal,
            h.literal AS simplified,
            COALESCE(h.traditional, h.literal) AS traditional,
            COALESCE(h.pinyin_readings[1], '') AS pinyin,
            to_jsonb(h.meanings_en) AS meanings_en,
            to_jsonb(h.meanings_pt) AS meanings_pt,
            to_jsonb(h.pos_tags) AS pos_tags,
            COALESCE(h.radical, '') AS radical,
            COALESCE(h.stroke_count, 0) AS stroke_count,
            COALESCE(h.hsk_level_min, 0) AS hsk_level_min,
            public.safe_audio_storage_key(COALESCE(h.audio_storage_key, '')) AS audio_key,
            COALESCE((
                SELECT c.state::text FROM public.cards c
                WHERE c.user_id = v_uid AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
                ORDER BY c.stability DESC LIMIT 1
            ), 'none') AS card_status,
            CASE
                WHEN h.literal = v_q OR h.traditional = v_q THEN 950
                WHEN v_py <> '' AND EXISTS (SELECT 1 FROM unnest(h.pinyin_readings) pr WHERE public.strip_pinyin_search(pr) = v_py) THEN 770
                ELSE 580
            END AS score
        FROM public.hanzi h
        WHERE h.literal = v_q
           OR h.traditional = v_q
           OR (v_py <> '' AND EXISTS (SELECT 1 FROM unnest(h.pinyin_readings) pr WHERE public.strip_pinyin_search(pr) LIKE v_py || '%'))
           OR EXISTS (SELECT 1 FROM unnest(h.meanings_en) m WHERE m ILIKE '%' || v_q || '%')
           OR EXISTS (SELECT 1 FROM unnest(h.meanings_pt) m WHERE m ILIKE '%' || v_q || '%')

        UNION ALL

        SELECT
            'cedict'::text AS kind,
            ''::text AS literal,
            ce.simplified,
            ce.traditional,
            ce.pinyin_marks AS pinyin,
            to_jsonb(ce.definitions) AS meanings_en,
            '[]'::jsonb AS meanings_pt,
            to_jsonb(ce.pos_tags) AS pos_tags,
            ''::text AS radical,
            0::smallint AS stroke_count,
            0::smallint AS hsk_level_min,
            ''::text AS audio_key,
            'none'::text AS card_status,
            CASE
                WHEN ce.simplified = v_q OR ce.traditional = v_q THEN 850
                WHEN ce.simplified LIKE v_q || '%' THEN 740
                WHEN v_py <> '' AND public.strip_pinyin_search(ce.pinyin_marks) = v_py THEN 710
                ELSE 520
            END AS score
        FROM public.cedict_entries ce
        WHERE (
            ce.simplified = v_q
            OR ce.traditional = v_q
            OR ce.simplified LIKE '%' || v_q || '%'
            OR (v_py <> '' AND public.strip_pinyin_search(ce.pinyin_marks) LIKE v_py || '%')
            OR EXISTS (SELECT 1 FROM unnest(ce.definitions) d WHERE d ILIKE '%' || v_q || '%')
        )
        LIMIT 80
    ),
    ranked AS (
        SELECT *
        FROM combined
        ORDER BY score DESC,
                 CASE WHEN hsk_level_min = 0 THEN 99 ELSE hsk_level_min END ASC,
                 char_length(simplified) ASC,
                 simplified ASC
        LIMIT v_limit
    )
    SELECT COALESCE(jsonb_agg(
        jsonb_build_object(
            'kind', r.kind,
            'literal', r.literal,
            'simplified', r.simplified,
            'traditional', r.traditional,
            'pinyin', r.pinyin,
            'meanings_en', r.meanings_en,
            'meanings_pt', r.meanings_pt,
            'pos_tags', r.pos_tags,
            'radical', r.radical,
            'stroke_count', r.stroke_count,
            'hsk_level_min', r.hsk_level_min,
            'audio_storage_key', r.audio_key,
            'card_status', r.card_status
        )
    ), '[]'::jsonb)
    INTO v_hits
    FROM ranked r;

    RETURN jsonb_build_object('query', v_q, 'hits', v_hits);
END;
$$;

-- 2. Detalhes completos de um Hanzi no Celular (Traços SVG + Sósias + Família + Frases Tatoeba)
CREATE OR REPLACE FUNCTION public.get_mobile_hanzi_detail(p_literal TEXT)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY INVOKER
AS $$
DECLARE
    v_uid      UUID := auth.uid();
    v_lit      TEXT := btrim(COALESCE(p_literal, ''));
    v_hanzi    JSONB;
    v_confs    JSONB := '[]'::jsonb;
    v_words    JSONB := '[]'::jsonb;
    v_examples JSONB := '[]'::jsonb;
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;
    IF char_length(v_lit) <> 1 THEN
        RAISE EXCEPTION 'invalid hanzi literal';
    END IF;

    SELECT jsonb_build_object(
        'literal', h.literal,
        'traditional', COALESCE(h.traditional, h.literal),
        'pinyin_readings', to_jsonb(h.pinyin_readings),
        'meanings_en', to_jsonb(h.meanings_en),
        'meanings_pt', to_jsonb(h.meanings_pt),
        'radical', COALESCE(h.radical, ''),
        'stroke_count', COALESCE(h.stroke_count, 0),
        'decomposition', COALESCE(h.decomposition, ''),
        'strokes_svg', h.strokes_svg,
        'audio_storage_key', public.safe_audio_storage_key(COALESCE(h.audio_storage_key, '')),
        'hsk_level_min', COALESCE(h.hsk_level_min, 0),
        'card_status', COALESCE((
            SELECT c.state::text FROM public.cards c
            WHERE c.user_id = v_uid AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
            ORDER BY c.stability DESC LIMIT 1
        ), 'none')
    )
    INTO v_hanzi
    FROM public.hanzi h
    WHERE h.literal = v_lit;

    IF v_hanzi IS NULL THEN
        RETURN jsonb_build_object('found', false);
    END IF;

    SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_confs
    FROM (
        SELECT jsonb_build_object(
            'literal', cf.hanzi_b,
            'pinyin', COALESCE(hb.pinyin_readings[1], ''),
            'meaning', COALESCE(hb.meanings_en[1], ''),
            'note_pt', COALESCE(cf.note_pt, '')
        ) AS obj
        FROM public.hanzi_confusables cf
        JOIN public.hanzi hb ON hb.literal = cf.hanzi_b
        WHERE cf.hanzi_a = v_lit
          AND (cf.user_id IS NULL OR cf.user_id = v_uid)
        ORDER BY (cf.user_id IS NOT NULL) DESC, cf.hanzi_b ASC
        LIMIT 6
    ) sub;

    SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_words
    FROM (
        SELECT jsonb_build_object(
            'simplified', v.simplified,
            'traditional', v.traditional,
            'pinyin', v.pinyin,
            'meanings_en', to_jsonb(v.meanings_en),
            'hsk_level_min', COALESCE(v.hsk_level_min, 0),
            'audio_storage_key', public.safe_audio_storage_key(COALESCE(v.audio_storage_key, ''))
        ) AS obj
        FROM public.vocab_items v
        JOIN public.vocab_hanzi_map m ON m.vocab_id = v.id
        WHERE m.hanzi_char = v_lit
        GROUP BY v.id
        ORDER BY COALESCE(v.hsk_level_min, 99) ASC, char_length(v.simplified) ASC
        LIMIT 12
    ) sub;

    SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_examples
    FROM (
        SELECT jsonb_build_object(
            'tatoeba_id', cs.tatoeba_id,
            'chinese_text', cs.chinese_text,
            'pinyin_text', cs.pinyin_text,
            'translation_pt', COALESCE(cs.translation_pt, ''),
            'translation_en', COALESCE(cs.translation_en, '')
        ) AS obj
        FROM public.corpus_sentences cs
        WHERE cs.hanzi_chars @> ARRAY[v_lit]
        ORDER BY (cs.translation_pt IS NOT NULL) DESC,
                 COALESCE(cs.hsk_max_level, 7) ASC,
                 cs.char_len ASC
        LIMIT 3
    ) sub;

    RETURN jsonb_build_object(
        'found', true,
        'hanzi', v_hanzi,
        'confusables', v_confs,
        'related_words', v_words,
        'examples', v_examples
    );
END;
$$;

-- 3. Pacote Compacto Offline de Dicionário, Escrita SVG, Radicais & Jogos
CREATE OR REPLACE FUNCTION public.get_mobile_offline_dictionary_pack(
    p_hsk_max INT DEFAULT 3,
    p_limit   INT DEFAULT 1200
)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY INVOKER
AS $$
DECLARE
    v_uid       UUID := auth.uid();
    v_hsk       INT  := LEAST(GREATEST(COALESCE(p_hsk_max, 3), 1), 7);
    v_limit     INT  := LEAST(GREATEST(COALESCE(p_limit, 1200), 100), 3500);
    v_hanzi     JSONB := '[]'::jsonb;
    v_vocab     JSONB := '[]'::jsonb;
    v_radicals  JSONB := '[]'::jsonb;
    v_confs     JSONB := '[]'::jsonb;
    v_sentences JSONB := '[]'::jsonb;
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;

    SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_hanzi
    FROM (
        SELECT jsonb_build_object(
            'literal', h.literal,
            'traditional', COALESCE(h.traditional, h.literal),
            'pinyin_readings', to_jsonb(h.pinyin_readings),
            'meanings_en', to_jsonb(h.meanings_en),
            'meanings_pt', to_jsonb(h.meanings_pt),
            'radical', COALESCE(h.radical, ''),
            'stroke_count', COALESCE(h.stroke_count, 0),
            'decomposition', COALESCE(h.decomposition, ''),
            'strokes', COALESCE(h.strokes_svg->'strokes', '[]'::jsonb),
            'hsk_level_min', COALESCE(h.hsk_level_min, 0),
            'audio_storage_key', public.safe_audio_storage_key(COALESCE(h.audio_storage_key, ''))
        ) AS obj
        FROM public.hanzi h
        WHERE (h.hsk_level_min IS NOT NULL AND h.hsk_level_min <= v_hsk)
           OR EXISTS (SELECT 1 FROM public.cards c WHERE c.user_id = v_uid AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal)
        ORDER BY COALESCE(h.hsk_level_min, 99) ASC, h.frequency_rank ASC NULLS LAST, h.literal ASC
        LIMIT v_limit
    ) sub;

    SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_vocab
    FROM (
        SELECT jsonb_build_object(
            'key', v.id::text,
            'simplified', v.simplified,
            'traditional', v.traditional,
            'pinyin', v.pinyin,
            'pos_tags', to_jsonb(v.pos_tags),
            'meanings_en', to_jsonb(v.meanings_en),
            'meanings_pt', to_jsonb(v.meanings_pt),
            'hsk_level_min', COALESCE(v.hsk_level_min, 0),
            'audio_storage_key', public.safe_audio_storage_key(COALESCE(v.audio_storage_key, ''))
        ) AS obj
        FROM public.vocab_items v
        WHERE (v.hsk_level_min IS NOT NULL AND v.hsk_level_min <= v_hsk)
           OR EXISTS (SELECT 1 FROM public.cards c WHERE c.user_id = v_uid AND c.subject_type = 'vocab' AND c.vocab_id = v.id)
        ORDER BY COALESCE(v.hsk_level_min, 99) ASC, char_length(v.simplified) ASC, v.simplified ASC
        LIMIT v_limit
    ) sub;

    SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_radicals
    FROM (
        SELECT jsonb_build_object(
            'radical', r.radical,
            'kangxi_number', r.kangxi_number,
            'variants', to_jsonb(r.variants),
            'stroke_count', r.stroke_count,
            'pinyin', r.pinyin,
            'name_pt', r.name_pt,
            'meaning_pt', r.meaning_pt
        ) AS obj
        FROM public.radicals r
        ORDER BY r.kangxi_number ASC
    ) sub;

    SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_confs
    FROM (
        SELECT jsonb_build_object(
            'key', cf.hanzi_a || '|' || cf.hanzi_b,
            'hanzi_a', cf.hanzi_a,
            'hanzi_b', cf.hanzi_b,
            'pinyin_b', COALESCE(hb.pinyin_readings[1], ''),
            'meaning_b', COALESCE(hb.meanings_en[1], ''),
            'note_pt', COALESCE(cf.note_pt, '')
        ) AS obj
        FROM public.hanzi_confusables cf
        JOIN public.hanzi hb ON hb.literal = cf.hanzi_b
        WHERE cf.user_id IS NULL OR cf.user_id = v_uid
        LIMIT 800
    ) sub;

    SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_sentences
    FROM (
        SELECT jsonb_build_object(
            'tatoeba_id', cs.tatoeba_id,
            'chinese_text', cs.chinese_text,
            'pinyin_text', cs.pinyin_text,
            'translation_pt', COALESCE(cs.translation_pt, ''),
            'translation_en', COALESCE(cs.translation_en, ''),
            'hsk_max_level', COALESCE(cs.hsk_max_level, 7)
        ) AS obj
        FROM public.corpus_sentences cs
        WHERE cs.char_len BETWEEN 4 AND 16
        ORDER BY (cs.translation_pt IS NOT NULL) DESC,
                 COALESCE(cs.hsk_max_level, 7) ASC,
                 cs.char_len ASC
        LIMIT 120
    ) sub;

    RETURN jsonb_build_object(
        'hsk_max', v_hsk,
        'hanzi', v_hanzi,
        'vocab', v_vocab,
        'radicals', v_radicals,
        'confusables', v_confs,
        'sentences', v_sentences
    );
END;
$$;

-- 4. Mineração direta em 1 clique no Celular (Hanzi e Palavra + Hanzi-First Gate)
CREATE OR REPLACE FUNCTION public.mine_mobile_hanzi(
    p_literal  TEXT,
    p_sentence TEXT DEFAULT ''
)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_uid       UUID := auth.uid();
    v_lit       TEXT := btrim(COALESCE(p_literal, ''));
    v_sent_txt  TEXT := btrim(COALESCE(p_sentence, ''));
    v_facets    card_facet[] := ARRAY['meaning', 'write']::card_facet[];
    v_f         card_facet;
    v_sent_id   UUID;
    v_created   INT := 0;
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;
    IF char_length(v_lit) <> 1 THEN
        RAISE EXCEPTION 'invalid hanzi literal';
    END IF;

    INSERT INTO public.hanzi (literal)
    VALUES (v_lit)
    ON CONFLICT (literal) DO NOTHING;

    SELECT COALESCE(enabled_hanzi_facets, ARRAY['meaning', 'write']::card_facet[])
    INTO v_facets
    FROM public.user_settings
    WHERE user_id = v_uid;

    IF v_facets IS NULL OR array_length(v_facets, 1) IS NULL THEN
        v_facets := ARRAY['meaning', 'write']::card_facet[];
    END IF;

    IF v_sent_txt <> '' THEN
        INSERT INTO public.sentences (user_id, target_hanzi, chinese_text, target_word_text, source_type, source_title)
        VALUES (v_uid, v_lit, v_sent_txt, v_lit, 'manual', 'Dicionário Mobile')
        RETURNING id INTO v_sent_id;
    END IF;

    FOREACH v_f IN ARRAY v_facets LOOP
        INSERT INTO public.cards (user_id, subject_type, hanzi_literal, facet, sentence_id)
        VALUES (v_uid, 'hanzi', v_lit, v_f, v_sent_id)
        ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING;
        IF FOUND THEN
            v_created := v_created + 1;
        END IF;
    END LOOP;

    RETURN jsonb_build_object('ok', true, 'literal', v_lit, 'created', v_created);
END;
$$;

CREATE OR REPLACE FUNCTION public.mine_mobile_vocab(
    p_simplified  TEXT,
    p_traditional TEXT DEFAULT '',
    p_pinyin      TEXT DEFAULT '',
    p_pos_tags    TEXT[] DEFAULT ARRAY[]::TEXT[],
    p_meanings_en TEXT[] DEFAULT ARRAY[]::TEXT[],
    p_sentence    TEXT DEFAULT ''
)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_uid        UUID := auth.uid();
    v_simp       TEXT := btrim(COALESCE(p_simplified, ''));
    v_trad       TEXT := btrim(COALESCE(p_traditional, ''));
    v_py         TEXT := btrim(COALESCE(p_pinyin, ''));
    v_sent_txt   TEXT := btrim(COALESCE(p_sentence, ''));
    v_vid        UUID;
    v_sent_id    UUID;
    v_v_facets   card_facet[] := ARRAY['meaning', 'audio']::card_facet[];
    v_h_facets   card_facet[] := ARRAY['meaning', 'write']::card_facet[];
    v_gate       BOOLEAN := true;
    v_f          card_facet;
    v_created    INT := 0;
    v_idx        INT := 0;
    v_ch         TEXT;
    v_enqueued   TEXT[] := ARRAY[]::TEXT[];
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;
    IF v_simp = '' THEN
        RAISE EXCEPTION 'simplified word required';
    END IF;
    IF v_trad = '' THEN
        v_trad := v_simp;
    END IF;

    SELECT enabled_vocab_facets, enabled_hanzi_facets, enforce_hanzi_first_gate
    INTO v_v_facets, v_h_facets, v_gate
    FROM public.user_settings
    WHERE user_id = v_uid;

    IF v_v_facets IS NULL OR array_length(v_v_facets, 1) IS NULL THEN
        v_v_facets := ARRAY['meaning', 'audio']::card_facet[];
    END IF;
    IF v_h_facets IS NULL OR array_length(v_h_facets, 1) IS NULL THEN
        v_h_facets := ARRAY['meaning', 'write']::card_facet[];
    END IF;
    IF v_gate IS NULL THEN
        v_gate := true;
    END IF;

    SELECT v.id INTO v_vid
    FROM public.vocab_items v
    WHERE v.simplified = v_simp
    ORDER BY v.hsk_level_min ASC NULLS LAST
    LIMIT 1;

    IF v_vid IS NULL THEN
        INSERT INTO public.vocab_items (simplified, traditional, pinyin, pos_tags, meanings_en)
        VALUES (v_simp, v_trad, v_py, COALESCE(p_pos_tags, ARRAY[]::TEXT[]), COALESCE(p_meanings_en, ARRAY[]::TEXT[]))
        RETURNING id INTO v_vid;

        FOREACH v_ch IN ARRAY regexp_split_to_array(v_simp, '') LOOP
            IF v_ch ~ '[\u4E00-\u9FFF]' THEN
                INSERT INTO public.hanzi (literal) VALUES (v_ch) ON CONFLICT (literal) DO NOTHING;
                INSERT INTO public.vocab_hanzi_map (vocab_id, position, hanzi_char)
                VALUES (v_vid, v_idx, v_ch)
                ON CONFLICT (vocab_id, position) DO NOTHING;
                v_idx := v_idx + 1;
            END IF;
        END LOOP;
    END IF;

    IF v_sent_txt <> '' THEN
        INSERT INTO public.sentences (user_id, target_vocab_id, chinese_text, target_word_text, pinyin_text, source_type, source_title)
        VALUES (v_uid, v_vid, v_sent_txt, v_simp, v_py, 'manual', 'Dicionário Mobile')
        RETURNING id INTO v_sent_id;
    END IF;

    FOREACH v_f IN ARRAY v_v_facets LOOP
        INSERT INTO public.cards (user_id, subject_type, vocab_id, facet, sentence_id)
        VALUES (v_uid, 'vocab', v_vid, v_f, v_sent_id)
        ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING;
        IF FOUND THEN
            v_created := v_created + 1;
        END IF;
    END LOOP;

    IF v_gate THEN
        FOR v_ch IN
            SELECT DISTINCT m.hanzi_char
            FROM public.vocab_hanzi_map m
            WHERE m.vocab_id = v_vid
              AND NOT EXISTS (
                SELECT 1 FROM public.cards hc
                WHERE hc.user_id = v_uid AND hc.subject_type = 'hanzi' AND hc.hanzi_literal = m.hanzi_char
              )
        LOOP
            FOREACH v_f IN ARRAY v_h_facets LOOP
                INSERT INTO public.cards (user_id, subject_type, hanzi_literal, facet)
                VALUES (v_uid, 'hanzi', v_ch, v_f)
                ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING;
            END LOOP;
            v_enqueued := array_append(v_enqueued, v_ch);
        END LOOP;
    END IF;

    RETURN jsonb_build_object(
        'ok', true,
        'vocab_id', v_vid::text,
        'simplified', v_simp,
        'created', v_created,
        'enqueued_hanzi', to_jsonb(v_enqueued)
    );
END;
$$;

GRANT EXECUTE ON FUNCTION
    public.search_mobile_dictionary(TEXT, INT),
    public.get_mobile_hanzi_detail(TEXT),
    public.get_mobile_offline_dictionary_pack(INT, INT),
    public.mine_mobile_hanzi(TEXT, TEXT),
    public.mine_mobile_vocab(TEXT, TEXT, TEXT, TEXT[], TEXT[], TEXT)
TO authenticated;

NOTIFY pgrst, 'reload schema';

COMMIT;
