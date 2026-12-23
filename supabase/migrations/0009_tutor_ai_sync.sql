BEGIN;

-- ============================================================================
-- 0009_tutor_ai_sync.sql
-- Tutor AI (Gemini isolado) — Sync PC-First com append do celular/extensão.
-- Completamente separado do Char AI (local-only, Venice).
-- ============================================================================

CREATE TABLE IF NOT EXISTS public.tutor_config (
    user_id                   UUID PRIMARY KEY REFERENCES auth.users(id) ON DELETE CASCADE,
    base_url                  TEXT NOT NULL DEFAULT 'https://generativelanguage.googleapis.com',
    api_key                   TEXT NOT NULL DEFAULT '',
    model                     TEXT NOT NULL DEFAULT 'gemini-3.5-flash-lite',
    response_mode             TEXT NOT NULL DEFAULT 'concise' CHECK (response_mode IN ('concise', 'detailed')),
    pinyin_mode               TEXT NOT NULL DEFAULT 'smart' CHECK (pinyin_mode IN ('smart', 'all', 'off')),
    use_srs_context           BOOLEAN NOT NULL DEFAULT true,
    allow_example_suggestions BOOLEAN NOT NULL DEFAULT true,
    source_device             TEXT NOT NULL DEFAULT 'desktop' CHECK (source_device IN ('desktop', 'mobile', 'extension')),
    updated_at                TIMESTAMPTZ(3) NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS public.tutor_threads (
    id              UUID PRIMARY KEY,
    user_id         UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL DEFAULT 'context' CHECK (kind IN ('context', 'chat')),
    title           TEXT NOT NULL DEFAULT '',
    anchor_sentence TEXT NOT NULL DEFAULT '',
    anchor_word     TEXT NOT NULL DEFAULT '',
    anchor_hanzi    TEXT NOT NULL DEFAULT '',
    source_label    TEXT NOT NULL DEFAULT '',
    response_mode   TEXT NOT NULL DEFAULT 'concise' CHECK (response_mode IN ('concise', 'detailed')),
    pinyin_mode     TEXT NOT NULL DEFAULT 'smart' CHECK (pinyin_mode IN ('smart', 'all', 'off')),
    use_srs_context BOOLEAN NOT NULL DEFAULT true,
    model_override  TEXT NOT NULL DEFAULT '',
    source_device   TEXT NOT NULL DEFAULT 'desktop' CHECK (source_device IN ('desktop', 'mobile', 'extension')),
    created_at      TIMESTAMPTZ(3) NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ(3) NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ(3)
);
CREATE INDEX IF NOT EXISTS idx_tutor_threads_user ON public.tutor_threads (user_id, deleted_at, updated_at DESC);

CREATE TABLE IF NOT EXISTS public.tutor_messages (
    id            UUID PRIMARY KEY,
    thread_id     UUID NOT NULL REFERENCES public.tutor_threads(id) ON DELETE CASCADE,
    user_id       UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    role          TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    lens          TEXT NOT NULL DEFAULT 'free_question',
    content       TEXT NOT NULL,
    model         TEXT NOT NULL DEFAULT '',
    meta_json     JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_pinned     BOOLEAN NOT NULL DEFAULT false,
    source_device TEXT NOT NULL DEFAULT 'desktop' CHECK (source_device IN ('desktop', 'mobile', 'extension')),
    created_at    TIMESTAMPTZ(3) NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ(3) NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ(3)
);
CREATE INDEX IF NOT EXISTS idx_tutor_messages_thread ON public.tutor_messages (thread_id, deleted_at, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_tutor_messages_user ON public.tutor_messages (user_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS public.user_word_examples (
    id             UUID PRIMARY KEY,
    user_id        UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    target_word    TEXT NOT NULL CHECK (char_length(target_word) BETWEEN 1 AND 64),
    chinese_text   TEXT NOT NULL CHECK (char_length(chinese_text) BETWEEN 1 AND 300),
    pinyin_text    TEXT NOT NULL DEFAULT '',
    translation_pt TEXT NOT NULL DEFAULT '',
    source         TEXT NOT NULL DEFAULT 'tutor_ai' CHECK (source IN ('tutor_ai', 'manual')),
    thread_id      UUID,
    source_device  TEXT NOT NULL DEFAULT 'desktop' CHECK (source_device IN ('desktop', 'mobile', 'extension')),
    created_at     TIMESTAMPTZ(3) NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ(3) NOT NULL DEFAULT now(),
    deleted_at     TIMESTAMPTZ(3)
);
CREATE INDEX IF NOT EXISTS idx_user_word_examples_user_word ON public.user_word_examples (user_id, target_word, deleted_at, created_at DESC);

ALTER TABLE public.tutor_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.tutor_threads ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.tutor_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.user_word_examples ENABLE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tutor_config_owner ON public.tutor_config;
CREATE POLICY tutor_config_owner ON public.tutor_config FOR ALL TO authenticated
    USING (user_id = (SELECT auth.uid()))
    WITH CHECK (user_id = (SELECT auth.uid()));

DROP POLICY IF EXISTS tutor_threads_owner ON public.tutor_threads;
CREATE POLICY tutor_threads_owner ON public.tutor_threads FOR ALL TO authenticated
    USING (user_id = (SELECT auth.uid()))
    WITH CHECK (user_id = (SELECT auth.uid()));

DROP POLICY IF EXISTS tutor_messages_owner ON public.tutor_messages;
CREATE POLICY tutor_messages_owner ON public.tutor_messages FOR ALL TO authenticated
    USING (user_id = (SELECT auth.uid()))
    WITH CHECK (user_id = (SELECT auth.uid()));

DROP POLICY IF EXISTS user_word_examples_owner ON public.user_word_examples;
CREATE POLICY user_word_examples_owner ON public.user_word_examples FOR ALL TO authenticated
    USING (user_id = (SELECT auth.uid()))
    WITH CHECK (user_id = (SELECT auth.uid()));

GRANT SELECT, INSERT, UPDATE, DELETE ON public.tutor_config TO authenticated, service_role;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.tutor_threads TO authenticated, service_role;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.tutor_messages TO authenticated, service_role;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.user_word_examples TO authenticated, service_role;

-- PC-First sync with mobile message append support.
CREATE OR REPLACE FUNCTION public.apply_tutor_sync(p_user_id UUID, p_payload JSONB)
RETURNS VOID
LANGUAGE plpgsql SECURITY INVOKER
SET search_path = ''
AS $$
DECLARE
    v_cfg JSONB;
BEGIN
    IF p_user_id IS NULL OR (auth.uid() IS NOT NULL AND auth.uid() <> p_user_id) THEN
        RAISE EXCEPTION 'usuário inválido para sincronização do Tutor';
    END IF;

    v_cfg := p_payload->'config';
    IF v_cfg IS NOT NULL AND jsonb_typeof(v_cfg) = 'object' THEN
        INSERT INTO public.tutor_config AS old (
            user_id, base_url, api_key, model, response_mode, pinyin_mode,
            use_srs_context, allow_example_suggestions, source_device, updated_at
        )
        VALUES (
            p_user_id,
            COALESCE(NULLIF(v_cfg->>'base_url', ''), 'https://generativelanguage.googleapis.com'),
            COALESCE(v_cfg->>'api_key', ''),
            COALESCE(NULLIF(v_cfg->>'model', ''), 'gemini-3.5-flash-lite'),
            CASE WHEN v_cfg->>'response_mode' = 'detailed' THEN 'detailed' ELSE 'concise' END,
            CASE WHEN v_cfg->>'pinyin_mode' IN ('all', 'off') THEN v_cfg->>'pinyin_mode' ELSE 'smart' END,
            COALESCE((v_cfg->>'use_srs_context')::boolean, true),
            COALESCE((v_cfg->>'allow_example_suggestions')::boolean, true),
            CASE WHEN v_cfg->>'source_device' IN ('desktop', 'mobile', 'extension') THEN v_cfg->>'source_device' ELSE 'mobile' END,
            COALESCE((v_cfg->>'updated_at')::timestamptz(3), now())
        )
        ON CONFLICT (user_id) DO UPDATE SET
            base_url = EXCLUDED.base_url,
            api_key = EXCLUDED.api_key,
            model = EXCLUDED.model,
            response_mode = EXCLUDED.response_mode,
            pinyin_mode = EXCLUDED.pinyin_mode,
            use_srs_context = EXCLUDED.use_srs_context,
            allow_example_suggestions = EXCLUDED.allow_example_suggestions,
            source_device = EXCLUDED.source_device,
            updated_at = EXCLUDED.updated_at
        WHERE EXCLUDED.source_device = 'desktop'
           OR (old.source_device <> 'desktop' AND EXCLUDED.updated_at >= old.updated_at);
    END IF;

    IF jsonb_typeof(p_payload->'threads') = 'array' THEN
        INSERT INTO public.tutor_threads AS old (
            id, user_id, kind, title, anchor_sentence, anchor_word, anchor_hanzi,
            source_label, response_mode, pinyin_mode, use_srs_context, model_override,
            source_device, created_at, updated_at, deleted_at
        )
        SELECT
            t.id,
            p_user_id,
            CASE WHEN t.kind = 'chat' THEN 'chat' ELSE 'context' END,
            COALESCE(t.title, ''),
            COALESCE(t.anchor_sentence, ''),
            COALESCE(t.anchor_word, ''),
            COALESCE(t.anchor_hanzi, ''),
            COALESCE(t.source_label, ''),
            CASE WHEN t.response_mode = 'detailed' THEN 'detailed' ELSE 'concise' END,
            CASE WHEN t.pinyin_mode IN ('all', 'off') THEN t.pinyin_mode ELSE 'smart' END,
            COALESCE(t.use_srs_context, true),
            COALESCE(t.model_override, ''),
            CASE WHEN t.source_device IN ('desktop', 'mobile', 'extension') THEN t.source_device ELSE 'mobile' END,
            COALESCE(t.created_at, now()),
            COALESCE(t.updated_at, now()),
            t.deleted_at
        FROM jsonb_to_recordset(p_payload->'threads') AS t(
            id UUID, kind TEXT, title TEXT, anchor_sentence TEXT, anchor_word TEXT, anchor_hanzi TEXT,
            source_label TEXT, response_mode TEXT, pinyin_mode TEXT, use_srs_context BOOLEAN,
            model_override TEXT, source_device TEXT, created_at TIMESTAMPTZ(3), updated_at TIMESTAMPTZ(3), deleted_at TIMESTAMPTZ(3)
        )
        ON CONFLICT (id) DO UPDATE SET
            kind = EXCLUDED.kind,
            title = EXCLUDED.title,
            anchor_sentence = EXCLUDED.anchor_sentence,
            anchor_word = EXCLUDED.anchor_word,
            anchor_hanzi = EXCLUDED.anchor_hanzi,
            source_label = EXCLUDED.source_label,
            response_mode = EXCLUDED.response_mode,
            pinyin_mode = EXCLUDED.pinyin_mode,
            use_srs_context = EXCLUDED.use_srs_context,
            model_override = EXCLUDED.model_override,
            source_device = EXCLUDED.source_device,
            updated_at = EXCLUDED.updated_at,
            deleted_at = EXCLUDED.deleted_at
        WHERE old.user_id = p_user_id
          AND (
              EXCLUDED.source_device = 'desktop'
              OR (old.source_device <> 'desktop' AND old.deleted_at IS NULL AND EXCLUDED.updated_at >= old.updated_at)
          );
    END IF;

    IF jsonb_typeof(p_payload->'messages') = 'array' THEN
        INSERT INTO public.tutor_messages AS old (
            id, thread_id, user_id, role, lens, content, model, meta_json,
            is_pinned, source_device, created_at, updated_at, deleted_at
        )
        SELECT
            m.id,
            m.thread_id,
            p_user_id,
            CASE WHEN m.role = 'assistant' THEN 'assistant' ELSE 'user' END,
            COALESCE(NULLIF(m.lens, ''), 'free_question'),
            COALESCE(m.content, ''),
            COALESCE(m.model, ''),
            CASE WHEN m.meta_json IS NOT NULL AND jsonb_typeof(m.meta_json) = 'object' THEN m.meta_json ELSE '{}'::jsonb END,
            COALESCE(m.is_pinned, false),
            CASE WHEN m.source_device IN ('desktop', 'mobile', 'extension') THEN m.source_device ELSE 'mobile' END,
            COALESCE(m.created_at, now()),
            COALESCE(m.updated_at, now()),
            m.deleted_at
        FROM jsonb_to_recordset(p_payload->'messages') AS m(
            id UUID, thread_id UUID, role TEXT, lens TEXT, content TEXT, model TEXT, meta_json JSONB,
            is_pinned BOOLEAN, source_device TEXT, created_at TIMESTAMPTZ(3), updated_at TIMESTAMPTZ(3), deleted_at TIMESTAMPTZ(3)
        )
        WHERE EXISTS (
            SELECT 1 FROM public.tutor_threads t
            WHERE t.id = m.thread_id AND t.user_id = p_user_id AND t.deleted_at IS NULL
        )
        ON CONFLICT (id) DO UPDATE SET
            role = EXCLUDED.role,
            lens = EXCLUDED.lens,
            content = EXCLUDED.content,
            model = EXCLUDED.model,
            meta_json = EXCLUDED.meta_json,
            is_pinned = EXCLUDED.is_pinned,
            source_device = EXCLUDED.source_device,
            updated_at = EXCLUDED.updated_at,
            deleted_at = EXCLUDED.deleted_at
        WHERE old.user_id = p_user_id
          AND (
              EXCLUDED.source_device = 'desktop'
              OR (old.source_device <> 'desktop' AND EXCLUDED.updated_at >= old.updated_at)
          );
    END IF;

    IF jsonb_typeof(p_payload->'word_examples') = 'array' THEN
        INSERT INTO public.user_word_examples AS old (
            id, user_id, target_word, chinese_text, pinyin_text, translation_pt,
            source, thread_id, source_device, created_at, updated_at, deleted_at
        )
        SELECT
            e.id,
            p_user_id,
            e.target_word,
            e.chinese_text,
            COALESCE(e.pinyin_text, ''),
            COALESCE(e.translation_pt, ''),
            CASE WHEN e.source = 'manual' THEN 'manual' ELSE 'tutor_ai' END,
            e.thread_id,
            CASE WHEN e.source_device IN ('desktop', 'mobile', 'extension') THEN e.source_device ELSE 'mobile' END,
            COALESCE(e.created_at, now()),
            COALESCE(e.updated_at, now()),
            e.deleted_at
        FROM jsonb_to_recordset(p_payload->'word_examples') AS e(
            id UUID, target_word TEXT, chinese_text TEXT, pinyin_text TEXT, translation_pt TEXT,
            source TEXT, thread_id UUID, source_device TEXT, created_at TIMESTAMPTZ(3), updated_at TIMESTAMPTZ(3), deleted_at TIMESTAMPTZ(3)
        )
        ON CONFLICT (id) DO UPDATE SET
            target_word = EXCLUDED.target_word,
            chinese_text = EXCLUDED.chinese_text,
            pinyin_text = EXCLUDED.pinyin_text,
            translation_pt = EXCLUDED.translation_pt,
            source = EXCLUDED.source,
            thread_id = EXCLUDED.thread_id,
            source_device = EXCLUDED.source_device,
            updated_at = EXCLUDED.updated_at,
            deleted_at = EXCLUDED.deleted_at
        WHERE old.user_id = p_user_id
          AND (
              EXCLUDED.source_device = 'desktop'
              OR (old.source_device <> 'desktop' AND old.deleted_at IS NULL AND EXCLUDED.updated_at >= old.updated_at)
          );
    END IF;
END;
$$;

CREATE OR REPLACE FUNCTION public.sync_mobile_tutor(p_payload JSONB)
RETURNS VOID
LANGUAGE sql SECURITY INVOKER
SET search_path = ''
AS $$
    SELECT public.apply_tutor_sync(auth.uid(), p_payload);
$$;

CREATE OR REPLACE FUNCTION public.get_mobile_tutor_state()
RETURNS JSONB
LANGUAGE sql STABLE SECURITY INVOKER
SET search_path = ''
AS $$
    SELECT jsonb_build_object(
        'config', (
            SELECT to_jsonb(c) - 'user_id'
            FROM public.tutor_config c
            WHERE c.user_id = (SELECT auth.uid())
        ),
        'threads', (
            SELECT COALESCE(jsonb_agg(to_jsonb(t) - 'user_id' ORDER BY t.updated_at DESC), '[]'::jsonb)
            FROM public.tutor_threads t
            WHERE t.user_id = (SELECT auth.uid())
        ),
        'messages', (
            SELECT COALESCE(jsonb_agg(to_jsonb(m) - 'user_id' ORDER BY m.created_at ASC), '[]'::jsonb)
            FROM public.tutor_messages m
            WHERE m.user_id = (SELECT auth.uid())
        ),
        'word_examples', (
            SELECT COALESCE(jsonb_agg(to_jsonb(e) - 'user_id' ORDER BY e.created_at DESC), '[]'::jsonb)
            FROM public.user_word_examples e
            WHERE e.user_id = (SELECT auth.uid())
        )
    );
$$;

REVOKE EXECUTE ON FUNCTION public.apply_tutor_sync(UUID, JSONB) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.sync_mobile_tutor(JSONB) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.get_mobile_tutor_state() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.apply_tutor_sync(UUID, JSONB) TO authenticated, service_role;
GRANT EXECUTE ON FUNCTION public.sync_mobile_tutor(JSONB) TO authenticated;
GRANT EXECUTE ON FUNCTION public.get_mobile_tutor_state() TO authenticated;

COMMIT;
