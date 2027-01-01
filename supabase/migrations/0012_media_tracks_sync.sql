BEGIN;

-- Expand learning_items constraints to support synced translated songs & videos
-- (Language Reactor-style forced subtitles for YouTube and Bilibili).
DO $$
DECLARE
    r RECORD;
BEGIN
    FOR r IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = 'public.learning_items'::regclass
          AND contype = 'c'
    LOOP
        EXECUTE format('ALTER TABLE public.learning_items DROP CONSTRAINT %I', r.conname);
    END LOOP;
END;
$$;

ALTER TABLE public.learning_items
    ADD CONSTRAINT learning_items_kind_check
        CHECK (kind IN ('reader_text', 'custom_sentence', 'game_progress', 'grammar_lesson', 'grammar_progress', 'media_track')),
    ADD CONSTRAINT learning_items_item_id_check
        CHECK (char_length(item_id) BETWEEN 1 AND 256),
    ADD CONSTRAINT learning_items_data_object_check
        CHECK (jsonb_typeof(data) = 'object'),
    ADD CONSTRAINT learning_items_payload_check
        CHECK (CASE
            WHEN deleted THEN kind <> 'game_progress' AND data = '{}'::jsonb
            WHEN kind = 'reader_text' THEN
                COALESCE(jsonb_typeof(data->'title') = 'string' AND jsonb_typeof(data->'content') = 'string'
                    AND char_length(data->>'content') > 0, false)
            WHEN kind = 'custom_sentence' THEN
                COALESCE(jsonb_typeof(data->'chinese_text') = 'string'
                    AND char_length(data->>'chinese_text') > 0, false)
            WHEN kind = 'grammar_lesson' THEN
                COALESCE(jsonb_typeof(data->'title') = 'string' AND char_length(data->>'title') > 0
                    AND jsonb_typeof(data->'summary') = 'string' AND char_length(data->>'summary') > 0, false)
            WHEN kind = 'grammar_progress' THEN
                COALESCE((data->>'status') IN ('not_started', 'studying', 'mastered'), false)
            WHEN kind = 'media_track' THEN
                COALESCE(jsonb_typeof(data->'track_key') = 'string' AND char_length(data->>'track_key') > 0
                    AND jsonb_typeof(data->'url') = 'string' AND char_length(data->>'url') > 0
                    AND jsonb_typeof(data->'title') = 'string' AND char_length(data->>'title') > 0
                    AND jsonb_typeof(data->'cues') = 'array', false)
            ELSE COALESCE(
                char_length(data->>'sentence_key') BETWEEN 1 AND 150
                AND (data->>'seen_count') ~ '^[0-9]{1,9}$'
                AND (data->>'pass_count') ~ '^[0-9]{1,9}$'
                AND (data->>'fail_count') ~ '^[0-9]{1,9}$'
                AND (data->>'mastery_tier') ~ '^[0-2]$'
                AND COALESCE(data->>'xp_adjustment', '0') ~ '^-?[0-9]{1,9}$', false)
        END);

COMMIT;
