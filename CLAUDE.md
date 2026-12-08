# Mandarim Lab — Claude / AI Pair-Programmer Instructions (`CLAUDE.md`)

Este repositório utiliza **[AGENTS.md](./AGENTS.md)** como fonte única de verdade para regras de engenharia, stack, convenções de código Go e governança do projeto.

Ao abrir este projeto, **leia integralmente**:
1. [`AGENTS.md`](./AGENTS.md) — Regras rígidas de stack, pacotes, testes e segurança.
2. [`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md) — Arquitetura dos 4 pilares e fluxo de dados.
3. [`docs/DATABASE.md`](./docs/DATABASE.md) — Schema PostgreSQL/Supabase mapeado dos dados reais do `.apkg`.
4. [`docs/ROADMAP.md`](./docs/ROADMAP.md) — Milestones e estado atual do projeto.

## Resumo Rápido das Regras Críticas
- **Stack Core**: Go (`cmd/api`, `cmd/importer`, `internal/*`) + PostgreSQL/Supabase (`pgx/v5`, Auth JWT, Storage `.mp3`).
- **Stack Web**: Go + **Templ** + **HTMX** + CSS limpo/Tailwind standalone. **Zero frameworks JS pesados** (sem React/Next/Vue).
- **Extensão (`apps/extension/`)**: Manifest V3 em Vanilla JS/TS mínimo.
- **Python**: Proibido no core/web/importer; permitido **apenas** no futuro sidecar local de OCR (`apps/game-translator/`, Milestone 5) se estritamente necessário.
- **Segurança Git**: Jamais commitar `.env`, `.apkg`, bancos SQLite ou arquivos `.mp3` (`data/raw/` e `data/media/`).
- **Fluxo**: Avançar estritamente por Milestones aprovadas pelo usuário, mantendo testes verdes (`make test`).
