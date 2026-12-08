-- ==============================================================================
-- Mandarim Lab — Migration 0003: Supabase Direct Access for GitHub Pages PWA
-- Permissões Data API (authenticated), Bucket de Áudio no Storage e 4 RPCs RLS-Safe
-- ==============================================================================

BEGIN;

-- 1. Grants explícitos na Data API (PostgREST) para usuários autenticados
GRANT USAGE ON SCHEMA public TO authenticated;

GRANT SELECT ON
    public.hanzi,
    public.vocab_items,
    public.vocab_hanzi_map,
    public.hsk_syllabus_entries,
    public.radicals,
    public.corpus_sentences,
    public.cedict_entries
TO authenticated;

GRANT SELECT, INSERT, UPDATE, DELETE ON
    public.user_settings,
    public.sentences,
    public.cards,
    public.review_logs,
    public.hanzi_confusables
TO authenticated;

GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO authenticated;

-- 2. Bucket público de áudio `.mp3` no Supabase Storage
INSERT INTO storage.buckets (id, name, public, file_size_limit, allowed_mime_types)
VALUES (
    'mandarim-audio',
    'mandarim-audio',
    true,
    5242880,
    ARRAY['audio/mpeg', 'audio/mp3', 'application/zip']
)
ON CONFLICT (id) DO UPDATE SET
    public             = true,
    file_size_limit    = EXCLUDED.file_size_limit,
    allowed_mime_types = EXCLUDED.allowed_mime_types;

DROP POLICY IF EXISTS "Mandarim audio public read" ON storage.objects;
CREATE POLICY "Mandarim audio public read" ON storage.objects
    FOR SELECT
    USING (bucket_id = 'mandarim-audio');

DROP POLICY IF EXISTS "Mandarim audio auth write" ON storage.objects;
CREATE POLICY "Mandarim audio auth write" ON storage.objects
    FOR INSERT TO authenticated
    WITH CHECK (bucket_id = 'mandarim-audio');

DROP POLICY IF EXISTS "Mandarim audio auth update" ON storage.objects;
CREATE POLICY "Mandarim audio auth update" ON storage.objects
    FOR UPDATE TO authenticated
    USING (bucket_id = 'mandarim-audio')
    WITH CHECK (bucket_id = 'mandarim-audio');

