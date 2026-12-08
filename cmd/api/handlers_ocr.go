package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"sort"
	"strings"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/gametranslator"
	"github.com/rubuska/mandarim-lab/internal/translator"
)

type ocrAnalyzeRequest struct {
	ImageDataURL string `json:"image_data_url"`
	Translate    bool   `json:"translate"`
	FromLang     string `json:"from_lang"`
	ToLang       string `json:"to_lang"`
}

type ocrAnalyzedBlock struct {
	Text        string                    `json:"text"`
	X           int                       `json:"x"`
	Y           int                       `json:"y"`
	W           int                       `json:"w"`
	H           int                       `json:"h"`
	NX          float64                   `json:"nx"`
	NY          float64                   `json:"ny"`
	NW          float64                   `json:"nw"`
	NH          float64                   `json:"nh"`
	Confidence  float64                   `json:"confidence,omitempty"`
	Analysis    dictionary.AnalyzeResult  `json:"analysis"`
	Translation *domain.TranslationResult `json:"translation,omitempty"`
}

func (s *Server) handleOCRAnalyze(w http.ResponseWriter, r *http.Request) {
	if s.ocr == nil {
		writeError(w, fmt.Errorf("%w: cliente OCR não configurado no servidor", domain.ErrInvalidInput))
		return
	}

	var req ocrAnalyzeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 14*1024*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON de imagem OCR inválido", domain.ErrInvalidInput))
		return
	}

	imgBytes, err := decodeDataURLBytes(req.ImageDataURL)
	if err != nil {
		writeError(w, err)
		return
	}

	ocrRes, err := s.ocr.Recognize(r.Context(), imgBytes)
	if err != nil {
		writeError(w, fmt.Errorf("%w: falha no sidecar OCR (inicie o sidecar ou mandarim-hud para habilitar OCR em imagens): %v", domain.ErrInvalidInput, err))
		return
	}

	imgW, imgH := ocrRes.ImageWidth, ocrRes.ImageHeight
	if imgW <= 0 || imgH <= 0 {
		if cfg, _, decErr := image.DecodeConfig(bytes.NewReader(imgBytes)); decErr == nil {
			imgW = cfg.Width
			imgH = cfg.Height
		}
	}

	rawBlocks := make([]gametranslator.OCRBlock, 0, len(ocrRes.Blocks))
	for _, b := range ocrRes.Blocks {
		txt := strings.TrimSpace(b.Text)
		if txt == "" || !containsHanziRune(txt) {
			continue
		}
		b.Text = txt
		rawBlocks = append(rawBlocks, b)
	}

	if len(rawBlocks) == 0 && containsHanziRune(ocrRes.Text) {
		wFallback, hFallback := imgW, imgH
		if wFallback <= 0 {
			wFallback = 1000
		}
		if hFallback <= 0 {
			hFallback = 1000
		}
		rawBlocks = append(rawBlocks, gametranslator.OCRBlock{
			Text:       strings.TrimSpace(ocrRes.Text),
			X:          int(float64(wFallback) * 0.1),
			Y:          int(float64(hFallback) * 0.72),
			W:          int(float64(wFallback) * 0.8),
			H:          int(float64(hFallback) * 0.16),
			Confidence: ocrRes.Confidence,
		})
	}

	sort.Slice(rawBlocks, func(i, j int) bool {
		if absInt(rawBlocks[i].Y-rawBlocks[j].Y) > 12 {
			return rawBlocks[i].Y < rawBlocks[j].Y
		}
		return rawBlocks[i].X < rawBlocks[j].X
	})

	known, err := s.getUserKnown(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}

	fromLang := translator.NormalizeLang(req.FromLang, "zh")
	toLang := translator.NormalizeLang(req.ToLang, "en")

	blocksOut := make([]ocrAnalyzedBlock, 0, len(rawBlocks))
	var combinedTexts []string
	for _, b := range rawBlocks {
		analysis := s.engine.Analyze(b.Text, 0, known)
		nx, ny, nw, nh := normalizeOCRBox(b, imgW, imgH)

		var trOut *domain.TranslationResult
		if req.Translate && s.translator != nil {
			if tr, terr := s.translator.TranslateWithOptions(r.Context(), translator.TranslateRequest{
				Text:     b.Text,
				FromLang: fromLang,
				ToLang:   toLang,
			}); terr == nil && strings.TrimSpace(tr.TargetText) != "" {
				trCopy := tr
				trOut = &trCopy
			}
		}

		combinedTexts = append(combinedTexts, b.Text)
		blocksOut = append(blocksOut, ocrAnalyzedBlock{
			Text:        b.Text,
			X:           b.X,
			Y:           b.Y,
			W:           b.W,
			H:           b.H,
			NX:          nx,
			NY:          ny,
			NW:          nw,
			NH:          nh,
			Confidence:  b.Confidence,
			Analysis:    analysis,
			Translation: trOut,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"text":         strings.Join(combinedTexts, " "),
		"image_width":  imgW,
		"image_height": imgH,
		"confidence":   ocrRes.Confidence,
		"blocks":       blocksOut,
	})
}

func decodeDataURLBytes(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("%w: image_data_url é obrigatório", domain.ErrInvalidInput)
	}
	if _, after, ok := strings.Cut(s, ","); ok {
		s = after
	}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(s)
		if err != nil {
			return nil, fmt.Errorf("%w: base64 de imagem inválido", domain.ErrInvalidInput)
		}
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: imagem vazia", domain.ErrInvalidInput)
	}
	if len(data) > 10*1024*1024 {
		return nil, fmt.Errorf("%w: imagem excede o limite de 10MB", domain.ErrInvalidInput)
	}
	return data, nil
}

func containsHanziRune(s string) bool {
	return len(domain.ExtractHanziRunes(s)) > 0
}

func normalizeOCRBox(b gametranslator.OCRBlock, imgW, imgH int) (nx, ny, nw, nh float64) {
	if imgW <= 0 || imgH <= 0 || b.W <= 0 || b.H <= 0 {
		return 0.1, 0.72, 0.8, 0.16
	}
	nx = clampFloat01(float64(b.X) / float64(imgW))
	ny = clampFloat01(float64(b.Y) / float64(imgH))
	nw = clampFloat01(float64(b.W) / float64(imgW))
	nh = clampFloat01(float64(b.H) / float64(imgH))
	if nx+nw > 1 {
		nw = 1 - nx
	}
	if ny+nh > 1 {
		nh = 1 - ny
	}
	return nx, ny, nw, nh
}

func clampFloat01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
