package supabase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

// MineHanziRequest describes a 1-click request to create/activate a Hanzi FSRS card.
type MineHanziRequest struct {
	Literal      string   `json:"literal"`
	Facets       []string `json:"facets,omitempty"`
	SentenceText string   `json:"sentence_text,omitempty"`
	Translation  string   `json:"translation,omitempty"`
	SourceType   string   `json:"source_type,omitempty"`
	SourceTitle  string   `json:"source_title,omitempty"`
	SourceURL    string   `json:"source_url,omitempty"`
}

// MineHanziResult summarizes the mined Hanzi cards.
type MineHanziResult struct {
	Literal    string   `json:"literal"`
	SentenceID string   `json:"sentence_id,omitempty"`
	CardIDs    []string `json:"card_ids"`
	Created    int      `json:"created"`
}

// MineVocabRequest describes a 1-click request to mine a word (+ optional context sentence).
type MineVocabRequest struct {
	Simplified          string   `json:"simplified"`
	Traditional         string   `json:"traditional,omitempty"`
	Pinyin              string   `json:"pinyin,omitempty"`
	PoSTags             []string `json:"pos_tags,omitempty"`
	MeaningsEN          []string `json:"meanings_en,omitempty"`
	Facets              []string `json:"facets,omitempty"`
	SentenceText        string   `json:"sentence_text,omitempty"`
	TargetPoS           string   `json:"target_pos,omitempty"`
	Translation         string   `json:"translation,omitempty"`
	SourceType          string   `json:"source_type,omitempty"`
	SourceTitle         string   `json:"source_title,omitempty"`
	SourceURL           string   `json:"source_url,omitempty"`
	EnqueueMissingHanzi *bool    `json:"enqueue_missing_hanzi,omitempty"`
}

// MineVocabResult summarizes the mined vocabulary card and any Hanzi queued under Hanzi-First gating.
type MineVocabResult struct {
	VocabID       string   `json:"vocab_id"`
	Simplified    string   `json:"simplified"`
	SentenceID    string   `json:"sentence_id,omitempty"`
	CardIDs       []string `json:"card_ids"`
	Created       int      `json:"created"`
	EnqueuedHanzi []string `json:"enqueued_hanzi,omitempty"`
}