-- 3. RPC 1: Bundle Offline Hanzi-First completo para o PWA (GitHub Pages -> Supabase)
CREATE OR REPLACE FUNCTION public.get_mobile_offline_bundle(p_limit INT DEFAULT 150)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY INVOKER
AS $$
DECLARE
    v_uid           UUID := auth.uid();
    v_limit         INT  := LEAST(GREATEST(COALESCE(p_limit, 150), 1), 250);
    v_settings_rec  public.user_settings%ROWTYPE;
    v_settings_json JSONB;
    v_stats_json    JSONB;
    v_hsk_json      JSONB;
    v_cards_json    JSONB := '[]'::jsonb;
    v_audio_keys    JSONB;
    v_card          RECORD;
    v_item          JSONB;
    v_hanzi_json    JSONB;
    v_vocab_json    JSONB;
    v_sent_json     JSONB;
    v_conf_json     JSONB;
    v_ex_json       JSONB;
    v_vocab_chars   TEXT[];
    v_vocab_simp    TEXT;
    v_audio_list    TEXT[] := ARRAY[]::TEXT[];
    v_audio_key     TEXT;
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;

    SELECT * INTO v_settings_rec
    FROM public.user_settings
    WHERE user_id = v_uid;

    IF NOT FOUND THEN
        v_settings_rec.user_id := v_uid;
        v_settings_rec.daily_new_hanzi_limit := 10;
        v_settings_rec.daily_new_vocab_limit := 15;
        v_settings_rec.daily_review_limit := 200;
        v_settings_rec.enforce_hanzi_first_gate := true;
        v_settings_rec.hanzi_unlock_min_stability := 1.0;
        v_settings_rec.desired_retention := 0.900;
        v_settings_rec.fsrs_weights := ARRAY[
            0.40255, 1.18385, 3.173, 15.69105, 7.1949, 0.5345, 1.4604, 0.0046,
            1.54575, 0.1192, 1.01925, 1.9395, 0.11, 0.29605, 2.2698, 0.2315,
            2.9898, 0.51655, 0.6621
        ]::DOUBLE PRECISION[];
        v_settings_rec.enabled_hanzi_facets := ARRAY['meaning', 'write']::card_facet[];
        v_settings_rec.enabled_vocab_facets := ARRAY['meaning', 'audio']::card_facet[];
        v_settings_rec.show_traditional := true;
        v_settings_rec.show_zhuyin := false;
    END IF;

    v_settings_json := jsonb_build_object(
        'UserID', v_uid::text,
        'DailyNewHanziLimit', v_settings_rec.daily_new_hanzi_limit,
        'DailyNewVocabLimit', v_settings_rec.daily_new_vocab_limit,
        'DailyReviewLimit', v_settings_rec.daily_review_limit,
        'EnforceHanziFirstGate', v_settings_rec.enforce_hanzi_first_gate,
        'HanziUnlockMinStab', v_settings_rec.hanzi_unlock_min_stability,
        'DesiredRetention', v_settings_rec.desired_retention::float8,
        'FSRSWeights', to_jsonb(v_settings_rec.fsrs_weights),
        'ShowTraditional', v_settings_rec.show_traditional,
        'ShowZhuyin', v_settings_rec.show_zhuyin
    );

    SELECT jsonb_build_object(
        'hanzi_new', COUNT(*) FILTER (WHERE subject_type = 'hanzi' AND state = 'new'),
        'hanzi_learning', COUNT(*) FILTER (WHERE subject_type = 'hanzi' AND state IN ('learning', 'relearning')),
        'hanzi_due', COUNT(*) FILTER (WHERE subject_type = 'hanzi' AND state = 'review' AND due_at <= now()),
        'vocab_learning', COUNT(*) FILTER (WHERE subject_type = 'vocab' AND state IN ('learning', 'relearning')),
        'vocab_due', COUNT(*) FILTER (WHERE subject_type = 'vocab' AND state = 'review' AND due_at <= now()),
        'vocab_new_eligible', COUNT(*) FILTER (
            WHERE subject_type = 'vocab' AND state = 'new' AND (
                NOT v_settings_rec.enforce_hanzi_first_gate OR NOT EXISTS (
                    SELECT 1 FROM public.vocab_hanzi_map vhm
                    WHERE vhm.vocab_id = cards.vocab_id
                      AND NOT EXISTS (
                        SELECT 1 FROM public.cards hc
                        WHERE hc.user_id = v_uid AND hc.subject_type = 'hanzi'
                          AND hc.hanzi_literal = vhm.hanzi_char
                          AND hc.reps > 0 AND hc.stability >= v_settings_rec.hanzi_unlock_min_stability
                      )
                )
            )
        ),
        'vocab_new_gated', COUNT(*) FILTER (
            WHERE subject_type = 'vocab' AND state = 'new'
              AND v_settings_rec.enforce_hanzi_first_gate
              AND EXISTS (
                SELECT 1 FROM public.vocab_hanzi_map vhm
                WHERE vhm.vocab_id = cards.vocab_id
                  AND NOT EXISTS (
                    SELECT 1 FROM public.cards hc
                    WHERE hc.user_id = v_uid AND hc.subject_type = 'hanzi'
                      AND hc.hanzi_literal = vhm.hanzi_char
                      AND hc.reps > 0 AND hc.stability >= v_settings_rec.hanzi_unlock_min_stability
                  )
            )
        ),
        'reviewed_today', (
            SELECT COUNT(*) FROM public.review_logs rl
            WHERE rl.user_id = v_uid AND rl.reviewed_at >= date_trunc('day', now())
        )
    ) INTO v_stats_json
    FROM public.cards
    WHERE user_id = v_uid AND is_suspended = false AND is_buried = false;

    SELECT COALESCE(jsonb_agg(
        jsonb_build_object(
            'level', lvl.lvl,
            'label', CASE WHEN lvl.lvl = 7 THEN 'HSK 7-9' ELSE 'HSK ' || lvl.lvl::text END,
            'total_hanzi', COALESCE(hs.total_hanzi, 0),
            'unlocked_hanzi', COALESCE(hs.unlocked_hanzi, 0),
            'total_vocab', COALESCE(vs.total_vocab, 0),
            'unlocked_vocab', COALESCE(vs.unlocked_vocab, 0)
        ) ORDER BY lvl.lvl
    ), '[]'::jsonb) INTO v_hsk_json
    FROM generate_series(1, 7) AS lvl(lvl)
    LEFT JOIN (
        SELECT
            h.hsk_level_min AS lvl,
            COUNT(*) AS total_hanzi,
            COUNT(*) FILTER (WHERE EXISTS (
                SELECT 1 FROM public.cards c
                WHERE c.user_id = v_uid AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
            )) AS unlocked_hanzi
        FROM public.hanzi h
        WHERE h.hsk_level_min BETWEEN 1 AND 7
        GROUP BY h.hsk_level_min
    ) hs ON hs.lvl = lvl.lvl
    LEFT JOIN (
        SELECT
            s.hsk_level AS lvl,
            COUNT(DISTINCT s.vocab_id) AS total_vocab,
            COUNT(DISTINCT c.vocab_id) AS unlocked_vocab
        FROM public.hsk_syllabus_entries s
        LEFT JOIN public.cards c
          ON c.user_id = v_uid AND c.subject_type = 'vocab' AND c.vocab_id = s.vocab_id
        GROUP BY s.hsk_level
    ) vs ON vs.lvl = lvl.lvl;

    FOR v_card IN
        SELECT c.*
        FROM public.cards c
        LEFT JOIN public.hanzi h ON c.subject_type = 'hanzi' AND h.literal = c.hanzi_literal
        LEFT JOIN public.vocab_items v ON c.subject_type = 'vocab' AND v.id = c.vocab_id
        WHERE c.user_id = v_uid
          AND c.is_suspended = false
          AND c.is_buried = false
          AND (
            c.state IN ('learning', 'relearning', 'review')
            OR (c.subject_type = 'hanzi' AND c.state = 'new')
            OR (c.subject_type = 'vocab' AND c.state = 'new' AND (
                NOT v_settings_rec.enforce_hanzi_first_gate OR NOT EXISTS (
                    SELECT 1 FROM public.vocab_hanzi_map vhm
                    WHERE vhm.vocab_id = c.vocab_id
                      AND NOT EXISTS (
                        SELECT 1 FROM public.cards hc
                        WHERE hc.user_id = v_uid AND hc.subject_type = 'hanzi'
                          AND hc.hanzi_literal = vhm.hanzi_char
                          AND hc.reps > 0 AND hc.stability >= v_settings_rec.hanzi_unlock_min_stability
                      )
                )
            ))
          )
        ORDER BY
            CASE
                WHEN c.state IN ('learning', 'relearning') AND c.due_at <= now() THEN 1
                WHEN c.state = 'review' AND c.due_at <= now() THEN 2
                WHEN c.state = 'new' AND c.subject_type = 'hanzi' THEN 3
                WHEN c.state = 'new' AND c.subject_type = 'vocab' THEN 4
                ELSE 5
            END ASC,
            CASE WHEN c.subject_type = 'hanzi' THEN 0 ELSE 1 END ASC,
            COALESCE(h.hsk_level_min, v.hsk_level_min, 99) ASC,
            c.due_at ASC,
            c.created_at ASC
        LIMIT v_limit
    LOOP
        v_hanzi_json := NULL;
        v_vocab_json := NULL;
        v_sent_json := NULL;
        v_conf_json := '[]'::jsonb;
        v_ex_json := '[]'::jsonb;
        v_audio_key := NULL;

        IF v_card.subject_type = 'hanzi' THEN
            SELECT jsonb_build_object(
                'literal', h.literal,
                'traditional', COALESCE(h.traditional, ''),
                'pinyin_readings', to_jsonb(h.pinyin_readings),
                'zhuyin_readings', to_jsonb(h.zhuyin_readings),
                'meanings_en', to_jsonb(h.meanings_en),
                'meanings_pt', to_jsonb(h.meanings_pt),
                'radical', COALESCE(h.radical, ''),
                'stroke_count', COALESCE(h.stroke_count, 0),
                'decomposition', COALESCE(h.decomposition, ''),
                'strokes_svg', h.strokes_svg,
                'audio_storage_key', COALESCE(h.audio_storage_key, ''),
                'hsk_level_min', COALESCE(h.hsk_level_min, 0)
            ), NULLIF(COALESCE(h.audio_storage_key, ''), '')
            INTO v_hanzi_json, v_audio_key
            FROM public.hanzi h
            WHERE h.literal = v_card.hanzi_literal;

            SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_conf_json
            FROM (
                SELECT jsonb_build_object(
                    'literal', cf.hanzi_b,
                    'pinyin', COALESCE(hb.pinyin_readings[1], ''),
                    'meaning', COALESCE(hb.meanings_en[1], ''),
                    'radical', COALESCE(hb.radical, ''),
                    'kind', cf.kind,
                    'note_pt', COALESCE(cf.note_pt, ''),
                    'is_user_logged', (cf.user_id IS NOT NULL)
                ) AS obj
                FROM public.hanzi_confusables cf
                JOIN public.hanzi hb ON hb.literal = cf.hanzi_b
                WHERE cf.hanzi_a = v_card.hanzi_literal
                  AND (cf.user_id IS NULL OR cf.user_id = v_uid)
                ORDER BY (cf.user_id IS NOT NULL) DESC, cf.hanzi_b ASC
                LIMIT 4
            ) sub;

            SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_ex_json
            FROM (
                SELECT jsonb_build_object(
                    'tatoeba_id', cs.tatoeba_id,
                    'chinese_text', cs.chinese_text,
                    'pinyin_text', cs.pinyin_text,
                    'translation_pt', COALESCE(cs.translation_pt, ''),
                    'translation_en', COALESCE(cs.translation_en, '')
                ) AS obj
                FROM public.corpus_sentences cs
                WHERE cs.hanzi_chars @> ARRAY[v_card.hanzi_literal]
                ORDER BY (cs.translation_pt IS NOT NULL) DESC,
                         COALESCE(cs.hsk_max_level, 7) ASC,
                         cs.char_len ASC
                LIMIT 2
            ) sub;
        ELSE
            SELECT
                jsonb_build_object(
                    'VocabID', v.id::text,
                    'Simplified', v.simplified,
                    'Traditional', v.traditional,
                    'Pinyin', v.pinyin,
                    'PinyinNumbered', COALESCE(v.pinyin_numbered, ''),
                    'Zhuyin', COALESCE(v.zhuyin, ''),
                    'PoSTags', to_jsonb(v.pos_tags),
                    'MeaningsEN', to_jsonb(v.meanings_en),
                    'MeaningsPT', to_jsonb(v.meanings_pt),
                    'HSKLevelMin', COALESCE(v.hsk_level_min, 0),
                    'AudioStorageKey', COALESCE(v.audio_storage_key, ''),
                    'HanziBreakdown', COALESCE((
                        SELECT jsonb_agg(
                            jsonb_build_object(
                                'literal', hb.literal,
                                'pinyin_readings', to_jsonb(hb.pinyin_readings),
                                'meanings_en', to_jsonb(hb.meanings_en),
                                'radical', COALESCE(hb.radical, ''),
                                'stroke_count', COALESCE(hb.stroke_count, 0),
                                'card_status', COALESCE((
                                    SELECT hc.state::text FROM public.cards hc
                                    WHERE hc.user_id = v_uid AND hc.subject_type = 'hanzi' AND hc.hanzi_literal = hb.literal
                                    ORDER BY hc.stability DESC LIMIT 1
                                ), 'none')
                            ) ORDER BY m.position ASC
                        )
                        FROM public.vocab_hanzi_map m
                        JOIN public.hanzi hb ON hb.literal = m.hanzi_char
                        WHERE m.vocab_id = v.id
                    ), '[]'::jsonb)
                ),
                NULLIF(COALESCE(v.audio_storage_key, ''), ''),
                v.simplified,
                COALESCE((
                    SELECT array_agg(DISTINCT m.hanzi_char)
                    FROM public.vocab_hanzi_map m
                    WHERE m.vocab_id = v.id
                ), ARRAY[]::TEXT[])
            INTO v_vocab_json, v_audio_key, v_vocab_simp, v_vocab_chars
            FROM public.vocab_items v
            WHERE v.id = v_card.vocab_id;

            IF array_length(v_vocab_chars, 1) > 0 THEN
                SELECT COALESCE(jsonb_agg(sub.obj), '[]'::jsonb) INTO v_ex_json
                FROM (
                    SELECT jsonb_build_object(
                        'tatoeba_id', cs.tatoeba_id,
                        'chinese_text', cs.chinese_text,
                        'pinyin_text', cs.pinyin_text,
                        'translation_pt', COALESCE(cs.translation_pt, ''),
                        'translation_en', COALESCE(cs.translation_en, '')
                    ) AS obj
                    FROM public.corpus_sentences cs
                    WHERE cs.hanzi_chars @> v_vocab_chars
                      AND cs.chinese_text LIKE '%' || v_vocab_simp || '%'
                    ORDER BY (cs.translation_pt IS NOT NULL) DESC,
                             COALESCE(cs.hsk_max_level, 7) ASC,
                             cs.char_len ASC
                    LIMIT 2
                ) sub;
            END IF;
        END IF;

        IF v_card.sentence_id IS NOT NULL THEN
            SELECT jsonb_build_object(
                'ID', s.id::text,
                'ChineseText', s.chinese_text,
                'TranslationText', COALESCE(s.translation_text, ''),
                'SourceTitle', COALESCE(s.source_title, '')
            ) INTO v_sent_json
            FROM public.sentences s
            WHERE s.id = v_card.sentence_id;
        END IF;

        IF v_audio_key IS NOT NULL AND NOT (v_audio_key = ANY(v_audio_list)) THEN
            v_audio_list := array_append(v_audio_list, v_audio_key);
        END IF;

        v_item := jsonb_build_object(
            'Card', jsonb_build_object(
                'ID', v_card.id::text,
                'UserID', v_card.user_id::text,
                'SubjectType', v_card.subject_type::text,
                'HanziLiteral', COALESCE(v_card.hanzi_literal, ''),
                'VocabID', COALESCE(v_card.vocab_id::text, ''),
                'SentenceID', COALESCE(v_card.sentence_id::text, ''),
                'Facet', v_card.facet::text,
                'State', v_card.state::text,
                'DueAt', to_jsonb(v_card.due_at),
                'Stability', v_card.stability,
                'Difficulty', v_card.difficulty,
                'ElapsedDays', v_card.elapsed_days,
                'ScheduledDays', v_card.scheduled_days,
                'Reps', v_card.reps,
                'Lapses', v_card.lapses,
                'LearningStep', v_card.learning_step,
                'LastReviewAt', to_jsonb(v_card.last_review_at),
                'IsSuspended', v_card.is_suspended,
                'IsBuried', v_card.is_buried,
                'CreatedAt', to_jsonb(v_card.created_at),
                'UpdatedAt', to_jsonb(v_card.updated_at)
            ),
            'Hanzi', v_hanzi_json,
            'Vocab', v_vocab_json,
            'Sentence', v_sent_json,
            'Confusables', v_conf_json,
            'Examples', v_ex_json
        );
        v_cards_json := v_cards_json || jsonb_build_array(v_item);
    END LOOP;

    SELECT COALESCE(to_jsonb(v_audio_list), '[]'::jsonb) INTO v_audio_keys;

    RETURN jsonb_build_object(
        'user_id', v_uid::text,
        'generated_at', to_jsonb(now()),
        'settings', v_settings_json,
        'stats', v_stats_json,
        'hsk', v_hsk_json,
        'cards', v_cards_json,
        'audio_keys', v_audio_keys
    );
