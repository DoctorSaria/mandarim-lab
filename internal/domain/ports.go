package domain

import "context"

// TranslationResult captures a sentence/phrase translation from a local or cloud translator.
type TranslationResult struct {
	SourceText string `json:"source_text"`
	TargetText string `json:"target_text"`
	FromLang   string `json:"from_lang"`
	ToLang     string `json:"to_lang"`
	Provider   string `json:"provider"`
}

// Translator defines the domain boundary for pluggable local (CTranslate2/Ollama) or cloud translation.
type Translator interface {
	Translate(ctx context.Context, text, fromLang, toLang string) (TranslationResult, error)
}
