# Mandarim Lab — Agent & Engineering Guidelines (`AGENTS.md`)

Este documento define as regras arquiteturais, convenções de código e restrições inegociáveis do ecossistema **Mandarim Lab**. Todo agente de IA (Antigravity, Claude Code, Cursor, Codex, etc.) ou desenvolvedor humano DEVE seguir estas diretrizes.

---

## 1. Princípios de Stack (Inegociáveis)

1. **Go Primeiro (`go1.27+`)**:
   - Todo o backend, regras de domínio, algoritmo FSRS, segmentador chinês, parser de `.apkg`/CC-CEDICT/Make Me a Hanzi e servidor web principal são escritos em **Go**.
   - Roteamento HTTP: biblioteca padrão `net/http` moderna (Go 1.22+ patterns) ou `chi` leve. Sem frameworks opinativos pesados.
   - Acesso ao banco: PostgreSQL no **Supabase** via `jackc/pgx/v5` com SQL explícito (ou `sqlc` se aprovado). **Proibido usar ORMs mágicos** (ex.: GORM) que escondam queries ou dificultem tuning de índices/FTS.
2. **Frontend Web em Go + Templ + HTMX (`web/`)**:
   - **Zero frameworks JS pesados** (proibido React, Next.js, Vue, Angular, Svelte ou bundlers complexos como Webpack/Vite no servidor web).
   - Componentes HTML tipados com **Templ** (`.templ`), interatividade declarativa com **HTMX** e micro-interações pontuais em Vanilla JS puro (ex.: reprodução de áudio `.mp3`, atalhos de teclado `1-4` / `Space` na revisão SRS, ou traçado SVG de Hanzi).
   - Estilização com CSS limpo (variáveis CSS nativas) ou Tailwind standalone CLI.
3. **Extensão de Navegador (`apps/extension/`)**:
   - **Manifest V3** (compatível com Chrome/Chromium e Firefox).
   - Escrita em **Vanilla JS / TypeScript enxuto**, sem React/Vue no content script (para zero impacto de memória/CPU nas páginas visitadas).
   - Pode consumir cache local (IndexedDB) sincronizado com a API Go ou módulo Go compilado para WASM caso necessário.
4. **Python Somente Onde Estritamente Necessário (`apps/game-translator/`)**:
   - Python **NÃO** deve ser usado para scripts de ETL/importação, API, SRS ou dicionário.
   - Seu único uso autorizado no futuro (Milestone 5) é como sidecar local isolado de OCR (`RapidOCR` / `PaddleOCR`) para o tradutor de jogos Linux, caso bindings ONNX nativos em Go não sejam suficientes — sempre orquestrado pelo binário Go principal.

---

## 2. Organização de Pacotes e Fronteiras

```text
cmd/
  api/          # Entrypoint do servidor HTTP (API JSON + Web UI Templ/HTMX)
  importer/     # Entrypoint CLI para importar .apkg, CC-CEDICT e Make Me a Hanzi
internal/
  domain/       # Entidades puras (Word, Hanzi, Card, ReviewLog, Sentence) e interfaces
  srs/          # Motor FSRS puro e determinístico (100% testável sem banco)
  anki/         # Leitor de .apkg (ZIP + Zstd + SQLite + Protobuf media manifest)
  dictionary/   # Parser CC-CEDICT, Make Me a Hanzi e segmentador chinês (Trie/DAG)
  supabase/     # Clientes concretos: Postgres (pgxpool), Auth (JWT) e Storage (S3/REST)
web/            # Templates .templ, handlers de páginas/fragmentos HTMX e assets estáticos
apps/
  extension/        # Extensão MV3 (Chrome/Firefox)
  game-translator/  # Futuro app Linux de captura + OCR para jogos
supabase/
  migrations/   # Migrações SQL sequenciais e idempotentes/transacionais
docs/           # Arquitetura, modelagem de dados e roadmap
```

- **Regra de Dependência**: `internal/domain` e `internal/srs` **nunca** importam `pgx`, `net/http` ou SDKs externos. A infraestrutura depende do domínio, nunca o inverso.

---

## 3. Convenções de Código Go, Erros, Testes e SQL

- **Tratamento de Erros**:
  - Sempre envolva erros com contexto usando `fmt.Errorf("operação X falhou: %w", err)`.
  - Defina erros sentinela de domínio em `internal/domain` (ex.: `ErrCardNotFound`, `ErrUnauthorized`) e traduza-os na borda HTTP.
  - Nunca ignore erros com `_` sem comentário explícito justificando por que é seguro.
- **Context & Timeouts**:
  - Toda operação de I/O (queries `pgx`, chamadas HTTP ao Supabase Storage) deve receber `ctx context.Context` como primeiro argumento.
- **Testes**:
  - `internal/srs` (FSRS), `internal/anki` e `internal/dictionary` exigem testes unitários orientados a tabela (*table-driven tests*) executáveis offline com `make test` (`go test -v -race ./...`).
