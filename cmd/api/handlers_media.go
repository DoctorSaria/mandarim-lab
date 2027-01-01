package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/internal/media"
	"github.com/rubuska/mandarim-lab/web/templates"
)

// SetMedia attaches the MediaStore for synced translated songs/videos.
func (s *Server) SetMedia(store MediaStore) {
	s.mediaStore = store
}

func (s *Server) handleMediaLibraryPage(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	var tracks []media.Track
	if s.mediaStore != nil {
		if list, err := s.mediaStore.ListMediaTracks(r.Context(), userID); err == nil {
			for _, t := range list {
				if q == "" ||
					strings.Contains(strings.ToLower(t.Title), q) ||
					strings.Contains(strings.ToLower(t.Artist), q) ||
					strings.Contains(strings.ToLower(t.URL), q) {
					tracks = append(tracks, t)
				}
			}
		}
	}
	renderTempl(w, r, http.StatusOK, templates.MediaLibraryPage(tracks, q, s.hasGeminiTutorKey(r.Context(), userID)))
}

func (s *Server) handleMediaTracksListAPI(w http.ResponseWriter, r *http.Request) {
	if s.mediaStore == nil {
		writeJSON(w, http.StatusOK, map[string]any{"tracks": []media.Track{}})
		return
	}
	userID := userIDFromContext(r.Context())
	tracks, err := s.mediaStore.ListMediaTracks(r.Context(), userID)
	if err != nil {
		writeError(w, err)
		return
	}
	if tracks == nil {
		tracks = []media.Track{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tracks": tracks})
}

func (s *Server) handleMediaTrackLookupAPI(w http.ResponseWriter, r *http.Request) {
	if s.mediaStore == nil {
		writeJSON(w, http.StatusOK, map[string]any{"found": false, "match_type": "none"})
		return
	}
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	channel := strings.TrimSpace(r.URL.Query().Get("channel"))
	duration, _ := strconv.ParseFloat(strings.TrimSpace(r.URL.Query().Get("duration")), 64)
	if key == "" && rawURL != "" {
		_, _, normKey, _, ok := media.NormalizeMediaURL(rawURL)
		if ok {
			key = normKey
		}
	}
	if key == "" && title == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "informe ?url=, ?key= ou ?title="})
		return
	}
	ident := media.ParseSongIdentity(title, channel)
	userID := userIDFromContext(r.Context())
	if key != "" {
		track, found, err := s.mediaStore.GetMediaTrack(r.Context(), userID, key)
		if err != nil {
			writeError(w, err)
			return
		}
		if found {
			writeJSON(w, http.StatusOK, map[string]any{
				"found":      true,
				"match_type": "exact",
				"track":      track,
				"identity":   ident,
			})
			return
		}
	}

	if title != "" {
		if allTracks, err := s.mediaStore.ListMediaTracks(r.Context(), userID); err == nil {
			if matched, matchType, sameVer, note := media.MatchSavedTrack(allTracks, title, channel, duration); matched != nil {
				writeJSON(w, http.StatusOK, map[string]any{
					"found":         false,
					"match_type":    matchType,
					"same_version":  sameVer,
					"match_note":    note,
					"matched_track": matched,
					"track_key":     key,
					"identity":      ident,
				})
				return
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"found":      false,
		"match_type": "none",
		"track_key":  key,
		"identity":   ident,
	})
}

func (s *Server) handleMediaTrackGetAPI(w http.ResponseWriter, r *http.Request) {
	if s.mediaStore == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "armazenamento indisponível"})
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "key obrigatória"})
		return
	}
	userID := userIDFromContext(r.Context())
	track, found, err := s.mediaStore.GetMediaTrack(r.Context(), userID, key)
	if err != nil {
		writeError(w, err)
		return
	}
	if !found {
		writeJSON(w, http.StatusOK, map[string]any{"found": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"found": true, "track": track})
}

func (s *Server) handleMediaTrackSaveAPI(w http.ResponseWriter, r *http.Request) {
	if s.mediaStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "armazenamento de mídia indisponível"})
		return
	}
	var track media.Track
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512*1024)).Decode(&track); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userID := userIDFromContext(r.Context())
	saved, err := s.mediaStore.SaveMediaTrack(r.Context(), userID, track)
	if err != nil {
		writeError(w, err)
		return
	}
	s.triggerSync()
	writeJSON(w, http.StatusOK, map[string]any{"track": saved})
}