// LoadUserKnownSnapshot loads the user's Hanzi-First gate preferences and active card summaries.
func LoadUserKnownSnapshot(ctx context.Context, pool *pgxpool.Pool, userID string) (*dictionary.UserKnownSnapshot, error) {
	snap := &dictionary.UserKnownSnapshot{
		Hanzi:                 make(map[string]dictionary.CardSummary),
		VocabBySimplified:     make(map[string]dictionary.CardSummary),
		VocabByID:             make(map[string]dictionary.CardSummary),
		EnforceHanziFirstGate: true,
		HanziUnlockMinStab:    1.0,
	}

	if userID == "" {
		return snap, nil
	}

	err := pool.QueryRow(ctx, `
		SELECT enforce_hanzi_first_gate, hanzi_unlock_min_stability
		FROM public.user_settings
		WHERE user_id = $1::uuid
	`, userID).Scan(&snap.EnforceHanziFirstGate, &snap.HanziUnlockMinStab)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("falha ao carregar user_settings: %w", err)
	}

	rows, err := pool.Query(ctx, `
		SELECT
			c.id::text,
			c.subject_type::text,
			COALESCE(c.hanzi_literal, ''),
			COALESCE(c.vocab_id::text, ''),
			COALESCE(v.simplified, ''),
			c.state::text,
			c.reps,
			c.lapses,
			c.stability
		FROM public.cards c
		LEFT JOIN public.vocab_items v ON v.id = c.vocab_id
		WHERE c.user_id = $1::uuid AND c.is_suspended = false
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar cards do usuário: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var cardID, subjType, hanziLit, vocabID, simplified, stateStr string
		var reps, lapses int32
		var stab float64
		if err := rows.Scan(&cardID, &subjType, &hanziLit, &vocabID, &simplified, &stateStr, &reps, &lapses, &stab); err != nil {
			return nil, fmt.Errorf("falha ao ler card do usuário: %w", err)
		}

		summary := dictionary.CardSummary{
			CardID:    cardID,
			State:     domain.FSRSState(stateStr),
			Reps:      reps,
			Lapses:    lapses,
			Stability: stab,
		}

		switch domain.CardSubjectType(subjType) {
		case domain.CardSubjectHanzi:
			if hanziLit != "" {
				mergeCardSummary(snap.Hanzi, hanziLit, summary)
			}
		case domain.CardSubjectVocab:
			if vocabID != "" {
				mergeCardSummary(snap.VocabByID, vocabID, summary)
			}
			if simplified != "" {
				mergeCardSummary(snap.VocabBySimplified, simplified, summary)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro durante leitura de cards do usuário: %w", err)
	}

	return snap, nil
}

func mergeCardSummary(dst map[string]dictionary.CardSummary, key string, candidate dictionary.CardSummary) {
	cur, exists := dst[key]
	if !exists {
		dst[key] = candidate
		return
	}
	maxLapses := cur.Lapses
	if candidate.Lapses > maxLapses {
		maxLapses = candidate.Lapses
	}
	winner := cur
	if candidate.Stability > cur.Stability || (candidate.Stability == cur.Stability && candidate.Reps > cur.Reps) {
		winner = candidate
	}
	winner.Lapses = maxLapses
	dst[key] = winner
}

// MineHanzi ensures the Hanzi exists and creates/activates FSRS card(s) for the user.
func MineHanzi(ctx context.Context, pool *pgxpool.Pool, userID string, req MineHanziRequest, fallback *domain.Hanzi) (MineHanziResult, error) {
	var res MineHanziResult
	lit, err := domain.ValidateSingleHanzi(req.Literal)
	if err != nil {
		return res, err
	}
	res.Literal = lit

	tx, err := pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("falha ao iniciar transação MineHanzi: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := ensureHanziRowTx(ctx, tx, lit, fallback); err != nil {
		return res, err
	}

	facets, _, _, err := loadUserCardPrefsTx(ctx, tx, userID)
	if err != nil {
		return res, err
	}
	if len(req.Facets) > 0 {
		facets = domain.SanitizeFacets(req.Facets)
	}
	if len(facets) == 0 {
		facets = []string{"meaning"}
	}

	var sentenceID *string
	if strings.TrimSpace(req.SentenceText) != "" {
		var missingOrNoSent bool
		_ = tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE sentence_id IS NOT NULL) < $3
			FROM public.cards
			WHERE user_id = $1::uuid AND subject_type = 'hanzi' AND hanzi_literal = $2 AND facet = ANY($4::card_facet[])
		`, userID, lit, len(facets), facets).Scan(&missingOrNoSent)
		if missingOrNoSent {
			sid, err := insertSentenceTx(ctx, tx, userID, &lit, nil, req.SentenceText, lit, "", "", req.Translation, req.SourceType, req.SourceTitle, req.SourceURL)
			if err != nil {
				return res, err
			}
			sentenceID = &sid
			res.SentenceID = sid
		}
	}

	for _, facet := range facets {
		var cardID string
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM public.cards
			WHERE user_id = $1::uuid AND subject_type = 'hanzi' AND hanzi_literal = $2 AND facet = $3::card_facet
			ORDER BY reps DESC, stability DESC, created_at ASC
			LIMIT 1
		`, userID, lit, facet).Scan(&cardID)
		if err == nil && cardID != "" {
			_, _ = tx.Exec(ctx, `
				UPDATE public.cards
				SET is_suspended = false, is_buried = false,
				    learning_step = CASE WHEN state = 'new' AND learning_step = 0 THEN 1 ELSE learning_step END,
				    sentence_id = COALESCE(sentence_id, $3::uuid),
				    updated_at = now()
				WHERE id = $1::uuid AND user_id = $2::uuid
			`, cardID, userID, sentenceID)
			res.CardIDs = append(res.CardIDs, cardID)
			continue
		}

		err = tx.QueryRow(ctx, `
			INSERT INTO public.cards (user_id, subject_type, hanzi_literal, sentence_id, facet, learning_step)
			VALUES ($1::uuid, 'hanzi', $2, $3::uuid, $4::card_facet, 1)
			ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING
			RETURNING id::text
		`, userID, lit, sentenceID, facet).Scan(&cardID)
		if err == nil {
			res.Created++
		} else if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `
				SELECT id::text FROM public.cards
				WHERE user_id = $1::uuid AND subject_type = 'hanzi' AND hanzi_literal = $2 AND facet = $3::card_facet
				LIMIT 1
			`, userID, lit, facet).Scan(&cardID)
		}
		if err != nil {
			return res, fmt.Errorf("falha ao inserir card hanzi (%s/%s): %w", lit, facet, err)
		}
		if cardID != "" {
			res.CardIDs = append(res.CardIDs, cardID)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return res, fmt.Errorf("falha ao confirmar MineHanzi: %w", err)
	}
	return res, nil
}

// MineVocab promotes a word (from HSK or CC-CEDICT) to vocab_items if needed, saves an optional
// context sentence, creates vocab card(s), and optionally queues missing constituent Hanzi cards.
func MineVocab(ctx context.Context, pool *pgxpool.Pool, userID string, req MineVocabRequest, engine *dictionary.Engine) (MineVocabResult, error) {
	var res MineVocabResult
	simp := strings.TrimSpace(req.Simplified)
	if simp == "" || len(domain.ExtractHanziRunes(simp)) == 0 {
		return res, fmt.Errorf("%w: simplified deve conter caracteres Hanzi", domain.ErrInvalidInput)
	}
	res.Simplified = simp

	trad := strings.TrimSpace(req.Traditional)
	pinyin := strings.TrimSpace(req.Pinyin)
	pinyinNum := ""
	zhuyin := ""
	posTags := req.PoSTags
	meanings := req.MeaningsEN

	var lookedUp *dictionary.WordLayer
	var hanziLayers []dictionary.HanziLayer
	if engine != nil {
		w, hl, posList, ok := engine.LookupWord(simp, nil)
		if ok && w != nil {
			lookedUp = w
			hanziLayers = hl
			if trad == "" {
				trad = w.Traditional
			}
			if pinyin == "" {
				pinyin = w.Pinyin
			}
			pinyinNum = w.PinyinNumbered
			zhuyin = w.Zhuyin
			if len(posTags) == 0 {
				for _, p := range posList {
					posTags = append(posTags, p.Code)
				}
			}
			if len(meanings) == 0 {
				meanings = w.MeaningsEN
			}
		}
	}
	if trad == "" {
		trad = simp
	}
	if pinyin == "" {
		pinyin = simp
	}
	if pinyinNum == "" {
		pinyinNum = dictionary.MarksToNumbered(pinyin)
	}
	if posTags == nil {
		posTags = []string{}
	}
	if meanings == nil {
		meanings = []string{}
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("falha ao iniciar transação MineVocab: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// 1. Ensure constituent Hanzi exist
	hanziByLit := make(map[string]*domain.Hanzi)
	for _, hl := range hanziLayers {
		hanziByLit[hl.Literal] = &domain.Hanzi{
			Literal:        hl.Literal,
			Traditional:    hl.Traditional,
			PinyinReadings: hl.PinyinReadings,
			MeaningsEN:     hl.MeaningsEN,
			Radical:        hl.Radical,
			StrokeCount:    hl.StrokeCount,
			Decomposition:  hl.Decomposition,
		}
	}
	runes := domain.ExtractHanziRunes(simp)
	for _, r := range runes {
		lit := string(r)
		if err := ensureHanziRowTx(ctx, tx, lit, hanziByLit[lit]); err != nil {
			return res, err
		}
	}

	// 2. Resolve or promote vocab_items
	var vocabID string
	if lookedUp != nil && lookedUp.VocabID != "" {
		vocabID = lookedUp.VocabID
	} else {
		var existingID string
		_ = tx.QueryRow(ctx, `
			SELECT id::text FROM public.vocab_items WHERE simplified = $1 ORDER BY hsk_level_min ASC NULLS LAST LIMIT 1
		`, simp).Scan(&existingID)
		if existingID != "" {
			vocabID = existingID
		} else {
			if engine != nil && lookedUp == nil {
				return res, fmt.Errorf("%w: palavra %q não consta no catálogo do dicionário", domain.ErrNotFound, simp)
			}
			err := tx.QueryRow(ctx, `
				INSERT INTO public.vocab_items (
					simplified, traditional, pinyin, pinyin_numbered, zhuyin,
					pos_tags, meanings_en, meanings_pt
				)
				VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7, '{}'::text[])
				ON CONFLICT (simplified, traditional, pinyin) DO UPDATE SET
					updated_at = now()
				RETURNING id::text
			`, simp, trad, pinyin, pinyinNum, zhuyin, posTags, meanings).Scan(&vocabID)
			if err != nil {
				return res, fmt.Errorf("falha ao garantir vocab_items para %s: %w", simp, err)
			}

			for posIdx, r := range runes {
				if _, err := tx.Exec(ctx, `
					INSERT INTO public.vocab_hanzi_map (vocab_id, position, hanzi_char)
					VALUES ($1::uuid, $2, $3)
					ON CONFLICT (vocab_id, position) DO NOTHING
				`, vocabID, int16(posIdx), string(r)); err != nil {
					return res, fmt.Errorf("falha ao mapear vocab_hanzi_map para %s: %w", simp, err)
				}
			}
		}
	}
	res.VocabID = vocabID

	// 3. Load card facets and only insert context sentence if needed
	hanziFacets, vocabFacets, enforceGate, err := loadUserCardPrefsTx(ctx, tx, userID)
	if err != nil {
		return res, err
	}
	if len(req.Facets) > 0 {
		vocabFacets = domain.SanitizeFacets(req.Facets)
	}
	if len(vocabFacets) == 0 {
		vocabFacets = []string{"meaning"}
	}

	var sentenceID *string
	if strings.TrimSpace(req.SentenceText) != "" {
		var missingOrNoSent bool
		_ = tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE sentence_id IS NOT NULL) < $3
			FROM public.cards
			WHERE user_id = $1::uuid AND subject_type = 'vocab' AND vocab_id = $2::uuid AND facet = ANY($4::card_facet[])
		`, userID, vocabID, len(vocabFacets), vocabFacets).Scan(&missingOrNoSent)
		if missingOrNoSent {
			sid, err := insertSentenceTx(ctx, tx, userID, nil, &vocabID, req.SentenceText, simp, req.TargetPoS, pinyin, req.Translation, req.SourceType, req.SourceTitle, req.SourceURL)
			if err != nil {
				return res, err
			}
			sentenceID = &sid
			res.SentenceID = sid
		}
	}

	for _, facet := range vocabFacets {
		var cardID string
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM public.cards
			WHERE user_id = $1::uuid AND subject_type = 'vocab' AND vocab_id = $2::uuid AND facet = $3::card_facet
			ORDER BY reps DESC, stability DESC, created_at ASC
			LIMIT 1
		`, userID, vocabID, facet).Scan(&cardID)
		if err == nil && cardID != "" {
			_, _ = tx.Exec(ctx, `
				UPDATE public.cards
				SET is_suspended = false, is_buried = false,
				    learning_step = CASE WHEN state = 'new' AND learning_step = 0 THEN 1 ELSE learning_step END,
				    sentence_id = COALESCE(sentence_id, $3::uuid),
				    updated_at = now()
				WHERE id = $1::uuid AND user_id = $2::uuid
			`, cardID, userID, sentenceID)
			res.CardIDs = append(res.CardIDs, cardID)
			continue
		}

		err = tx.QueryRow(ctx, `
			INSERT INTO public.cards (user_id, subject_type, vocab_id, sentence_id, facet, learning_step)
			VALUES ($1::uuid, 'vocab', $2::uuid, $3::uuid, $4::card_facet, 1)
			ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING
			RETURNING id::text
		`, userID, vocabID, sentenceID, facet).Scan(&cardID)
		if err == nil {
			res.Created++
		} else if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `
				SELECT id::text FROM public.cards
				WHERE user_id = $1::uuid AND subject_type = 'vocab' AND vocab_id = $2::uuid AND facet = $3::card_facet
				LIMIT 1
			`, userID, vocabID, facet).Scan(&cardID)
		}
		if err != nil {
			return res, fmt.Errorf("falha ao inserir card vocab (%s/%s): %w", simp, facet, err)
		}
		if cardID != "" {
			res.CardIDs = append(res.CardIDs, cardID)
		}
	}

	// 5. Hanzi-First: automatically enqueue missing constituent Hanzi cards if enabled
	shouldEnqueue := enforceGate
	if req.EnqueueMissingHanzi != nil {
		shouldEnqueue = *req.EnqueueMissingHanzi
	}
	if shouldEnqueue {
		if len(hanziFacets) == 0 {
			hanziFacets = []string{"meaning"}
		}
		seenLit := make(map[string]struct{}, len(runes))
		for _, r := range runes {
			lit := string(r)
			if _, seen := seenLit[lit]; seen {
				continue
			}
			seenLit[lit] = struct{}{}

			var hasAny bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM public.cards
					WHERE user_id = $1::uuid AND subject_type = 'hanzi' AND hanzi_literal = $2
				)
			`, userID, lit).Scan(&hasAny); err != nil {
				return res, fmt.Errorf("falha ao checar card existente do hanzi %s: %w", lit, err)
			}
			if hasAny {
				continue
			}

			enqueued := false
			for _, hf := range hanziFacets {
				tag, err := tx.Exec(ctx, `
					INSERT INTO public.cards (user_id, subject_type, hanzi_literal, facet, learning_step)
					VALUES ($1::uuid, 'hanzi', $2, $3::card_facet, 1)
					ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING
				`, userID, lit, hf)
				if err != nil {
					return res, fmt.Errorf("falha ao enfileirar hanzi %s (%s): %w", lit, hf, err)
				}
				if tag.RowsAffected() > 0 {
					enqueued = true
				}
			}
			if enqueued {
				res.EnqueuedHanzi = append(res.EnqueuedHanzi, lit)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return res, fmt.Errorf("falha ao confirmar MineVocab: %w", err)
	}

	if engine != nil && (lookedUp == nil || lookedUp.VocabID == "") {
		engine.RegisterVocab(domain.VocabItem{
			ID:             vocabID,
			Simplified:     simp,
			Traditional:    trad,
			Pinyin:         pinyin,
			PinyinNumbered: pinyinNum,
			Zhuyin:         zhuyin,
			PoSTags:        posTags,
			MeaningsEN:     meanings,
			MeaningsPT:     []string{},
		})
	}

	return res, nil
}