END;
$$;

-- 4. RPC 2: Sincronização idempotente de revisões FSRS calculadas no celular (WASM)
CREATE OR REPLACE FUNCTION public.sync_mobile_reviews(p_reviews JSONB)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY INVOKER
AS $$
DECLARE
    v_uid               UUID := auth.uid();
    v_el                JSONB;
    v_log_id            UUID;
    v_card_id           UUID;
    v_rating            SMALLINT;
    v_dur               INT;
    v_reviewed_at       TIMESTAMPTZ;
    v_card              public.cards%ROWTYPE;
    v_applied           INT := 0;
    v_skipped           INT := 0;
    v_state_before      fsrs_state;
    v_stab_before       DOUBLE PRECISION;
    v_diff_before       DOUBLE PRECISION;
    v_elap_days         INT;
    v_sched_days        INT;
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;

    FOR v_el IN SELECT * FROM jsonb_array_elements(COALESCE(p_reviews, '[]'::jsonb))
    LOOP
        v_log_id := NULLIF(v_el->>'log_id', '')::uuid;
        v_card_id := NULLIF(v_el->>'card_id', '')::uuid;
        v_rating := COALESCE((v_el->>'rating')::smallint, 0);
        v_dur := GREATEST(COALESCE((v_el->>'duration_ms')::integer, 0), 0);
        v_reviewed_at := COALESCE(NULLIF(v_el->>'reviewed_at', '')::timestamptz, now());

        IF v_log_id IS NULL OR v_card_id IS NULL OR v_rating < 1 OR v_rating > 4 THEN
            CONTINUE;
        END IF;

        IF EXISTS (SELECT 1 FROM public.review_logs WHERE id = v_log_id) THEN
            v_skipped := v_skipped + 1;
            CONTINUE;
        END IF;

        SELECT * INTO v_card
        FROM public.cards
        WHERE id = v_card_id AND user_id = v_uid
        FOR UPDATE;

        IF NOT FOUND THEN
            CONTINUE;
        END IF;

        v_state_before := COALESCE(NULLIF(v_el->>'state_before', '')::fsrs_state, v_card.state);
        v_stab_before := COALESCE((v_el->>'stability_before')::double precision, v_card.stability);
        v_diff_before := COALESCE((v_el->>'difficulty_before')::double precision, v_card.difficulty);
        v_elap_days := COALESCE((v_el->>'elapsed_days')::integer, v_card.elapsed_days);
        v_sched_days := COALESCE((v_el->>'scheduled_days')::integer, v_card.scheduled_days);

        INSERT INTO public.review_logs (
            id, card_id, user_id, rating, state_before,
            stability_before, difficulty_before, elapsed_days,
            scheduled_days, review_duration_ms, reviewed_at
        ) VALUES (
            v_log_id, v_card_id, v_uid, v_rating, v_state_before,
            v_stab_before, v_diff_before, v_elap_days,
            v_sched_days, v_dur, v_reviewed_at
        )
        ON CONFLICT (id) DO NOTHING;

        IF FOUND THEN
            v_applied := v_applied + 1;
            IF v_card.last_review_at IS NULL OR v_card.last_review_at <= v_reviewed_at THEN
                UPDATE public.cards
                SET
                    state          = COALESCE(NULLIF(v_el->>'state', '')::fsrs_state, state),
                    due_at         = COALESCE(NULLIF(v_el->>'due_at', '')::timestamptz, due_at),
                    stability      = COALESCE((v_el->>'stability')::double precision, stability),
                    difficulty     = COALESCE((v_el->>'difficulty')::double precision, difficulty),
                    elapsed_days   = v_elap_days,
                    scheduled_days = v_sched_days,
                    reps           = COALESCE((v_el->>'reps')::integer, reps + 1),
                    lapses         = COALESCE((v_el->>'lapses')::integer, lapses),
                    learning_step  = COALESCE((v_el->>'learning_step')::smallint, learning_step),
                    last_review_at = v_reviewed_at,
                    updated_at     = now()
                WHERE id = v_card_id AND user_id = v_uid;
            END IF;
        ELSE
            v_skipped := v_skipped + 1;
        END IF;
    END LOOP;

    RETURN jsonb_build_object('applied', v_applied, 'skipped_duplicates', v_skipped);