func (s *Server) handleMediaTrackDeleteAPI(w http.ResponseWriter, r *http.Request) {
	if s.mediaStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "armazenamento de mídia indisponível"})
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "key obrigatória"})
		return
	}
	userID := userIDFromContext(r.Context())
	if err := s.mediaStore.DeleteMediaTrack(r.Context(), userID, key); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "faixa não encontrada"})
			return
		}
		writeError(w, err)
		return
	}
	s.triggerSync()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": key})
}

type mediaSearchReq struct {
	Query       string  `json:"query"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist"`
	DurationSec float64 `json:"duration_sec"`
}

func (s *Server) handleMediaSearchLyricsAPI(w http.ResponseWriter, r *http.Request) {
	var req mediaSearchReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	sCtx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	cands, usedQ, err := media.SearchLyrics(sCtx, nil, req.Query, req.Title, req.Artist, req.DurationSec)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":      err.Error(),
			"query_used": usedQ,
			"candidates": []media.LyricsCandidate{},
		})
		return
	}
	if cands == nil {
		cands = []media.LyricsCandidate{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"query_used": usedQ,
		"candidates": cands,
	})
}

type mediaTranslateReq struct {
	URL           string      `json:"url"`
	Title         string      `json:"title"`
	Artist        string      `json:"artist"`
	RawLyrics     string      `json:"raw_lyrics"`
	DurationSec   float64     `json:"duration_sec"`
	Cues          []media.Cue `json:"cues"`
	Mode          string      `json:"mode"` // "auto" | "translate_cues" | "watch_youtube" | "align_youtube"
	HasTimestamps bool        `json:"has_timestamps"`
}

