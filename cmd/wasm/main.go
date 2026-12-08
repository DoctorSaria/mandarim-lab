//go:build js && wasm

// Package main compiles the pure Go FSRS v5 scheduler to WebAssembly for offline Android/mobile study.
package main

import (
	"encoding/json"
	"strings"
	"syscall/js"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/srs"
)

func main() {
	api := js.Global().Get("Object").New()
	api.Set("version", "fsrs-v5-go-wasm")
	api.Set("preview", js.FuncOf(jsPreview))
	api.Set("review", js.FuncOf(jsReview))
	js.Global().Set("MandarimFSRS", api)

	select {}
}

func jsPreview(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return marshalErr("preview requer cardJSON")
	}
	var card domain.Card
	if err := json.Unmarshal([]byte(args[0].String()), &card); err != nil {
		return marshalErr("cardJSON inválido: " + err.Error())
	}

	now := time.Now().UTC()
	if len(args) >= 2 && args[1].Type() == js.TypeString {
		if t := parseISO(args[1].String()); !t.IsZero() {
			now = t
		}
	}

	var weights []float64
	if len(args) >= 3 && args[2].Type() == js.TypeString && strings.TrimSpace(args[2].String()) != "" {
		_ = json.Unmarshal([]byte(args[2].String()), &weights)
	}

	retention := 0.90
	if len(args) >= 4 && args[3].Type() == js.TypeNumber {
		retention = args[3].Float()
	}

	sched := srs.NewScheduler(weights, retention)
	previews := sched.PreviewRatings(card, now)
	out, err := json.Marshal(previews)
	if err != nil {
		return marshalErr(err.Error())
	}
	return string(out)
}

func jsReview(_ js.Value, args []js.Value) any {
	if len(args) < 2 {
		return marshalErr("review requer cardJSON e rating")
	}
	var card domain.Card
	if err := json.Unmarshal([]byte(args[0].String()), &card); err != nil {
		return marshalErr("cardJSON inválido: " + err.Error())
	}

	rating := srs.Rating(args[1].Int())
	now := time.Now().UTC()
	if len(args) >= 3 && args[2].Type() == js.TypeString {
		if t := parseISO(args[2].String()); !t.IsZero() {
			now = t
		}
	}

	var durationMs int32
	if len(args) >= 4 && args[3].Type() == js.TypeNumber {
		durationMs = int32(args[3].Int())
	}

	var weights []float64
	if len(args) >= 5 && args[4].Type() == js.TypeString && strings.TrimSpace(args[4].String()) != "" {
		_ = json.Unmarshal([]byte(args[4].String()), &weights)
	}

	retention := 0.90
	if len(args) >= 6 && args[5].Type() == js.TypeNumber {
		retention = args[5].Float()
	}

	sched := srs.NewScheduler(weights, retention)
	res, err := sched.Review(card, rating, now, durationMs)
	if err != nil {
		return marshalErr(err.Error())
	}
	previews := sched.PreviewRatings(res.Card, now)

	payload := struct {
		Card          domain.Card          `json:"card"`
		ReviewLog     domain.ReviewLog     `json:"review_log"`
		IntervalLabel string               `json:"interval_label"`
		Previews      [4]srs.RatingPreview `json:"previews"`
	}{
		Card:          res.Card,
		ReviewLog:     res.ReviewLog,
		IntervalLabel: res.IntervalLabel,
		Previews:      previews,
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return marshalErr(err.Error())
	}
	return string(out)
}

func parseISO(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

func marshalErr(msg string) string {
	b, _ := json.Marshal(map[string]string{"error": msg})
	return string(b)
}