END;
$$;

-- 5. RPC 3: Destravar próximo lote HSK (Hanzi-First) direto do celular
CREATE OR REPLACE FUNCTION public.unlock_mobile_hsk_batch(
    p_level  SMALLINT,
    p_target TEXT DEFAULT 'hanzi',
    p_batch  INT  DEFAULT 10
)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY INVOKER
AS $$
DECLARE
    v_uid         UUID := auth.uid();
    v_batch       INT  := LEAST(GREATEST(COALESCE(p_batch, 10), 1), 50);
    v_h_facets    card_facet[] := ARRAY['meaning', 'write']::card_facet[];
    v_v_facets    card_facet[] := ARRAY['meaning', 'audio']::card_facet[];
    v_gate        BOOLEAN := true;
    v_h_created   INT := 0;
    v_v_created   INT := 0;
    v_lit         TEXT;
    v_vid         UUID;
    v_f           card_facet;
    v_added       BOOLEAN;
    v_miss_lit    TEXT;
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;
    IF p_level < 1 OR p_level > 7 THEN
        RAISE EXCEPTION 'invalid HSK level';
    END IF;

    SELECT enabled_hanzi_facets, enabled_vocab_facets, enforce_hanzi_first_gate
    INTO v_h_facets, v_v_facets, v_gate
    FROM public.user_settings
    WHERE user_id = v_uid;

    IF v_h_facets IS NULL OR array_length(v_h_facets, 1) IS NULL THEN
        v_h_facets := ARRAY['meaning', 'write']::card_facet[];
    END IF;
    IF v_v_facets IS NULL OR array_length(v_v_facets, 1) IS NULL THEN
        v_v_facets := ARRAY['meaning', 'audio']::card_facet[];
    END IF;
    IF v_gate IS NULL THEN
        v_gate := true;
    END IF;

    IF COALESCE(p_target, 'hanzi') = 'hanzi' THEN
        FOR v_lit IN
            SELECT h.literal
            FROM public.hanzi h
            WHERE h.hsk_level_min = p_level
              AND NOT EXISTS (
                SELECT 1 FROM public.cards c
                WHERE c.user_id = v_uid AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
              )
            ORDER BY h.is_standalone_word DESC, h.frequency_rank ASC NULLS LAST, h.literal ASC
            LIMIT v_batch
        LOOP
            v_added := false;
            FOREACH v_f IN ARRAY v_h_facets LOOP
                INSERT INTO public.cards (user_id, subject_type, hanzi_literal, facet)
                VALUES (v_uid, 'hanzi', v_lit, v_f)
                ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING;
                IF FOUND THEN
                    v_added := true;
                END IF;
            END LOOP;
            IF v_added THEN
                v_h_created := v_h_created + 1;
            END IF;
        END LOOP;
    ELSE
        FOR v_vid IN
            SELECT sub.vocab_id
            FROM (
                SELECT DISTINCT ON (s.vocab_id) s.vocab_id, s.deck_order
                FROM public.hsk_syllabus_entries s
                WHERE s.hsk_level = p_level
                  AND NOT EXISTS (
                    SELECT 1 FROM public.cards c
                    WHERE c.user_id = v_uid AND c.subject_type = 'vocab' AND c.vocab_id = s.vocab_id
                  )
                ORDER BY s.vocab_id, s.deck_order ASC
            ) sub
            ORDER BY sub.deck_order ASC
            LIMIT v_batch
        LOOP
            v_added := false;
            FOREACH v_f IN ARRAY v_v_facets LOOP
                INSERT INTO public.cards (user_id, subject_type, vocab_id, facet)
                VALUES (v_uid, 'vocab', v_vid, v_f)
                ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING;
                IF FOUND THEN
                    v_added := true;
                END IF;
            END LOOP;
            IF v_added THEN
                v_v_created := v_v_created + 1;
            END IF;

            IF v_gate THEN
                FOR v_miss_lit IN
                    SELECT DISTINCT vhm.hanzi_char
                    FROM public.vocab_hanzi_map vhm
                    WHERE vhm.vocab_id = v_vid
                      AND NOT EXISTS (
                        SELECT 1 FROM public.cards hc
                        WHERE hc.user_id = v_uid AND hc.subject_type = 'hanzi' AND hc.hanzi_literal = vhm.hanzi_char
                      )
                LOOP
                    v_added := false;
                    FOREACH v_f IN ARRAY v_h_facets LOOP
                        INSERT INTO public.cards (user_id, subject_type, hanzi_literal, facet)
                        VALUES (v_uid, 'hanzi', v_miss_lit, v_f)
                        ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING;
                        IF FOUND THEN
                            v_added := true;
                        END IF;
                    END LOOP;
                    IF v_added THEN
                        v_h_created := v_h_created + 1;
                    END IF;
                END LOOP;
            END IF;
        END LOOP;
    END IF;

    RETURN jsonb_build_object('hanzi_created', v_h_created, 'vocab_created', v_v_created);