func (s *Server) handleMediaTranslateLyricsAPI(w http.ResponseWriter, r *http.Request) {
	// Extend write deadline so multimodal YouTube analysis and full-song translations never hit the 30s default.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(150 * time.Second))
	var req mediaTranslateReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Artist = strings.TrimSpace(req.Artist)
	req.RawLyrics = strings.TrimSpace(req.RawLyrics)
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	if req.Mode == "" {
		req.Mode = "auto"
	}

	plat, _, _, canonURL, isValidURL := media.NormalizeMediaURL(req.URL)
	isYouTube := isValidURL && plat == "youtube"

	// Build seed cues and strip noise/instrumental/credit lines up front.
	seedCues := req.Cues
	hasRealTimestamps := req.HasTimestamps
	if len(seedCues) == 0 && req.RawLyrics != "" {
		// Detect whether raw lyrics actually carry LRC/SRT timestamps.
		if strings.Contains(req.RawLyrics, "-->") || (strings.Contains(req.RawLyrics, "[") && strings.Contains(req.RawLyrics, ":") && strings.Contains(req.RawLyrics, "]")) {
			parsedTimed := media.ParseLRC(req.RawLyrics)
			if strings.Contains(req.RawLyrics, "-->") {
				parsedTimed = media.ParseSRT(req.RawLyrics)
			}
			if len(parsedTimed) > 0 {
				seedCues = parsedTimed
				hasRealTimestamps = true
			}
		}
		if len(seedCues) == 0 {
			seedCues = media.ParseLyricsInput(req.RawLyrics, req.DurationSec)
		}
	}
	cleanSeed := make([]media.Cue, 0, len(seedCues))
	for _, c := range seedCues {
		c.Zh = strings.TrimSpace(c.Zh)
		if !media.IsNoiseCueText(c.Zh) {
			cleanSeed = append(cleanSeed, c)
		}
	}
	seedCues = cleanSeed
	if len(seedCues) > 180 {
		seedCues = seedCues[:180]
	}

	// Decide execution flow (NEVER invent lyrics from title alone).
	useYouTubeVideo := false
	effectiveMode := req.Mode
	switch req.Mode {
	case "watch_youtube":
		if !isYouTube {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "O modo 'Assistir vídeo' está disponível apenas para URLs públicas do YouTube. Use 'Buscar .lrc' ou cole a letra.",
			})
			return
		}
		useYouTubeVideo = true
		seedCues = nil
	case "align_youtube":
		if !isYouTube {
			effectiveMode = "translate_cues"
		} else {
			useYouTubeVideo = true
		}
	case "translate_cues":
		if len(seedCues) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "Nenhuma letra real foi enviada. Use '🔎 Buscar .lrc' ou cole a letra/SRT.",
			})
			return
		}
	default: // "auto"
		if len(seedCues) > 0 && hasRealTimestamps {
			effectiveMode = "translate_cues"
		} else if len(seedCues) > 0 && isYouTube {
			effectiveMode = "align_youtube"
			useYouTubeVideo = true
		} else if len(seedCues) == 0 && isYouTube {
			effectiveMode = "watch_youtube"
			useYouTubeVideo = true
		} else if len(seedCues) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "Para evitar letras inventadas, use '🔎 Buscar .lrc na Internet' ou cole a letra/SRT.",
			})
			return
		} else {
			effectiveMode = "translate_cues"
		}
	}

	userID := userIDFromContext(r.Context())
	if s.llmClient != nil {
		if cfg, _, err := s.tutorConfigForCall(r.Context(), userID); err == nil {
			videoURI := ""
			if useYouTubeVideo {
				videoURI = canonURL
			}
			cues, source, llmErr := s.translateCuesWithGemini(r.Context(), cfg, req, effectiveMode, videoURI, seedCues)
			if llmErr == nil && len(cues) > 0 {
				writeJSON(w, http.StatusOK, map[string]any{
					"cues":   cues,
					"source": source,
					"mode":   effectiveMode,
				})
				return
			}
			if useYouTubeVideo || len(seedCues) == 0 {
				errMsg := "Gemini não retornou legendas válidas para este vídeo."
				if llmErr != nil {
					errMsg = llmErr.Error()
				}
				writeJSON(w, http.StatusBadGateway, map[string]string{"error": errMsg})
				return
			}
		} else if useYouTubeVideo || len(seedCues) == 0 {
			writeJSON(w, http.StatusPreconditionRequired, map[string]string{
				"error": "Configure sua chave Gemini em Chat → Tutor AI → Opções para analisar o vídeo ou traduzir letras.",
			})
			return
		}
	}

	// Offline/local fallback when seedCues exist (skips non-Mandarin lines completely).
	if len(seedCues) > 0 {
		out := make([]media.Cue, len(seedCues))
		copy(out, seedCues)
		for i := range out {
			if !media.HasHanzi(out[i].Zh) {
				out[i].Pinyin = ""
				out[i].Pt = ""
				continue
			}
			if out[i].Pinyin == "" && s.engine != nil {
				if toks := s.engine.Segment(out[i].Zh, nil); len(toks) > 0 {
					var pys []string
					for _, tok := range toks {
						if tok.Word != nil && strings.TrimSpace(tok.Word.Pinyin) != "" {
							pys = append(pys, strings.TrimSpace(tok.Word.Pinyin))
						} else {
							for _, h := range tok.Hanzi {
								if len(h.PinyinReadings) > 0 && strings.TrimSpace(h.PinyinReadings[0]) != "" {
									pys = append(pys, strings.TrimSpace(h.PinyinReadings[0]))
								}
							}
						}
					}
					out[i].Pinyin = strings.Join(pys, " ")
				}
			}
			if out[i].Pt == "" && s.translator != nil {
				tCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				res, tErr := s.translator.Translate(tCtx, out[i].Zh, "zh", "pt")
				cancel()
				if tErr == nil {
					out[i].Pt = strings.TrimSpace(res.TargetText)
				}
			}
		}
		out = media.EnforceLanguageRules(out)
		writeJSON(w, http.StatusOK, map[string]any{
			"cues":   out,
			"source": "local",
			"mode":   effectiveMode,
			"note":   "Gerado localmente (configure Gemini em /tutor para tradução poética/musical mais natural).",
		})
		return
	}

	writeJSON(w, http.StatusPreconditionRequired, map[string]string{
		"error": "Não foi possível gerar legendas. Use '🔎 Buscar .lrc' ou configure a chave Gemini em /tutor.",
	})
}

