package localdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// ============================================================================
// Background Bidirectional Sync Worker (Local SQLite <-> Supabase Cloud)
// ============================================================================

// SyncWorker pushes local outbox mutations to Supabase Cloud and pulls incremental remote updates.
type SyncWorker struct {
	store     *Store
	dbURL     string
	userID    string
	pool      *pgxpool.Pool
	ownsPool  bool
	triggerCh chan struct{}

	ctx       context.Context
	cancel    context.CancelFunc
	pass      chan struct{}
	muLife    sync.Mutex
	started   bool
	loop      sync.WaitGroup
	closeOnce sync.Once
	mu        sync.RWMutex
	st        SyncStatus
}

// NewSyncWorker constructs a background sync worker. pool may be nil at offline boot (opened lazily later).
func NewSyncWorker(ctx context.Context, store *Store, dbURL, userID string, pool *pgxpool.Pool) *SyncWorker {
	initialState := "offline"
	if pool != nil {
		initialState = "syncing"
	}
	pend, err := store.PendingSyncCount(ctx)
	if err != nil {
		log.Printf("[sync] falha ao contar pendencias iniciais: %v", err)
	}
	var lastSync *time.Time
	if raw, err := store.GetMeta(ctx, "user_last_pull_at"); err == nil && raw != "" {
		t := parseTimeUTC(raw)
		if !t.IsZero() {
			lastSync = &t
		}
	}
	workerCtx, cancel := context.WithCancel(ctx)
	return &SyncWorker{
		store:     store,
		dbURL:     dbURL,
		userID:    userID,
		pool:      pool,
		triggerCh: make(chan struct{}, 1),
		ctx:       workerCtx,
		cancel:    cancel,
		pass:      make(chan struct{}, 1),
		st: SyncStatus{
			Mode:       "local_first",
			Online:     pool != nil,
			State:      initialState,
			Pending:    pend,
			LastSyncAt: lastSync,
		},
	}
}

// Close cancels the worker and waits for its loop and any active sync before closing its pool.
func (w *SyncWorker) Close() {
	w.closeOnce.Do(func() {
		w.muLife.Lock()
		w.cancel()
		w.muLife.Unlock()
		w.loop.Wait()
		w.pass <- struct{}{}
		defer func() { <-w.pass }()
		if w.ownsPool && w.pool != nil {
			w.pool.Close()
		}
		w.pool = nil
	})
}

// Status returns a current snapshot of sync connectivity and pending queue count.
func (w *SyncWorker) Status(ctx context.Context) SyncStatus {
	w.mu.RLock()
	st := w.st
	w.mu.RUnlock()
	if pend, err := w.store.PendingSyncCount(ctx); err == nil {
		st.Pending = pend
	}
	return st
}

// Trigger requests an asynchronous sync pass soon after a local mutation.
func (w *SyncWorker) Trigger() {
	select {
	case w.triggerCh <- struct{}{}:
	default:
	}
}

// Start starts one periodic loop for the lifetime of the worker.
func (w *SyncWorker) Start() {
	w.muLife.Lock()
	defer w.muLife.Unlock()
	if w.started || w.ctx.Err() != nil {
		return
	}
	w.started = true
	w.loop.Go(func() {
		w.runBackgroundPass()
		ticker := time.NewTicker(45 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-w.ctx.Done():
				return
			case <-w.triggerCh:
				// Coalesce burst mutations briefly before pushing
				timer := time.NewTimer(1500 * time.Millisecond)
				select {
				case <-w.ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
				w.runBackgroundPass()
			case <-ticker.C:
				w.runBackgroundPass()
			}
		}
	})
}

func (w *SyncWorker) runBackgroundPass() {
	if err := w.SyncNow(w.ctx); err != nil && w.ctx.Err() == nil {
		log.Printf("[sync] sincronização em segundo plano falhou: %v", err)
	}
}

