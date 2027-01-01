package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
		writeJSON(w, http.StatusOK, map[string]any{"found": false})
		return
	}
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" && rawURL != "" {
		_, _, normKey, _, ok := media.NormalizeMediaURL(rawURL)
		if ok {
			key = normKey
		}
	}
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "informe ?url= ou ?key="})
		return
	}
	userID := userIDFromContext(r.Context())
	track, found, err := s.mediaStore.GetMediaTrack(r.Context(), userID, key)
	if err != nil {
		writeError(w, err)
		return
	}
	if !found {
		writeJSON(w, http.StatusOK, map[string]any{"found": false, "track_key": key})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"found": true, "track": track})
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

type mediaTranslateReq struct {
	URL         string      `json:"url"`
	Title       string      `json:"title"`
	Artist      string      `json:"artist"`
	RawLyrics   string      `json:"raw_lyrics"`
	DurationSec float64     `json:"duration_sec"`
	Cues        []media.Cue `json:"cues"`
}

func (s *Server) handleMediaTranslateLyricsAPI(w http.ResponseWriter, r *http.Request) {
	// Extend write deadline so full-song Gemini translations do not hit the 30s server default.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(95 * time.Second))
	var req mediaTranslateReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Artist = strings.TrimSpace(req.Artist)
	req.RawLyrics = strings.TrimSpace(req.RawLyrics)

	seedCues := req.Cues
	if len(seedCues) == 0 && req.RawLyrics != "" {
		seedCues = media.ParseLyricsInput(req.RawLyrics, req.DurationSec)
	}
	if len(seedCues) > 160 {
		seedCues = seedCues[:160]
	}
	if len(seedCues) == 0 && req.Title == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cole a letra/legenda ou informe o título do vídeo/música"})
		return
	}

	userID := userIDFromContext(r.Context())
	if s.llmClient != nil {
		if cfg, _, err := s.tutorConfigForCall(r.Context(), userID); err == nil {
			cues, source, llmErr := s.translateCuesWithGemini(r.Context(), cfg, req, seedCues)
			if llmErr == nil && len(cues) > 0 {
				writeJSON(w, http.StatusOK, map[string]any{
					"cues":   cues,
					"source": source,
				})
				return
			}
			// If user explicitly provided no lyrics and Gemini failed, surface the error clearly.
			if len(seedCues) == 0 && llmErr != nil {
				writeJSON(w, http.StatusBadGateway, map[string]string{"error": llmErr.Error()})
				return
			}
		} else if len(seedCues) == 0 {
			writeJSON(w, http.StatusPreconditionRequired, map[string]string{
				"error": "Configure sua chave Gemini em Chat → Tutor AI → Opções para gerar letras automaticamente (ou cole a letra/LRC para traduzir localmente).",
			})
			return
		}
	}

	// Offline/local fallback when seedCues exist (uses CTranslate2 if available + Pinyin from local dictionary engine).
	if len(seedCues) > 0 {
		out := make([]media.Cue, len(seedCues))
		copy(out, seedCues)
		for i := range out {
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
		writeJSON(w, http.StatusOK, map[string]any{
			"cues":   out,
			"source": "local",
			"note":   "Gerado localmente (configure Gemini em /tutor para tradução poética/musical mais natural).",
		})
		return
	}

	writeJSON(w, http.StatusPreconditionRequired, map[string]string{
		"error": "Não foi possível gerar legendas. Cole a letra em mandarim ou configure a chave Gemini em /tutor.",
	})
}

func (s *Server) translateCuesWithGemini(ctx context.Context, cfg llm.ProfileConfig, req mediaTranslateReq, seedCues []media.Cue) ([]media.Cue, string, error) {
	sysPrompt := `Você é um tradutor especialista em músicas e vídeos em Mandarim (Putonghua Mainland) para brasileiros (PT-BR).
Responda EXCLUSIVAMENTE com um array JSON válido (sem texto extra) no formato:
[{"start_sec":0,"end_sec":4,"zh":"简体字","pinyin":"pīnyīn com tons","pt":"tradução natural em PT-BR"}]
Regras:
- Converta caracteres tradicionais para Mandarim Simplificado (简体字).
- Use Pinyin Putonghua com marcas tonais (ā á ǎ à) e sandhi natural quando evidente.
- Traduza de forma natural e fiel para PT-BR.
- Se receber versos com start_sec/end_sec, PRESERVE exatamente esses timestamps e a quantidade de linhas.
- Se não receber a letra, forneça os versos conhecidos mais importantes da música com timestamps aproximados (máximo 45 versos). Se não conhecer a letra, responda [].`

	var userMsg string
	if len(seedCues) > 0 {
		b, _ := json.Marshal(seedCues)
		userMsg = fmt.Sprintf("Título: %s\nArtista: %s\nTraduza e adicione Pinyin preservando start_sec/end_sec:\n%s", req.Title, req.Artist, string(b))
	} else {
		userMsg = fmt.Sprintf("Título do vídeo/música: %s\nArtista: %s\nURL: %s\nDuração aproximada: %.0fs\nGere legendas em Mandarim Simplificado + Pinyin + PT-BR.", req.Title, req.Artist, req.URL, req.DurationSec)
	}

	callCtx, cancel := context.WithTimeout(ctx, 80*time.Second)
	defer cancel()
	res, err := s.llmClient.StreamTutorChat(callCtx, cfg, llm.TutorChatRequest{
		Model:             cfg.Model,
		SystemInstruction: sysPrompt,
		Messages:          []llm.ChatMessage{{Role: "user", Content: userMsg}},
		ResponseMode:      "detailed",
	}, nil)
	if err != nil {
		return nil, "", fmt.Errorf("erro Gemini: %w", err)
	}
	parsed, err := media.ParseGeminiCuesResponse(res.Content)
	if err != nil {
		return nil, "", fmt.Errorf("resposta Gemini inválida: %w", err)
	}
	// Preserve original timestamps when seedCues count matches
	if len(seedCues) > 0 && len(parsed) == len(seedCues) {
		for i := range parsed {
			parsed[i].StartSec = seedCues[i].StartSec
			parsed[i].EndSec = seedCues[i].EndSec
			if parsed[i].Zh == "" {
				parsed[i].Zh = seedCues[i].Zh
			}
		}
	}
	return parsed, "gemini", nil
}