- **Migrações SQL (`supabase/migrations/`)**:
  - Nomeadas sequencialmente: `0001_initial_schema.sql`, `0002_...sql`.
  - Sempre envolvidas em transação (`BEGIN; ... COMMIT;`), usando tipos explícitos, `TIMESTAMPTZ` (nunca `TIMESTAMP` sem timezone), constraints `CHECK` e políticas RLS habilitadas.

---

## 4. Segurança e Higiene do Repositório (CRÍTICO)

- **NUNCA versione no Git**:
  - Arquivos `.apkg` ou `.colpkg`.
  - Arquivos de mídia extraídos (`.mp3`, `.wav`, imagens de decks) ou dumps brutos em `data/raw/` e `data/media/`.
  - Bancos SQLite extraídos (`*.sqlite`, `*.anki2`, `*.anki21b`).
  - Arquivos `.env` ou chaves do Supabase (`SUPABASE_SERVICE_ROLE_KEY`, `DATABASE_URL`, `SUPABASE_JWT_SECRET`).
- Antes de qualquer `git add`, confira `git status` para garantir que nenhum binário ou mídia vazou para a árvore versionada.

---

## 5. Filosofia Pedagógica Central: "Hanzi-First" (Inegociável)

O Mandarim Lab pensa em **Hanzi antes de Palavra**:
1. **Pipeline de Análise em 3 Camadas (Leitura Web, Extensão MV3 e OCR de Jogos)**:
   - Todo texto chinês analisado deve ser decomposto explicitamente em 3 níveis:
     1. **Camada 1 — Hanzi (`hanzi`)**: cada caractere individual que forma o trecho (com radical, decomposição IDS, Pinyin e significado atômico).
     2. **Camada 2 — Palavra (`vocab_items` / `cedict_entries`)**: a palavra composta segmentada no contexto.
     3. **Camada 3 — Tipo de Palavra (`pos_tags`)**: a classe gramatical (verbo `动`, substantivo `名`, adjetivo `形`, classificador `量`, partícula `助`, etc.).
   - O usuário sempre pode estudar/minerar um **Hanzi isoladamente** (`+ Card Hanzi`) ou a **Palavra + Frase** (`+ Card Palavra`).
2. **Gating Hanzi-First no SRS (`cards`)**:
   - `cards` são polimórficos (`subject_type = 'hanzi' | 'vocab'`).
   - Quando `enforce_hanzi_first_gate = true` nas configurações do usuário, uma palavra composta (ex.: `发展`) só entra automaticamente na fila de novos cards de vocabulário depois que seus caracteres constituintes (`发` e `展`) já foram aprendidos pelo usuário (ou se o usuário destravar/minerar manualmente).
3. **Filas de estudo**:
   - **Estudar** abre a fila de Hanzi e palavras. Clicar em **Estudar** novamente oferece a fila **Escuta**, com os cards de áudio de palavras, seus próprios limites diários e o agendamento FSRS de cada card.
   - A prática de escrita fica no Pleco. A faceta legada `write` fica restrita à compatibilidade com o histórico e as revisões offline em trânsito.

---

## 6. Fluxo de Trabalho por Milestones

1. Trabalhe **uma Milestone por vez** conforme definido em `docs/ROADMAP.md`.
2. Antes de iniciar uma nova Milestone ou alterar decisões estruturais de banco/arquitetura, alinhe o plano com o usuário (preferencialmente usando perguntas interativas de múltipla escolha quando houver trade-offs).
3. Mantenha commits e entregas pequenas, compiláveis (`make build`) e verificadas (`make test` e `make lint`).
4. Atualize `docs/DATABASE.md` e `docs/ROADMAP.md` sempre que uma migração SQL nova for adicionada ou uma Milestone for concluída.
5. **Paridade Mobile PWA (`apps/pwa/`) — Regra Permanente**:
   - Toda alteração relevante em UI/navegação, fluxo de estudo SRS, Jogos, Leitor `i+1`, Dicionário, regras pedagógicas ou atalhos/IME no Web (`web/`) DEVE também atualizar o Mobile PWA em `apps/pwa/`, incrementar `SHELL_CACHE` em `apps/pwa/sw.js` e recompilar `make pwa-build` na mesma entrega para que o celular (GitHub Pages) nunca fique defasado em relação ao desktop.

---

## 7. Concorrência, sincronização e conteúdo pessoal

Aplique as [regras de design](docs/DESIGN.md) ao alterar o ciclo de vida de goroutines, o HUD, a fila de estudo ou a biblioteca pessoal.

---

## 8. Nomenclatura Neutra na Interface e nos Dados

- Evite fixar nomes de aplicativos de terceiros (ex.: nomes de dicionários externos) ou títulos específicos de séries, livros, jogos e obras de ficção dentro da interface, de notas lexicográficas, de metadados ou de categorias permanentes.
- Descreva conceitos sempre pelo domínio/gênero (ex.: *dicionário universal*, *ficção de época*, *fantasia ocidental*, *cultivo / artes marciais*, *cultura de animação e jogos*), preservando nomes de obras apenas como exemplos descartáveis em conversas ou testes manuais.