// SyncNow executes an immediate push-outbox + pull-delta pass against Supabase Cloud.
func (w *SyncWorker) SyncNow(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(w.ctx, cancel)
	defer stop()
	select {
	case <-w.ctx.Done():
		return w.ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	case w.pass <- struct{}{}:
	}
	defer func() { <-w.pass }()
	if err := w.ctx.Err(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	pend, err := w.store.PendingSyncCount(ctx)
	if err != nil {
		return fmt.Errorf("falha ao contar fila de sincronização: %w", err)
	}
	if w.dbURL == "" {
		w.setStatus(false, "offline", pend, "DATABASE_URL não configurada (modo somente offline)")
		return nil
	}

	w.setStatus(w.pool != nil, "syncing", pend, "")

	pool, err := w.ensurePool(ctx)
	if err != nil {
		w.setStatus(false, "offline", pend, "")
		return ctx.Err()
	}

	syncCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	var libraryReady, tutorReady bool
	var pullStarted time.Time
	if err := pool.QueryRow(syncCtx, `
		SELECT to_regclass('public.learning_items') IS NOT NULL,
		       to_regclass('public.tutor_threads') IS NOT NULL,
		       clock_timestamp()
	`).Scan(&libraryReady, &tutorReady, &pullStarted); err != nil {
		w.setStatus(false, "offline", pend, err.Error())
		return fmt.Errorf("falha ao verificar o destino de sincronização: %w", err)
	}
	if err := w.pushOutbox(syncCtx, pool, libraryReady, tutorReady); err != nil {
		pendAfter, _ := w.store.PendingSyncCount(ctx)
		log.Printf("[sync] push pendente (%d na fila): %v", pendAfter, err)
		w.setStatus(false, "offline", pendAfter, err.Error())
		return err
	}

	if w.userID != "" {
		var since time.Time
		if raw, err := w.store.GetMeta(syncCtx, "user_last_pull_at"); err == nil && raw != "" {
			if t := parseTimeUTC(raw); !t.IsZero() {
				since = t.Add(-5 * time.Second)
			}
		}
		if err := pullUserSince(syncCtx, w.store, pool, w.userID, since); err != nil {
			pendAfter, _ := w.store.PendingSyncCount(ctx)
			log.Printf("[sync] pull incremental falhou: %v", err)
			w.setStatus(false, "offline", pendAfter, err.Error())
			return err
		}
		if libraryReady {
			items, err := supabase.ListLearningItems(syncCtx, pool, w.userID)
			if err == nil {
				err = w.store.pullLearningItems(syncCtx, items)
			}
			if err != nil {
				w.setStatus(false, "offline", pend, err.Error())
				return fmt.Errorf("falha ao sincronizar biblioteca de estudo: %w", err)
			}
		}
		if tutorReady {
			tutorState, err := supabase.GetTutorState(syncCtx, pool, w.userID)
			if err == nil {
				err = w.store.pullTutorState(syncCtx, w.userID, tutorState)
			}
			if err != nil {
				w.setStatus(false, "offline", pend, err.Error())
				return fmt.Errorf("falha ao sincronizar Tutor AI: %w", err)
			}
		}
		if err := w.store.SetMeta(syncCtx, "user_last_pull_at", formatTimeUTC(pullStarted)); err != nil {
			log.Printf("[sync] falha ao atualizar user_last_pull_at: %v", err)
		}
	}

	pendAfter, _ := w.store.PendingSyncCount(ctx)
	now := time.Now().UTC()
	w.mu.Lock()
	w.st.Online = true
	w.st.State = "synced"
	w.st.Pending = pendAfter
	w.st.LastSyncAt = &now
	w.st.LastError = ""
	w.mu.Unlock()
	return nil
}

func (w *SyncWorker) ensurePool(ctx context.Context) (*pgxpool.Pool, error) {
	if w.pool != nil {
		pingCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		err := w.pool.Ping(pingCtx)
		cancel()
		if err == nil {
			return w.pool, nil
		}
		if w.ownsPool {
			w.pool.Close()
		}
		w.pool = nil
		w.ownsPool = false
	}

	openCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	pool, err := supabase.OpenPool(openCtx, w.dbURL)
	if err != nil {
		return nil, err
	}
	w.pool = pool
	w.ownsPool = true
	return w.pool, nil
}

func (w *SyncWorker) setStatus(online bool, state string, pending int, lastErr string) {
	w.mu.Lock()
	w.st.Online = online
	w.st.State = state
	w.st.Pending = pending
	w.st.LastError = lastErr
	w.mu.Unlock()
}

type outboxRow struct {
	seq        int64
	entityType string
	entityID   string
	op         string
	payload    string
}

func (w *SyncWorker) pushOutbox(ctx context.Context, pool *pgxpool.Pool, libraryReady, tutorReady bool) error {
	var highWater int64
	if err := w.store.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM sync_outbox").Scan(&highWater); err != nil {
		return fmt.Errorf("falha ao delimitar o lote de sincronização: %w", err)
	}
	for {
		rows, err := w.store.db.QueryContext(ctx, `
			SELECT seq, entity_type, entity_id, op, payload_json
			FROM sync_outbox
			WHERE seq <= ?
			  AND (? OR entity_type <> 'learning_item')
			  AND (? OR entity_type <> 'tutor_sync')
			ORDER BY seq ASC
			LIMIT 100
		`, highWater, libraryReady, tutorReady)
		if err != nil {
			return err
		}
		var batch []outboxRow
		for rows.Next() {
			var r outboxRow
			if err := rows.Scan(&r.seq, &r.entityType, &r.entityID, &r.op, &r.payload); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("falha ao percorrer o lote de sincronização: %w", err)
		}
		rows.Close()
		if len(batch) == 0 {
			return nil
		}

		for _, item := range batch {
			if err := applyOutboxToPostgres(ctx, pool, item); err != nil {
				if _, uerr := w.store.db.ExecContext(ctx, `
					UPDATE sync_outbox SET attempts = attempts + 1, last_error = ? WHERE seq = ?
				`, err.Error(), item.seq); uerr != nil {
					log.Printf("[sync] falha ao registrar erro no outbox seq=%d: %v", item.seq, uerr)
				}
				return err
			}
			if _, err := w.store.db.ExecContext(ctx, `DELETE FROM sync_outbox WHERE seq = ?`, item.seq); err != nil {
				return err
			}
		}
		if len(batch) < 100 {
			return nil
		}
	}
}

