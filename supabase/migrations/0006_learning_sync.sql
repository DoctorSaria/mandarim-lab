BEGIN;

-- Per-user library records, deletion markers, and per-device progress counters.
CREATE TABLE IF NOT EXISTS public.learning_items (
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('reader_text', 'custom_sentence', 'game_progress')),
    item_id TEXT NOT NULL CHECK (char_length(item_id) BETWEEN 1 AND 256),
    revision UUID NOT NULL,
    updated_at TIMESTAMPTZ(3) NOT NULL,
    deleted BOOLEAN NOT NULL DEFAULT false,
    data JSONB NOT NULL CHECK (jsonb_typeof(data) = 'object'),
    PRIMARY KEY (user_id, kind, item_id),
    CHECK (CASE
        WHEN deleted THEN kind <> 'game_progress' AND data = '{}'::jsonb
        WHEN kind = 'reader_text' THEN
            COALESCE(jsonb_typeof(data->'title') = 'string' AND jsonb_typeof(data->'content') = 'string'
                AND char_length(data->>'content') > 0, false)
        WHEN kind = 'custom_sentence' THEN
            COALESCE(jsonb_typeof(data->'chinese_text') = 'string'
                AND char_length(data->>'chinese_text') > 0, false)
        ELSE COALESCE(
            char_length(data->>'sentence_key') BETWEEN 1 AND 150
            AND (data->>'seen_count') ~ '^[0-9]{1,9}$'
            AND (data->>'pass_count') ~ '^[0-9]{1,9}$'
            AND (data->>'fail_count') ~ '^[0-9]{1,9}$'
            AND (data->>'mastery_tier') ~ '^[0-2]$'
            AND COALESCE(data->>'xp_adjustment', '0') ~ '^-?[0-9]{1,9}$', false)
    END)
);

ALTER TABLE public.learning_items ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS learning_items_owner ON public.learning_items;
CREATE POLICY learning_items_owner ON public.learning_items FOR ALL TO authenticated
    USING (user_id = (SELECT auth.uid()))
    WITH CHECK (user_id = (SELECT auth.uid()));
GRANT SELECT, INSERT, UPDATE ON public.learning_items TO authenticated, service_role;

CREATE OR REPLACE FUNCTION public.apply_learning_items(p_user_id UUID, p_items JSONB)
RETURNS VOID
LANGUAGE plpgsql SECURITY INVOKER
SET search_path = ''
AS $$
BEGIN
    IF p_user_id IS NULL OR (auth.uid() IS NOT NULL AND auth.uid() <> p_user_id) THEN
        RAISE EXCEPTION 'usuário inválido para sincronização';
    END IF;
    IF jsonb_array_length(p_items) > 100 THEN
        RAISE EXCEPTION 'envie no máximo 100 registros por lote';
    END IF;

    INSERT INTO public.learning_items AS old (user_id, kind, item_id, revision, updated_at, deleted, data)
    SELECT p_user_id, i.kind, i.item_id, i.revision, i.updated_at, i.deleted, i.data
    FROM jsonb_to_recordset(p_items) AS i(kind TEXT, item_id TEXT, revision UUID, updated_at TIMESTAMPTZ(3), deleted BOOLEAN, data JSONB)
    ON CONFLICT (user_id, kind, item_id) DO UPDATE
    SET revision = EXCLUDED.revision, updated_at = EXCLUDED.updated_at,
        deleted = EXCLUDED.deleted, data = EXCLUDED.data
    WHERE (old.updated_at, old.deleted, old.revision) < (EXCLUDED.updated_at, EXCLUDED.deleted, EXCLUDED.revision);
END;
$$;

CREATE OR REPLACE FUNCTION public.sync_mobile_learning_items(p_items JSONB)
RETURNS VOID
LANGUAGE sql SECURITY INVOKER
SET search_path = ''
AS $$
    SELECT public.apply_learning_items(auth.uid(), p_items);
$$;

CREATE OR REPLACE FUNCTION public.get_mobile_learning_items()
RETURNS JSONB
LANGUAGE sql STABLE SECURITY INVOKER
SET search_path = ''
AS $$
    SELECT COALESCE(jsonb_agg(to_jsonb(i) - 'user_id'), '[]'::jsonb)
    FROM public.learning_items i
    WHERE i.user_id = (SELECT auth.uid());
$$;

-- The daily budget and known map cover all cards, independently of the offline pack size.
CREATE OR REPLACE FUNCTION public.get_mobile_study_state()
RETURNS JSONB
LANGUAGE sql STABLE SECURITY INVOKER
SET search_path = ''
AS $$
    WITH owner AS (
        SELECT auth.uid() AS id,
               date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS day_start
    ), settings AS (
        SELECT COALESCE(NULLIF(us.hanzi_unlock_min_stability, 0), 1.0) AS min_stability
        FROM owner o LEFT JOIN public.user_settings us ON us.user_id = o.id
    )
    SELECT jsonb_build_object(
        'day', to_char(o.day_start AT TIME ZONE 'UTC', 'YYYY-MM-DD'),
        'reviews', (SELECT COALESCE(jsonb_agg(jsonb_build_object(
            'log_id', rl.id, 'subject_type', c.subject_type, 'state_before', rl.state_before)), '[]'::jsonb)
            FROM public.review_logs rl JOIN public.cards c ON c.id = rl.card_id
            WHERE rl.user_id = o.id AND rl.reviewed_at >= o.day_start AND rl.reviewed_at < o.day_start + interval '1 day'),
        'hanzi', (SELECT COALESCE(jsonb_agg(DISTINCT c.hanzi_literal), '[]'::jsonb)
            FROM public.cards c, settings s
            WHERE c.user_id = o.id AND c.subject_type = 'hanzi' AND c.reps > 0 AND c.stability >= s.min_stability),
        'vocab', (SELECT COALESCE(jsonb_agg(DISTINCT v.simplified), '[]'::jsonb)
            FROM public.cards c JOIN public.vocab_items v ON v.id = c.vocab_id, settings s
            WHERE c.user_id = o.id AND c.subject_type = 'vocab' AND c.reps > 0 AND c.stability >= s.min_stability)
    )
    FROM owner o;
$$;

REVOKE EXECUTE ON FUNCTION public.apply_learning_items(UUID, JSONB) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.sync_mobile_learning_items(JSONB) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.get_mobile_learning_items() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.get_mobile_study_state() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.apply_learning_items(UUID, JSONB) TO authenticated, service_role;
GRANT EXECUTE ON FUNCTION public.sync_mobile_learning_items(JSONB) TO authenticated;
GRANT EXECUTE ON FUNCTION public.get_mobile_learning_items() TO authenticated;
GRANT EXECUTE ON FUNCTION public.get_mobile_study_state() TO authenticated;

COMMIT;
