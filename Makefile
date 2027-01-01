.PHONY: help dev build generate wasm pwa-build game-hud game-hud-setup download-dicts import enrich sync-local upload-audio migrate test lint clean tools-check

APP_NAME := mandarim-lab
API_BIN := ./bin/api
IMPORTER_BIN := ./bin/importer
HUD_BIN := ./bin/mandarim-hud

-include .env
export

help: ## Lista os comandos disponíveis no Makefile
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-16s\033[0m %s\n", $$1, $$2}'

tools-check: ## Verifica ferramentas instaladas no ambiente local
	@echo "Checking required tools..."
	@command -v go >/dev/null 2>&1 && go version || echo "MISSING: go"
	@command -v templ >/dev/null 2>&1 && templ version || echo "MISSING: templ (install: go install github.com/a-h/templ/cmd/templ@latest)"
	@command -v supabase >/dev/null 2>&1 && (HOME=/tmp supabase --version 2>/dev/null || echo "supabase CLI installed: $$(command -v supabase)") || echo "MISSING: supabase CLI"
	@command -v zstd >/dev/null 2>&1 && zstd --version | head -n 1 || echo "MISSING: zstd"
	@command -v sqlite3 >/dev/null 2>&1 && sqlite3 --version || echo "MISSING: sqlite3"

generate: ## Gera código Go a partir dos templates Templ (web/)
	@if command -v templ >/dev/null 2>&1; then \
		templ generate; \
	else \
		echo "Aviso: 'templ' não encontrado no PATH. Pulando templ generate."; \
	fi

wasm: ## Compila o motor FSRS 6 em Go para WebAssembly (PWA standalone apps/pwa/)
	@mkdir -p apps/pwa/wasm
	@cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" apps/pwa/wasm/wasm_exec.js
	GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o apps/pwa/wasm/fsrs.wasm ./cmd/wasm

pwa-build: wasm ## Prepara o diretório estático apps/pwa/ para teste ou deploy no GitHub Pages
	@mkdir -p apps/pwa/data
	@cp web/static/js/audio.js web/static/js/gamepad.js web/static/js/pleco_context.js apps/pwa/js/
	@cp internal/dictionary/data/extra_lexicon.json apps/pwa/data/extra_lexicon.json
	@if [ ! -f apps/pwa/config.js ]; then cp apps/pwa/config.example.js apps/pwa/config.js; fi
	@echo "[pwa-build] apps/pwa/ pronto para deploy ou preview."

build: generate pwa-build ## Compila os binários cmd/api, cmd/importer, mandarim-hud e FSRS WASM
	@mkdir -p ./bin
	go build -o $(API_BIN) ./cmd/api
	go build -o $(IMPORTER_BIN) ./cmd/importer
	go build -o $(HUD_BIN) ./cmd/game-translator

game-hud: ## Inicia o overlay de jogos em modo avulso (standalone, offline-first)
	go run ./cmd/game-translator --standalone

game-hud-setup: ## Instala .venv isolada (RapidOCR + CTranslate2) e baixa modelo leve zh->en
	./apps/game-translator/setup.sh

dev: generate ## Inicia o servidor principal (API + Web SRS) em modo desenvolvimento
	go run ./cmd/api

download-dicts: ## Baixa CC-CEDICT e Make Me a Hanzi para data/raw/
	go run ./cmd/importer download

import: ## Executa o importador completo (.apkg + CC-CEDICT + Make Me a Hanzi -> Supabase)
	go run ./cmd/importer all $(ARGS)

enrich: ## Importa 214 Radicais Kangxi (PT-BR), Sósias Confundíveis e Corpus Tatoeba (PT/EN)
	go run ./cmd/importer enrich $(ARGS)

sync-local: ## Espelha Supabase Cloud para SQLite offline em data/local/mandarim.db
	go run ./cmd/importer sync-local $(ARGS)

upload-audio: ## Envia áudios .mp3 para o bucket Supabase Storage
	go run ./cmd/importer upload-audio $(ARGS)

migrate: ## Aplica as migrações SQL no banco configurado em DATABASE_URL
	@if [ -z "$(DATABASE_URL)" ]; then \
		echo "Erro: DATABASE_URL não definida no .env"; \
		exit 1; \
	fi
	go run ./cmd/importer migrate

test: ## Executa todos os testes unitários em Go com race detector
	go test -v -race ./...

lint: ## Executa verificações estáticas (go vet e golangci-lint se instalado)
	go vet ./...
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	fi

clean: ## Remove binários compilados e artefatos temporários
	rm -rf ./bin ./tmp