func ensureHanziRowTx(ctx context.Context, tx pgx.Tx, literal string, fallback *domain.Hanzi) error {
	var trad, rad, decomp string
	var pinyins, meanings []string
	if fallback != nil {
		trad = fallback.Traditional
		rad = fallback.Radical
		decomp = fallback.Decomposition
		pinyins = fallback.PinyinReadings
		meanings = fallback.MeaningsEN
	}
	if pinyins == nil {
		pinyins = []string{}
	}
	if meanings == nil {
		meanings = []string{}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO public.hanzi (literal, traditional, pinyin_readings, meanings_en, radical, decomposition)
		VALUES ($1, NULLIF($2, ''), $3, $4, NULLIF($5, ''), NULLIF($6, ''))
		ON CONFLICT (literal) DO NOTHING
	`, literal, trad, pinyins, meanings, rad, decomp)
	if err != nil {
		return fmt.Errorf("falha ao garantir registro hanzi %s: %w", literal, err)
	}
	return nil
}

func insertSentenceTx(
	ctx context.Context,
	tx pgx.Tx,
	userID string,
	targetHanzi *string,
	targetVocabID *string,
	chineseText, targetWord, targetPoS, pinyinText, translation, sourceType, sourceTitle, sourceURL string,
) (string, error) {
	st := string(domain.NormalizeSourceType(sourceType))
	var sid string
	err := tx.QueryRow(ctx, `
		INSERT INTO public.sentences (
			user_id, target_hanzi, target_vocab_id, chinese_text,
			target_word_text, target_pos, pinyin_text, translation_text,
			source_type, source_title, source_url
		)
		VALUES (
			$1::uuid, $2, $3::uuid, $4,
			NULLIF($5, ''), NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, ''),
			$9::mining_source_type, NULLIF($10, ''), NULLIF($11, '')
		)
		RETURNING id::text
	`, userID, targetHanzi, targetVocabID, strings.TrimSpace(chineseText),
		strings.TrimSpace(targetWord), strings.TrimSpace(targetPoS), strings.TrimSpace(pinyinText), strings.TrimSpace(translation),
		st, strings.TrimSpace(sourceTitle), strings.TrimSpace(sourceURL),
	).Scan(&sid)
	if err != nil {
		return "", fmt.Errorf("falha ao salvar frase de contexto: %w", err)
	}
	return sid, nil
}

func loadUserCardPrefsTx(ctx context.Context, tx pgx.Tx, userID string) (hanziFacets []string, vocabFacets []string, enforceGate bool, err error) {
	enforceGate = true
	hanziFacets = []string{"meaning", "write"}
	vocabFacets = []string{"meaning", "audio"}

	err = tx.QueryRow(ctx, `
		SELECT
			enabled_hanzi_facets::text[],
			enabled_vocab_facets::text[],
			enforce_hanzi_first_gate
		FROM public.user_settings
		WHERE user_id = $1::uuid
	`, userID).Scan(&hanziFacets, &vocabFacets, &enforceGate)
	if errors.Is(err, pgx.ErrNoRows) {
		return []string{"meaning", "write"}, []string{"meaning", "audio"}, true, nil
	}
	if err != nil {
		return nil, nil, true, fmt.Errorf("falha ao consultar preferências de card do usuário: %w", err)
	}
	return hanziFacets, vocabFacets, enforceGate, nil
}