END;
$$;

-- 6. RPC 4: Registrar alerta pessoal "Não Confunda!" direto do celular
CREATE OR REPLACE FUNCTION public.add_mobile_confusable(
    p_hanzi_a TEXT,
    p_hanzi_b TEXT,
    p_note_pt TEXT DEFAULT ''
)
RETURNS JSONB
LANGUAGE plpgsql
SECURITY INVOKER
AS $$
DECLARE
    v_uid  UUID := auth.uid();
    v_a    TEXT := btrim(COALESCE(p_hanzi_a, ''));
    v_b    TEXT := btrim(COALESCE(p_hanzi_b, ''));
    v_note TEXT := btrim(COALESCE(p_note_pt, ''));
BEGIN
    IF v_uid IS NULL THEN
        RAISE EXCEPTION 'unauthorized: authentication required';
    END IF;
    IF char_length(v_a) <> 1 OR char_length(v_b) <> 1 OR v_a = v_b THEN
        RAISE EXCEPTION 'invalid hanzi pair';
    END IF;
    IF v_note = '' THEN
        v_note := format('Marcado no celular: atenção para não confundir %s com %s', v_a, v_b);
    END IF;

    IF NOT EXISTS (SELECT 1 FROM public.hanzi WHERE literal = v_a)
       OR NOT EXISTS (SELECT 1 FROM public.hanzi WHERE literal = v_b) THEN
        RAISE EXCEPTION 'hanzi not found in catalog';
    END IF;

    INSERT INTO public.hanzi_confusables (user_id, hanzi_a, hanzi_b, kind, note_pt)
    VALUES (v_uid, v_a, v_b, 'user', v_note)
    ON CONFLICT (user_id, hanzi_a, hanzi_b) DO UPDATE SET note_pt = EXCLUDED.note_pt;

    INSERT INTO public.hanzi_confusables (user_id, hanzi_a, hanzi_b, kind, note_pt)
    VALUES (v_uid, v_b, v_a, 'user', v_note)
    ON CONFLICT (user_id, hanzi_a, hanzi_b) DO UPDATE SET note_pt = EXCLUDED.note_pt;

    RETURN jsonb_build_object('ok', true, 'hanzi_a', v_a, 'hanzi_b', v_b, 'note_pt', v_note);
END;
$$;

GRANT EXECUTE ON FUNCTION
    public.get_mobile_offline_bundle(INT),
    public.sync_mobile_reviews(JSONB),
    public.unlock_mobile_hsk_batch(SMALLINT, TEXT, INT),
    public.add_mobile_confusable(TEXT, TEXT, TEXT)
TO authenticated;

NOTIFY pgrst, 'reload schema';

COMMIT;
