package gametranslator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"math"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// Capturer abstracts screen capture and interactive region selection on Linux.
type Capturer interface {
	CaptureRegion(ctx context.Context, reg Region) ([]byte, error)
	CaptureFullScreen(ctx context.Context) ([]byte, error)
	SelectRegion(ctx context.Context) (Region, error)
}

// OCRBlock holds one detected text box from RapidOCR in image-pixel coordinates.
type OCRBlock struct {
	Text       string  `json:"text"`
	X          int     `json:"x"`
	Y          int     `json:"y"`
	W          int     `json:"w"`
	H          int     `json:"h"`
	Confidence float64 `json:"confidence,omitempty"`
}

// OCRResult holds recognized Chinese text and spatial blocks from an image frame.
type OCRResult struct {
	Text        string     `json:"text"`
	Lines       []string   `json:"lines,omitempty"`
	Confidence  float64    `json:"confidence,omitempty"`
	ImageWidth  int        `json:"image_width,omitempty"`
	ImageHeight int        `json:"image_height,omitempty"`
	Blocks      []OCRBlock `json:"blocks,omitempty"`
}

// OCRClient abstracts local OCR recognition (Python RapidOCR sidecar or mock in tests).
type OCRClient interface {
	Recognize(ctx context.Context, pngBytes []byte) (OCRResult, error)
	Health(ctx context.Context) (bool, string)
}

// GrimSlurpCapturer uses Wayland `grim` + `slurp` for fast region/screen capture without desktop portal prompts.
type GrimSlurpCapturer struct{}

// CaptureRegion captures raw PNG bytes from the specified screen coordinates using grim.
func (GrimSlurpCapturer) CaptureRegion(ctx context.Context, reg Region) ([]byte, error) {
	if !reg.IsValid() {
		return nil, errors.New("região de captura inválida: selecione uma área da legenda primeiro")
	}
	return runGrim(ctx, "-g", reg.GrimGeometry(), "-l", "1", "-t", "png", "-")
}

// CaptureFullScreen captures raw PNG bytes of the active display using grim without requiring a region.
func (GrimSlurpCapturer) CaptureFullScreen(ctx context.Context) ([]byte, error) {
	return runGrim(ctx, "-l", "1", "-t", "png", "-")
}

func runGrim(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "grim", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("grim falhou (%s): %w", msg, err)
		}
		return nil, fmt.Errorf("grim falhou: %w", err)
	}
	return stdout.Bytes(), nil
}

// SelectRegion launches `slurp` so the user can drag a rectangle over the game's subtitle box.
func (GrimSlurpCapturer) SelectRegion(ctx context.Context) (Region, error) {
	cmd := exec.CommandContext(ctx, "slurp", "-f", "%x %y %w %h")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return Region{}, fmt.Errorf("slurp cancelado/falhou (%s): %w", msg, err)
		}
		return Region{}, fmt.Errorf("slurp cancelado/falhou: %w", err)
	}
	return ParseRegion(stdout.String())
}

const (
	sigWidth  = 32
	sigHeight = 12
)

// ComputeFrameSignature downsamples a PNG into a 32x12 grayscale fingerprint for sub-millisecond change detection.
func ComputeFrameSignature(pngBytes []byte) ([]uint8, error) {
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, fmt.Errorf("falha ao decodificar frame PNG: %w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("frame PNG vazio")
	}

	sig := make([]uint8, sigWidth*sigHeight)
	for sy := 0; sy < sigHeight; sy++ {
		y0 := b.Min.Y + (sy*h)/sigHeight
		y1 := b.Min.Y + ((sy+1)*h)/sigHeight
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for sx := 0; sx < sigWidth; sx++ {
			x0 := b.Min.X + (sx*w)/sigWidth
			x1 := b.Min.X + ((sx+1)*w)/sigWidth
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sum uint64
			var cnt uint64
			stepX := maxInt(1, (x1-x0)/3)
			stepY := maxInt(1, (y1-y0)/3)
			for py := y0; py < y1; py += stepY {
				for px := x0; px < x1; px += stepX {
					r, g, bl, _ := img.At(px, py).RGBA()
					// Rec.601 luma scaled from 16-bit RGBA to 8-bit.
					lum := (299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000
					sum += uint64(lum)
					cnt++
				}
			}
			if cnt > 0 {
				sig[sy*sigWidth+sx] = uint8(sum / cnt)
			}
		}
	}
	return sig, nil
}

// FrameDelta computes the mean absolute luminance difference (0..255) between two fingerprints.
func FrameDelta(a, b []uint8) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 255
	}
	var total float64
	for i := range a {
		total += math.Abs(float64(a[i]) - float64(b[i]))
	}
	return total / float64(len(a))
}

// A small glyph may change only a few cells in an otherwise identical frame.
func frameChanged(a, b []uint8) bool {
	if FrameDelta(a, b) >= 1.8 {
		return true
	}
	cells := 0
	for i := range a {
		delta := math.Abs(float64(a[i]) - float64(b[i]))
		if delta >= 45 {
			return true
		}
		if delta >= 18 {
			cells++
			if cells == 2 {
				return true
			}
		}
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// HTTPOCRClient calls POST /ocr on the isolated Python RapidOCR/CTranslate2 sidecar.
type HTTPOCRClient struct {
	baseURL string
	client  *http.Client
}

// NewHTTPOCRClient constructs an OCR client targeting the local Python sidecar.
func NewHTTPOCRClient(baseURL string, timeout time.Duration) *HTTPOCRClient {
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	return &HTTPOCRClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		client:  &http.Client{Timeout: timeout},
	}
}

// Recognize sends raw PNG bytes to POST /ocr and returns recognized text.
func (c *HTTPOCRClient) Recognize(ctx context.Context, pngBytes []byte) (OCRResult, error) {
	if c == nil || c.baseURL == "" {
		return OCRResult{}, errors.New("cliente OCR não configurado")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/ocr", bytes.NewReader(pngBytes))
	if err != nil {
		return OCRResult{}, fmt.Errorf("falha ao criar requisição OCR: %w", err)
	}
	req.Header.Set("Content-Type", "image/png")

	resp, err := c.client.Do(req)
	if err != nil {
		return OCRResult{}, fmt.Errorf("sidecar OCR indisponível: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return OCRResult{}, fmt.Errorf("falha ao ler resposta OCR: %w", err)
	}
	var out struct {
		OCRResult
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return OCRResult{}, fmt.Errorf("resposta OCR inválida (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 || out.Error != "" {
		msg := out.Error
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return OCRResult{}, fmt.Errorf("OCR erro: %s", msg)
	}
	return out.OCRResult, nil
}

// Health checks GET /health for OCR availability.
func (c *HTTPOCRClient) Health(ctx context.Context) (bool, string) {
	if c == nil || c.baseURL == "" {
		return false, "Sidecar OCR não configurado"
	}
	hCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(hCtx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		return false, err.Error()
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return false, "Sidecar OCR offline"
	}
	defer resp.Body.Close()

	var body struct {
		OK         bool   `json:"ok"`
		OCRAvail   bool   `json:"ocr_available"`
		OCRMessage string `json:"ocr_message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&body); err != nil {
		return false, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	if !body.OCRAvail {
		return false, body.OCRMessage
	}
	return resp.StatusCode == http.StatusOK && body.OK, body.OCRMessage
}