func applyOutboxToPostgres(ctx context.Context, pool *pgxpool.Pool, item outboxRow) error {
	switch item.entityType + ":" + item.op {
	case "tutor_sync:upsert":
		var payload supabase.TutorSyncPayload
		if err := json.Unmarshal([]byte(item.payload), &payload); err != nil {
			return fmt.Errorf("falha ao ler sync do Tutor %s: %w", item.entityID, err)
		}
		var userID string
		if payload.Config != nil && payload.Config.UserID != "" {
			userID = payload.Config.UserID
		} else if len(payload.Threads) > 0 && payload.Threads[0].UserID != "" {
			userID = payload.Threads[0].UserID
		} else if len(payload.Messages) > 0 && payload.Messages[0].UserID != "" {
			userID = payload.Messages[0].UserID
		} else if len(payload.WordExamples) > 0 && payload.WordExamples[0].UserID != "" {
			userID = payload.WordExamples[0].UserID
		}
		if userID == "" {
			return nil
		}
		return supabase.ApplyTutorSync(ctx, pool, userID, payload)

	case "learning_item:upsert":
		var record supabase.LearningItem
		if err := json.Unmarshal([]byte(item.payload), &record); err != nil {
			return fmt.Errorf("falha ao ler item da biblioteca %s: %w", item.entityID, err)
		}
		return supabase.ApplyLearningItem(ctx, pool, record)

	case "hanzi:ensure":
		var p struct {
			Literal        string   `json:"literal"`
			Traditional    string   `json:"traditional"`
			PinyinReadings []string `json:"pinyin_readings"`
			MeaningsEN     []string `json:"meanings_en"`
			Radical        string   `json:"radical"`
			Decomposition  string   `json:"decomposition"`
		}
		if err := json.Unmarshal([]byte(item.payload), &p); err != nil {
			return err
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO public.hanzi (literal, traditional, pinyin_readings, meanings_en, radical, decomposition)
			VALUES ($1, NULLIF($2, ''), $3, $4, NULLIF($5, ''), NULLIF($6, ''))
			ON CONFLICT (literal) DO NOTHING
		`, p.Literal, p.Traditional, nonNilStrs(p.PinyinReadings), nonNilStrs(p.MeaningsEN), p.Radical, p.Decomposition)
		return err

	case "vocab:upsert":
		var p struct {
			ID             string   `json:"id"`
			Simplified     string   `json:"simplified"`
			Traditional    string   `json:"traditional"`
			Pinyin         string   `json:"pinyin"`
			PinyinNumbered string   `json:"pinyin_numbered"`
			Zhuyin         string   `json:"zhuyin"`
			PoSTags        []string `json:"pos_tags"`
			MeaningsEN     []string `json:"meanings_en"`
			HanziChars     []string `json:"hanzi_chars"`
		}
		if err := json.Unmarshal([]byte(item.payload), &p); err != nil {
			return err
		}
		var remoteID string
		err := pool.QueryRow(ctx, `
			INSERT INTO public.vocab_items (
				id, simplified, traditional, pinyin, pinyin_numbered, zhuyin,
				pos_tags, meanings_en, meanings_pt
			) VALUES ($1::uuid, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7, $8, '{}'::text[])
			ON CONFLICT (simplified, traditional, pinyin) DO UPDATE SET
				updated_at = now()
			RETURNING id::text
		`, p.ID, p.Simplified, p.Traditional, p.Pinyin, p.PinyinNumbered, p.Zhuyin,
			nonNilStrs(p.PoSTags), nonNilStrs(p.MeaningsEN)).Scan(&remoteID)
		if err != nil {
			return err
		}
		for posIdx, ch := range p.HanziChars {
			if _, err := pool.Exec(ctx, `
				INSERT INTO public.vocab_hanzi_map (vocab_id, position, hanzi_char)
				VALUES ($1::uuid, $2, $3)
				ON CONFLICT (vocab_id, position) DO NOTHING
			`, remoteID, int16(posIdx), ch); err != nil {
				return err
			}
		}
		return nil

	case "sentence:upsert":
		var p struct {
			ID              string `json:"id"`
			UserID          string `json:"user_id"`
			TargetHanzi     string `json:"target_hanzi"`
			TargetVocabID   string `json:"target_vocab_id"`
			ChineseText     string `json:"chinese_text"`
			TargetWordText  string `json:"target_word_text"`
			TargetPoS       string `json:"target_pos"`
			PinyinText      string `json:"pinyin_text"`
			TranslationText string `json:"translation_text"`
			SourceType      string `json:"source_type"`
			SourceTitle     string `json:"source_title"`
			SourceURL       string `json:"source_url"`
			CreatedAt       string `json:"created_at"`
		}
		if err := json.Unmarshal([]byte(item.payload), &p); err != nil {
			return err
		}
		createdAt := parseTimeUTC(p.CreatedAt)
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO public.sentences (
				id, user_id, target_hanzi, target_vocab_id, chinese_text,
				target_word_text, target_pos, pinyin_text, translation_text,
				source_type, source_title, source_url, created_at
			) VALUES (
				$1::uuid, NULLIF($2, '')::uuid, NULLIF($3, ''), NULLIF($4, '')::uuid, $5,
				NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, ''), NULLIF($9, ''),
				$10::mining_source_type, NULLIF($11, ''), NULLIF($12, ''), $13
			) ON CONFLICT (id) DO NOTHING
		`, p.ID, p.UserID, p.TargetHanzi, p.TargetVocabID, p.ChineseText,
			p.TargetWordText, p.TargetPoS, p.PinyinText, p.TranslationText,
			p.SourceType, p.SourceTitle, p.SourceURL, createdAt)
		return err

	case "user_settings:upsert":
		var p struct {
			UserID                string    `json:"user_id"`
			DailyNewHanziLimit    int16     `json:"daily_new_hanzi_limit"`
			DailyNewVocabLimit    int16     `json:"daily_new_vocab_limit"`
			DailyReviewLimit      int16     `json:"daily_review_limit"`
			EnforceHanziFirstGate bool      `json:"enforce_hanzi_first_gate"`
			HanziUnlockMinStab    float64   `json:"hanzi_unlock_min_stability"`
			DesiredRetention      float64   `json:"desired_retention"`
			FSRSWeights           []float64 `json:"fsrs_weights"`
			EnabledHanziFacets    []string  `json:"enabled_hanzi_facets"`
			EnabledVocabFacets    []string  `json:"enabled_vocab_facets"`
			ShowTraditional       bool      `json:"show_traditional"`
			ShowZhuyin            bool      `json:"show_zhuyin"`
			UpdatedAt             string    `json:"updated_at"`
		}
		if err := json.Unmarshal([]byte(item.payload), &p); err != nil {
			return err
		}
		upd := parseTimeUTC(p.UpdatedAt)
		if upd.IsZero() {
			upd = time.Now().UTC()
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO public.user_settings (
				user_id, daily_new_hanzi_limit, daily_new_vocab_limit, daily_review_limit,
				enforce_hanzi_first_gate, hanzi_unlock_min_stability, desired_retention,
				fsrs_weights, enabled_hanzi_facets, enabled_vocab_facets,
				show_traditional, show_zhuyin, updated_at
			) VALUES (
				$1::uuid, $2, $3, $4, $5, $6, $7::numeric, $8,
				$9::card_facet[], $10::card_facet[], $11, $12, $13
			)
			ON CONFLICT (user_id) DO UPDATE SET
				daily_new_hanzi_limit      = EXCLUDED.daily_new_hanzi_limit,
				daily_new_vocab_limit      = EXCLUDED.daily_new_vocab_limit,
				daily_review_limit         = EXCLUDED.daily_review_limit,
				enforce_hanzi_first_gate   = EXCLUDED.enforce_hanzi_first_gate,
				hanzi_unlock_min_stability = EXCLUDED.hanzi_unlock_min_stability,
				desired_retention          = EXCLUDED.desired_retention,
				fsrs_weights               = EXCLUDED.fsrs_weights,
				enabled_hanzi_facets       = EXCLUDED.enabled_hanzi_facets,
				enabled_vocab_facets       = EXCLUDED.enabled_vocab_facets,
				show_traditional           = EXCLUDED.show_traditional,
				show_zhuyin                = EXCLUDED.show_zhuyin,
				updated_at                 = EXCLUDED.updated_at
			WHERE public.user_settings.updated_at <= EXCLUDED.updated_at
		`, p.UserID, p.DailyNewHanziLimit, p.DailyNewVocabLimit, p.DailyReviewLimit,
			p.EnforceHanziFirstGate, p.HanziUnlockMinStab, fmt.Sprintf("%.3f", p.DesiredRetention),
			p.FSRSWeights, nonNilStrs(p.EnabledHanziFacets), nonNilStrs(p.EnabledVocabFacets),
			p.ShowTraditional, p.ShowZhuyin, upd)
		return err

	case "card:upsert":
		var p struct {
			ID            string  `json:"id"`
			UserID        string  `json:"user_id"`
			SubjectType   string  `json:"subject_type"`
			HanziLiteral  string  `json:"hanzi_literal"`
			VocabID       string  `json:"vocab_id"`
			SentenceID    string  `json:"sentence_id"`
			Facet         string  `json:"facet"`
			State         string  `json:"state"`
			DueAt         string  `json:"due_at"`
			Stability     float64 `json:"stability"`
			Difficulty    float64 `json:"difficulty"`
			ElapsedDays   int32   `json:"elapsed_days"`
			ScheduledDays int32   `json:"scheduled_days"`
			Reps          int32   `json:"reps"`
			Lapses        int32   `json:"lapses"`
			LearningStep  int16   `json:"learning_step"`
			LastReviewAt  string  `json:"last_review_at"`
			IsSuspended   bool    `json:"is_suspended"`
			IsBuried      bool    `json:"is_buried"`
			CreatedAt     string  `json:"created_at"`
			UpdatedAt     string  `json:"updated_at"`
		}
		if err := json.Unmarshal([]byte(item.payload), &p); err != nil {
			return err
		}
		due := parseTimeUTC(p.DueAt)
		cat := parseTimeUTC(p.CreatedAt)
		upd := parseTimeUTC(p.UpdatedAt)
		var lastRev *time.Time
		if t := parseTimeUTC(p.LastReviewAt); !t.IsZero() {
			lastRev = &t
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO public.cards (
				id, user_id, subject_type, hanzi_literal, vocab_id, sentence_id,
				facet, state, due_at, stability, difficulty,
				elapsed_days, scheduled_days, reps, lapses, learning_step,
				last_review_at, is_suspended, is_buried, created_at, updated_at
			) VALUES (
				$1::uuid, $2::uuid, $3::card_subject_type, NULLIF($4, ''), NULLIF($5, '')::uuid, NULLIF($6, '')::uuid,
				$7::card_facet, $8::fsrs_state, $9, $10, $11,
				$12, $13, $14, $15, $16,
				$17, $18, $19, $20, $21
			)
			ON CONFLICT (id) DO UPDATE SET
				state          = EXCLUDED.state,
				due_at         = EXCLUDED.due_at,
				stability      = EXCLUDED.stability,
				difficulty     = EXCLUDED.difficulty,
				elapsed_days   = EXCLUDED.elapsed_days,
				scheduled_days = EXCLUDED.scheduled_days,
				reps           = EXCLUDED.reps,
				lapses         = EXCLUDED.lapses,
				learning_step  = EXCLUDED.learning_step,
				last_review_at = EXCLUDED.last_review_at,
				is_suspended   = EXCLUDED.is_suspended,
				is_buried      = EXCLUDED.is_buried,
				updated_at     = EXCLUDED.updated_at
			WHERE public.cards.updated_at <= EXCLUDED.updated_at
		`, p.ID, p.UserID, p.SubjectType, p.HanziLiteral, p.VocabID, p.SentenceID,
			p.Facet, p.State, due, p.Stability, p.Difficulty,
			p.ElapsedDays, p.ScheduledDays, p.Reps, p.Lapses, p.LearningStep,
			lastRev, p.IsSuspended, p.IsBuried, cat, upd)
		if err != nil {
			// Handle unique natural-key race gracefully
			if errors.Is(err, context.Canceled) {
				return err
			}
			var existingID string
			lookupErr := pool.QueryRow(ctx, `
				SELECT id::text FROM public.cards
				WHERE user_id = $1::uuid AND subject_type = $2::card_subject_type
				  AND hanzi_literal IS NOT DISTINCT FROM NULLIF($3, '')
				  AND vocab_id IS NOT DISTINCT FROM NULLIF($4, '')::uuid
				  AND facet = $5::card_facet
				  AND sentence_id IS NOT DISTINCT FROM NULLIF($6, '')::uuid
				LIMIT 1
			`, p.UserID, p.SubjectType, p.HanziLiteral, p.VocabID, p.Facet, p.SentenceID).Scan(&existingID)
			if lookupErr == nil && existingID != "" {
				return nil
			}
			return err
		}
		return nil

	case "card:delete":
		var p struct {
			ID     string `json:"id"`
			UserID string `json:"user_id"`
		}
		if err := json.Unmarshal([]byte(item.payload), &p); err != nil {
			return err
		}
		_, err := pool.Exec(ctx, `DELETE FROM public.cards WHERE id = $1::uuid AND user_id = $2::uuid`, p.ID, p.UserID)
		return err

	case "review_log:insert":
		var p struct {
			ID               string  `json:"id"`
			CardID           string  `json:"card_id"`
			UserID           string  `json:"user_id"`
			Rating           int16   `json:"rating"`
			StateBefore      string  `json:"state_before"`
			StabilityBefore  float64 `json:"stability_before"`
			DifficultyBefore float64 `json:"difficulty_before"`
			ElapsedDays      int32   `json:"elapsed_days"`
			ScheduledDays    int32   `json:"scheduled_days"`
			ReviewDurationMs int32   `json:"review_duration_ms"`
			ReviewedAt       string  `json:"reviewed_at"`
		}
		if err := json.Unmarshal([]byte(item.payload), &p); err != nil {
			return err
		}
		revAt := parseTimeUTC(p.ReviewedAt)
		_, err := pool.Exec(ctx, `
			INSERT INTO public.review_logs (
				id, card_id, user_id, rating, state_before,
				stability_before, difficulty_before, elapsed_days, scheduled_days,
				review_duration_ms, reviewed_at
			) VALUES (
				$1::uuid, $2::uuid, $3::uuid, $4, $5::fsrs_state,
				$6, $7, $8, $9, $10, $11
			)
			ON CONFLICT (id) DO NOTHING
		`, p.ID, p.CardID, p.UserID, p.Rating, p.StateBefore,
			p.StabilityBefore, p.DifficultyBefore, p.ElapsedDays, p.ScheduledDays,
			p.ReviewDurationMs, revAt)
		return err

	case "confusable:upsert":
		var p struct {
			UserID string `json:"user_id"`
			HanziA string `json:"hanzi_a"`
			HanziB string `json:"hanzi_b"`
			Kind   string `json:"kind"`
			NotePT string `json:"note_pt"`
		}
		if err := json.Unmarshal([]byte(item.payload), &p); err != nil {
			return err
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO public.hanzi_confusables (user_id, hanzi_a, hanzi_b, kind, note_pt)
			VALUES (NULLIF($1, '')::uuid, $2, $3, $4, $5)
			ON CONFLICT (user_id, hanzi_a, hanzi_b) DO UPDATE SET note_pt = EXCLUDED.note_pt
		`, p.UserID, p.HanziA, p.HanziB, p.Kind, p.NotePT)
		return err

	default:
		return nil
	}
}