func (s *Server) translateCuesWithGemini(ctx context.Context, cfg llm.ProfileConfig, req mediaTranslateReq, mode, videoURI string, seedCues []media.Cue) ([]media.Cue, string, error) {
	sysPrompt := `Você é um especialista em legendagem e tradução de músicas e vídeos em Mandarim (Putonghua Mainland) para brasileiros (PT-BR).
Responda EXCLUSIVAMENTE com um array JSON válido (sem texto extra nem markdown fora do JSON):
[{"start":"00:56","end":"01:00","zh":"...","pinyin":"...","pt":"..."}]

REGRAS ESTRITAS DE TEMPO, IDIOMA E HIGIENE:
1. USE SEMPRE formato relógio "MM:SS" (ou "MM:SS.xx") em "start" e "end" (ex.: "00:56", "01:03", "02:15"). NUNCA converta para segundos totais e NUNCA omita os dois-pontos (não escreva 102 para 1:02).
2. NUNCA invente versos ou letras que não existam no gabarito ou no áudio/vídeo real.
3. NUNCA crie linhas para intros instrumentais, solos, pausas, efeitos sonoros, [Music] ou créditos (作词/作曲/编曲/演唱).
4. Transcreva a música INTEIRA do início ao fim, incluindo TODOS os refrões e repetições (nunca pule nem abrevie refrões).
5. Linha 100% em Mandarim: converta para Mandarim Simplificado (简体字), gere Pinyin Putonghua com tons/sandhi (ā á ǎ à) e tradução natural em PT-BR.
6. Linha MISTA (Mandarim + outro idioma, ex.: inglês): mantenha o texto em outro idioma INTACTO em "zh" (converta apenas os caracteres chineses para simplificado), gere "pinyin" SOMENTE para os caracteres chineses, e em "pt" traduza a parte em Mandarim mantendo a expressão estrangeira natural se fizer sentido.
7. Linha 100% em OUTRO idioma (sem nenhum caractere chinês, ex.: inglês): mantenha "zh" EXATAMENTE no idioma original, com "pinyin": "" e "pt": "" (NÃO traduza e NÃO invente Pinyin).`

	var userMsg string
	sourceLabel := "gemini"
	switch mode {
	case "watch_youtube":
		sourceLabel = "gemini_video"
		userMsg = fmt.Sprintf(`Assista e ouça este vídeo do YouTube (%s, título: %q, artista: %q, duração: %.0fs).
Extraia a letra/fala REAL com timestamps precisos no formato relógio "MM:SS" (campos "start" e "end"). Se houver legenda ou caligrafia chinesa embutida na tela, USE-A para acertar cada caractere com exatidão!
- Inclua TODOS os versos, refrões e repetições do início ao fim.
- Deixe fora qualquer trecho puramente instrumental, silêncio ou efeito sonoro.
- Use o idioma real de cada verso (versos em inglês/outro idioma ficam no original com pinyin="" e pt="").
- Retorne apenas o array JSON.`, videoURI, req.Title, req.Artist, req.DurationSec)
	case "align_youtube":
		sourceLabel = "gemini_video"
		var lines []string
		for _, c := range seedCues {
			lines = append(lines, c.Zh)
		}
		userMsg = fmt.Sprintf(`Assista e ouça este vídeo do YouTube (%s, duração: %.0fs) e alinhe exatamente os timestamps no formato relógio "MM:SS" (campos "start" e "end") da letra REAL abaixo.
Se houver legenda embutida na tela, use-a também para conferir o momento exato de entrada e saída de cada verso.
Inclua TODOS os versos e refrões. Aplique rigorosamente as regras de idioma (Mandarim -> simplificado + pinyin + PT-BR; só outro idioma -> original com pinyin="" e pt=""; misto -> pinyin só no mandarim).
Retorne apenas o array JSON.

LETRA REAL:
%s`, videoURI, req.DurationSec, strings.Join(lines, "\n"))
	default:
		b, _ := json.Marshal(seedCues)
		userMsg = fmt.Sprintf("Título: %s\nArtista: %s\nProcesse cada linha abaixo PRESERVANDO EXATAMENTE start_sec e end_sec (pode retornar no mesmo formato de objeto; omita linhas de crédito/ruído se escaparam).\nAplique rigorosamente as regras de idioma (Mandarim -> simplificado + pinyin + PT-BR; só outro idioma -> original com pinyin=\"\" e pt=\"\"; misto -> pinyin só no mandarim):\n%s", req.Title, req.Artist, string(b))
	}

	callCtx, cancel := context.WithTimeout(ctx, 130*time.Second)
	defer cancel()
	res, err := s.llmClient.StreamTutorChat(callCtx, cfg, llm.TutorChatRequest{
		Model:                 cfg.Model,
		SystemInstruction:     sysPrompt,
		Messages:              []llm.ChatMessage{{Role: "user", Content: userMsg}},
		ResponseMode:          "detailed",
		VideoURI:              videoURI,
		ThinkingLevelOverride: "high",
	}, nil)
	if err != nil {
		return nil, "", fmt.Errorf("erro Gemini: %w", err)
	}
	parsed, err := media.ParseGeminiCuesResponse(res.Content)
	if err != nil {
		return nil, "", fmt.Errorf("resposta Gemini inválida: %w", err)
	}
	// Preserve exact LRC/SRT timestamps when running pure translation mode with matching count.
	if mode == "translate_cues" && len(seedCues) > 0 && len(parsed) == len(seedCues) {
		for i := range parsed {
			parsed[i].StartSec = seedCues[i].StartSec
			parsed[i].EndSec = seedCues[i].EndSec
			if parsed[i].Zh == "" {
				parsed[i].Zh = seedCues[i].Zh
			}
		}
	}
	parsed = media.EnforceLanguageRules(parsed)
	return parsed, sourceLabel, nil
}
