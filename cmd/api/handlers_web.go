package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/rubuska/mandarim-lab/internal/coverage"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/gametranslator"
	"github.com/rubuska/mandarim-lab/internal/srs"
	"github.com/rubuska/mandarim-lab/web/templates"
)

func renderTempl(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		http.Error(w, "erro ao renderizar página", http.StatusInternalServerError)
	}
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	stats, err := s.store.GetDashboardStats(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	known, _ := s.getUserKnown(r.Context(), userID)
	cov := coverage.Default().Evaluate(known, s.engine)
	renderTempl(w, r, http.StatusOK, templates.DashboardPage(stats, cov))
}

func (s *Server) handleUnlockHSK(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	lvl64, err := strconv.ParseInt(r.FormValue("level"), 10, 16)
	if err != nil || lvl64 < 1 || lvl64 > 7 {
		http.Error(w, "nível HSK inválido", http.StatusBadRequest)
		return
	}
	target := strings.TrimSpace(r.FormValue("target"))
	if target != "hanzi" && target != "vocab" {
		target = "hanzi"
	}
	batch, err := strconv.Atoi(r.FormValue("batch"))
	if err != nil || batch <= 0 || batch > 100 {
		batch = 10
	}

	userID := userIDFromContext(r.Context())
	hCnt, vCnt, err := s.store.UnlockHSKBatch(r.Context(), userID, int16(lvl64), target, batch)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.invalidateUserCaches(userID)
	s.triggerSync()

	stats, err := s.store.GetDashboardStats(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	lvlLabel := fmt.Sprintf("HSK %d", lvl64)
	if lvl64 == 7 {
		lvlLabel = "HSK 7-9"
	}
	flash := fmt.Sprintf("%s: %d novos cards de Hanzi e %d cards de Palavras adicionados!", lvlLabel, hCnt, vCnt)
	if hCnt == 0 && vCnt == 0 {
		flash = fmt.Sprintf("Todos os itens de %s desse lote já estão no seu SRS.", lvlLabel)
	}
	known, _ := s.getUserKnown(r.Context(), userID)
	cov := coverage.Default().Evaluate(known, s.engine)
	renderTempl(w, r, http.StatusOK, templates.DashboardContent(stats, cov, flash))
}

func (s *Server) handleStudyPage(w http.ResponseWriter, r *http.Request) {
	mode := normalizeStudyMode(r.URL.Query().Get("mode"))
	userID := userIDFromContext(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	preview := r.Header.Get("HX-Request") == "true"
	previous := ""
	if preview {
		previous = r.URL.Query().Get("previous")
		if previous != "" {
			if _, err := uuid.Parse(previous); err != nil {
				http.Error(w, "card anterior inválido", http.StatusBadRequest)
				return
			}
		}
	}

	stats, err := s.store.GetDashboardStats(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	card, err := s.store.GetNextStudyCard(r.Context(), userID, mode, s.engine, previous)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.normalizeStudyCardSentences(card)
	if card != nil {
		target := ""
		if card.Vocab != nil && card.Vocab.Simplified != "" {
			target = card.Vocab.Simplified
		} else if card.Hanzi != nil {
			target = card.Hanzi.Literal
		}
		card.Examples = s.mergeUserWordExamples(r.Context(), userID, target, card.Examples)
	}
	if preview {
		renderTempl(w, r, http.StatusOK, templates.StudyStage(card, stats, mode, ""))
		return
	}

	renderTempl(w, r, http.StatusOK, templates.StudyPage(card, stats, mode))
}

func (s *Server) handleSubmitReview(w http.ResponseWriter, r *http.Request) {
	cardID := strings.TrimSpace(r.PathValue("id"))
	if cardID == "" {
		http.Error(w, "card id obrigatório", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	ratingVal, err := strconv.Atoi(r.FormValue("rating"))
	if err != nil || ratingVal < 1 || ratingVal > 4 {
		http.Error(w, "rating inválido", http.StatusBadRequest)
		return
	}
	durVal, _ := strconv.Atoi(r.FormValue("duration_ms"))
	if durVal < 0 {
		durVal = 0
	}
	mode := normalizeStudyMode(r.FormValue("mode"))
	userID := userIDFromContext(r.Context())

	var attempts []domain.ReviewAttempt
	if id := r.FormValue("review_id"); id != "" {
		reviewID, idErr := uuid.Parse(id)
		version, versionErr := time.Parse(time.RFC3339Nano, r.FormValue("card_version"))
		if idErr != nil || versionErr != nil {
			http.Error(w, "revisão provisória inválida", http.StatusBadRequest)
			return
		}
		attempts = append(attempts, domain.ReviewAttempt{ID: reviewID.String(), Version: version})
	}
	updated, err := s.store.SubmitCardReview(r.Context(), userID, cardID, srs.Rating(ratingVal), int32(durVal), attempts...)
	if err != nil {
		if errors.Is(err, domain.ErrReviewConflict) || (len(attempts) != 0 && errors.Is(err, domain.ErrNotFound)) {
			http.Error(w, "Este card foi alterado em outra sessão. Atualize a fila.", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if updated.HanziLiteral != "" {
		s.invalidateUserCaches(userID, updated.HanziLiteral)
	} else {
		s.invalidateUserCaches(userID)
	}
	s.triggerSync()
	if len(attempts) != 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	stats, err := s.store.GetDashboardStats(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	nextCard, err := s.store.GetNextStudyCard(r.Context(), userID, mode, s.engine)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.normalizeStudyCardSentences(nextCard)

	renderTempl(w, r, http.StatusOK, templates.StudyStage(nextCard, stats, mode, ""))
}

func (s *Server) handleHanziDrawer(w http.ResponseWriter, r *http.Request) {
	lit := strings.TrimSpace(r.PathValue("char"))
	if utf8.RuneCountInString(lit) != 1 {
		http.Error(w, "caractere inválido", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	detail, err := s.store.GetHanziDetail(r.Context(), userID, lit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	renderTempl(w, r, http.StatusOK, templates.HanziDrawer(detail))
}

func (s *Server) handleCollection(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	if filter == "" {
		filter = "all"
	}
	sortBy := strings.TrimSpace(r.URL.Query().Get("sort"))
	if sortBy == "" {
		sortBy = "default"
	}

	items, err := s.store.ListUserCards(r.Context(), userID, q, filter, 150)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if sortBy == "freq" || sortBy == "leech_freq" {
		idx := coverage.Default()
		rankOf := func(subj domain.CardSubjectType, text string) int {
			if subj == domain.CardSubjectHanzi {
				if info, ok := idx.HanziInfo(text); ok {
					return info.Rank
				}
			} else {
				if info, ok := idx.WordInfo(text); ok {
					return info.Rank
				}
				if utf8.RuneCountInString(text) == 1 {
					if info, ok := idx.HanziInfo(text); ok {
						return info.Rank
					}
				}
			}
			return 999999
		}
		sort.SliceStable(items, func(i, j int) bool {
			if sortBy == "leech_freq" && items[i].Lapses != items[j].Lapses {
				return items[i].Lapses > items[j].Lapses
			}
			ri := rankOf(items[i].SubjectType, items[i].DisplayText)
			rj := rankOf(items[j].SubjectType, items[j].DisplayText)
			if ri != rj {
				return ri < rj
			}
			return items[i].DisplayText < items[j].DisplayText
		})
	}

	if r.Header.Get("HX-Request") == "true" {
		renderTempl(w, r, http.StatusOK, templates.CollectionTable(items))
		return
	}
	renderTempl(w, r, http.StatusOK, templates.CollectionPage(items, q, filter, sortBy))
}

func (s *Server) handleDeleteCard(w http.ResponseWriter, r *http.Request) {
	cardID := strings.TrimSpace(r.PathValue("id"))
	if cardID == "" {
		http.Error(w, "card id obrigatório", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	lit, err := s.store.DeleteCard(r.Context(), userID, cardID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if lit != "" {
		s.invalidateUserCaches(userID, lit)
	} else {
		s.invalidateUserCaches(userID)
	}
	s.triggerSync()
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	cfg, err := s.store.GetUserSettings(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	setupHash := buildPublicPWASetupHash(s.supabaseURL, os.Getenv("SUPABASE_ANON_KEY"), s.audioBucket)
	renderTempl(w, r, http.StatusOK, templates.SettingsPage(cfg, setupHash))
}

func (s *Server) handleSettingsPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	cur, err := s.store.GetUserSettings(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if v, err := strconv.Atoi(r.FormValue("daily_new_hanzi_limit")); err == nil {
		cur.DailyNewHanziLimit = int16(v)
	}
	if v, err := strconv.Atoi(r.FormValue("daily_new_vocab_limit")); err == nil {
		cur.DailyNewVocabLimit = int16(v)
	}
	if v, err := strconv.Atoi(r.FormValue("daily_review_limit")); err == nil {
		cur.DailyReviewLimit = int16(v)
	}
	if v, err := strconv.ParseFloat(r.FormValue("desired_retention"), 64); err == nil {
		cur.DesiredRetention = v
	}
	if v, err := strconv.ParseFloat(r.FormValue("hanzi_unlock_min_stability"), 64); err == nil {
		cur.HanziUnlockMinStab = v
	}
	cur.EnforceHanziFirstGate = r.FormValue("enforce_hanzi_first_gate") == "true"
	cur.ShowTraditional = r.FormValue("show_traditional") == "true"
	cur.ShowZhuyin = r.FormValue("show_zhuyin") == "true"
	if len(cur.EnabledVocabFacets) == 0 {
		cur.EnabledVocabFacets = []domain.CardFacet{domain.FacetMeaning, domain.FacetAudio}
	}

	if err := s.store.UpdateUserSettings(r.Context(), userID, cur); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.invalidateUserCaches(userID)
	s.triggerSync()

	updated, err := s.store.GetUserSettings(r.Context(), userID)
	if err != nil {
		updated = cur
	}
	renderTempl(w, r, http.StatusOK, templates.SettingsForm(updated, "Configurações FSRS salvas!"))
}

func normalizeStudyMode(raw string) string {
	switch strings.TrimSpace(raw) {
	case "hanzi", "vocab", "audio":
		return strings.TrimSpace(raw)
	default:
		return "all"
	}
}

func (s *Server) handleAddConfusable(w http.ResponseWriter, r *http.Request) {
	cardID := strings.TrimSpace(r.PathValue("id"))
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	hanziA := strings.TrimSpace(r.FormValue("hanzi_a"))
	hanziB := strings.TrimSpace(r.FormValue("hanzi_b"))
	notePT := strings.TrimSpace(r.FormValue("note_pt"))

	if err := s.store.AddUserConfusable(r.Context(), userID, hanziA, hanziB, notePT); err != nil {
		list, _ := s.store.GetConfusablesForHanzi(r.Context(), userID, hanziA)
		renderTempl(w, r, http.StatusOK, templates.StudyConfusablesBox(cardID, hanziA, list, "Atenção: "+err.Error()))
		return
	}

	if confMap, err := s.store.LoadConfusablesMap(r.Context(), userID); err == nil && len(confMap) > 0 {
		s.engine.SetConfusables(confMap)
	}
	s.triggerSync()
	list, _ := s.store.GetConfusablesForHanzi(r.Context(), userID, hanziA)
	flash := fmt.Sprintf("Alerta salvo: %s ↔ %s", hanziA, hanziB)
	renderTempl(w, r, http.StatusOK, templates.StudyConfusablesBox(cardID, hanziA, list, flash))
}

func (s *Server) handleRadicalsPage(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	strokeFilter := 0
	if v, err := strconv.Atoi(r.URL.Query().Get("strokes")); err == nil && v >= 1 && v <= 17 {
		strokeFilter = v
	}

	radicals, err := s.store.ListRadicals(r.Context(), userID, q, strokeFilter)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		renderTempl(w, r, http.StatusOK, templates.RadicalsGrid(radicals))
		return
	}
	renderTempl(w, r, http.StatusOK, templates.RadicalsPage(radicals, q, strokeFilter))
}

func (s *Server) handleRadicalDetail(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	rad := strings.TrimSpace(r.URL.Query().Get("r"))
	if rad == "" {
		http.Error(w, "radical obrigatório", http.StatusBadRequest)
		return
	}

	detail, err := s.store.GetRadicalDetail(r.Context(), userID, rad)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	renderTempl(w, r, http.StatusOK, templates.RadicalDetailPanel(detail, ""))
}

func (s *Server) handleUnlockRadical(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	rad := strings.TrimSpace(r.FormValue("radical"))
	batch, err := strconv.Atoi(r.FormValue("batch"))
	if err != nil || batch <= 0 || batch > 50 {
		batch = 10
	}

	created, err := s.store.UnlockRadicalHanzi(r.Context(), userID, rad, batch)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.invalidateUserCaches(userID)
	s.triggerSync()

	detail, err := s.store.GetRadicalDetail(r.Context(), userID, rad)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	flash := fmt.Sprintf("%d novos Hanzi com o radical %s adicionados à sua fila de estudo!", created, rad)
	if created == 0 {
		flash = fmt.Sprintf("Todos os Hanzi catalogados do radical %s já estão no seu SRS.", rad)
	}
	renderTempl(w, r, http.StatusOK, templates.RadicalDetailPanel(detail, flash))
}

func buildPublicPWASetupHash(supabaseURL, anonKey, bucket string) string {
	if strings.TrimSpace(supabaseURL) == "" || strings.TrimSpace(anonKey) == "" {
		return ""
	}
	if bucket == "" {
		bucket = "mandarim-audio"
	}
	raw, err := json.Marshal(map[string]string{
		"supabaseUrl":     strings.TrimRight(supabaseURL, "/"),
		"supabaseAnonKey": anonKey,
		"audioBucket":     bucket,
	})
	if err != nil {
		return ""
	}
	return "#setup=" + base64.RawURLEncoding.EncodeToString(raw)
}

func (s *Server) handleSyncBadge(w http.ResponseWriter, r *http.Request) {
	renderTempl(w, r, http.StatusOK, templates.SyncBadge(s.currentSyncStatus(r.Context()), s.currentSidecarBadge(r.Context())))
}

func (s *Server) handleSyncNowWeb(w http.ResponseWriter, r *http.Request) {
	if s.syncCtrl != nil {
		if err := s.syncCtrl.SyncNow(r.Context()); err != nil {
			log.Printf("[web] sync now warning: %v", err)
		}
	}
	renderTempl(w, r, http.StatusOK, templates.SyncBadge(s.currentSyncStatus(r.Context()), s.currentSidecarBadge(r.Context())))
}

func hudStorePaths() (string, string) {
	cfgPath := strings.TrimSpace(os.Getenv("MLAB_HUD_CONFIG_PATH"))
	if cfgPath == "" {
		cfgPath = "data/local/game_hud_config.json"
	}
	profPath := strings.TrimSpace(os.Getenv("MLAB_PROFILES_PATH"))
	if profPath == "" {
		profPath = "data/local/game_profiles.json"
	}
	return cfgPath, profPath
}

func (s *Server) handleGameHUDGet(w http.ResponseWriter, r *http.Request) {
	cfgPath, profPath := hudStorePaths()
	cfgStore, err := gametranslator.OpenConfigStore(cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	profStore, err := gametranslator.OpenProfileStore(profPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	renderTempl(w, r, http.StatusOK, templates.GameHUDPage(cfgStore.Get(), gametranslator.OrderedActionSpecs(), profStore.List()))
}

func (s *Server) handleGameHUDPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	cfgPath, profPath := hudStorePaths()
	cfgStore, err := gametranslator.OpenConfigStore(cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	profStore, err := gametranslator.OpenProfileStore(profPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	cur := cfgStore.Get()
	if defP := strings.TrimSpace(r.FormValue("default_profile")); defP != "" {
		cur.DefaultProfile = defP
	}
	if v, err := strconv.Atoi(r.FormValue("blur_px")); err == nil {
		cur.BlurPx = v
	}
	if v, err := strconv.ParseFloat(r.FormValue("bg_opacity"), 64); err == nil {
		cur.BgOpacity = v
	}
	if v, err := strconv.ParseFloat(r.FormValue("cover_opacity"), 64); err == nil {
		cur.CoverOpacity = v
	}
	if v, err := strconv.Atoi(r.FormValue("font_size_zh")); err == nil {
		cur.FontSizeZH = v
	}
	if v, err := strconv.Atoi(r.FormValue("font_size_tr")); err == nil {
		cur.FontSizeTR = v
	}
	cur.ClickThroughDefault = r.FormValue("click_through_default") == "on"
	cur.ShowToolbar = r.FormValue("show_toolbar") == "on"
	cur.EnableEvdevHotkeys = r.FormValue("enable_evdev_hotkeys") == "on"
	cur.WatchClipboard = r.FormValue("watch_clipboard") == "on"
	cur.SaveCaptureThumb = r.FormValue("save_capture_thumb") == "on"

	if cur.Hotkeys == nil {
		cur.Hotkeys = gametranslator.DefaultHotkeys()
	}
	var badKeys []string
	for _, sp := range gametranslator.OrderedActionSpecs() {
		raw := strings.TrimSpace(r.FormValue("hk_" + sp.Action))
		if raw == "" {
			cur.Hotkeys[sp.Action] = ""
			continue
		}
		kc, kerr := gametranslator.ParseKeyCombo(raw)
		if kerr != nil {
			badKeys = append(badKeys, fmt.Sprintf("%s (%s)", sp.LabelPT, kerr.Error()))
			continue
		}
		cur.Hotkeys[sp.Action] = kc.String()
	}

	saved, err := cfgStore.Save(cur)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	flash := "Configurações e atalhos do Game HUD salvos! (Próximo jogo ou /control lê automaticamente.)"
	if len(badKeys) > 0 {
		flash = "Salvo com aviso — atalhos ignorados por sintaxe inválida: " + strings.Join(badKeys, "; ")
	}
	renderTempl(w, r, http.StatusOK, templates.GameHUDPanel(saved, gametranslator.OrderedActionSpecs(), profStore.List(), flash))
}

func (s *Server) handleGameHUDProfilePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	cfgPath, profPath := hudStorePaths()
	cfgStore, err := gametranslator.OpenConfigStore(cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	profStore, err := gametranslator.OpenProfileStore(profPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	gameID := strings.TrimSpace(r.FormValue("game_id"))
	if gameID == "" {
		http.Error(w, "nome do perfil obrigatório", http.StatusBadRequest)
		return
	}
	p := profStore.Get(gameID)
	p.GameID = gameID
	p.OverlayMode = r.FormValue("overlay_mode")
	p.XRayMode = r.FormValue("xray_mode")
	if dir := strings.Split(strings.TrimSpace(r.FormValue("direction")), ":"); len(dir) == 2 {
		p.FromLang = dir[0]
		p.ToLang = dir[1]
		if dir[1] == "pt" || dir[0] == "pt" || dir[1] == "zh" {
			p.ModelProfile = "nllb-600m"
		} else {
			p.ModelProfile = "opus-mt-zh-en"
		}
	}
	if regRaw := strings.TrimSpace(r.FormValue("region")); regRaw != "" {
		if reg, rerr := gametranslator.ParseRegion(regRaw); rerr == nil {
			p.Region = reg
		}
	}
	p.AutoCapture = r.FormValue("auto_capture") == "on"
	p.NoOverlay = r.FormValue("no_overlay") == "on"
	evdevVal := r.FormValue("enable_evdev") == "on"
	p.EnableEvdev = &evdevVal

	savedProf, err := profStore.Save(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	cfg := cfgStore.Get()
	if r.FormValue("set_as_default") == "on" {
		cfg.DefaultProfile = savedProf.GameID
		cfg, err = cfgStore.Save(cfg)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	flash := fmt.Sprintf("Perfil %q salvo! Use: mandarim-hud -p %s --standalone", savedProf.GameID, savedProf.GameID)
	renderTempl(w, r, http.StatusOK, templates.GameHUDPanel(cfg, gametranslator.OrderedActionSpecs(), profStore.List(), flash))
}

func (s *Server) handleGameHUDDefaultProfilePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	cfgPath, profPath := hudStorePaths()
	cfgStore, err := gametranslator.OpenConfigStore(cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	profStore, err := gametranslator.OpenProfileStore(profPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	gameID := strings.TrimSpace(r.FormValue("game_id"))
	if gameID == "" {
		gameID = "default"
	}
	cfg := cfgStore.Get()
	cfg.DefaultProfile = gameID
	saved, err := cfgStore.Save(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	flash := fmt.Sprintf("Perfil padrão alterado para %q.", saved.DefaultProfile)
	renderTempl(w, r, http.StatusOK, templates.GameHUDPanel(saved, gametranslator.OrderedActionSpecs(), profStore.List(), flash))
}

func (s *Server) handleGameHUDProfileDeletePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	cfgPath, profPath := hudStorePaths()
	cfgStore, err := gametranslator.OpenConfigStore(cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	profStore, err := gametranslator.OpenProfileStore(profPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	gameID := strings.TrimSpace(r.FormValue("game_id"))
	if err := profStore.Delete(gameID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := cfgStore.Get()
	if cfg.DefaultProfile == gameID {
		cfg.DefaultProfile = "default"
		cfg, _ = cfgStore.Save(cfg)
	}
	flash := fmt.Sprintf("Perfil %q removido.", gameID)
	renderTempl(w, r, http.StatusOK, templates.GameHUDPanel(cfg, gametranslator.OrderedActionSpecs(), profStore.List(), flash))
}

func (s *Server) handleGameHUDPresetPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	presetName := strings.TrimSpace(r.FormValue("preset"))
	preset, ok := gametranslator.PresetProfile(presetName)
	if !ok {
		http.Error(w, "preset desconhecido", http.StatusBadRequest)
		return
	}
	cfgPath, profPath := hudStorePaths()
	cfgStore, err := gametranslator.OpenConfigStore(cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	profStore, err := gametranslator.OpenProfileStore(profPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	savedProf, err := profStore.Save(preset)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	cfg := cfgStore.Get()
	cfg.DefaultProfile = savedProf.GameID
	cfg, err = cfgStore.Save(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	flash := fmt.Sprintf("Preset %q salvo e definido como padrão! Execute: ./bin/mandarim-hud -p %s --standalone", savedProf.GameID, savedProf.GameID)
	renderTempl(w, r, http.StatusOK, templates.GameHUDPanel(cfg, gametranslator.OrderedActionSpecs(), profStore.List(), flash))
}
