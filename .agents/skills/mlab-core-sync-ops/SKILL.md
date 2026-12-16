---
name: mlab-core-sync-ops
description: >-
  Setor especialista no Core Backend Go, arquitetura Offline-First (SQLite WAL + sync_outbox +
  SyncWorker), Supabase Cloud (pgx/v5, migrações SQL, RLS, Auth JWT, Storage), CLI Importer
  (.apkg, CC-CEDICT, Make Me a Hanzi, Tatoeba, upload-audio), serviços systemd (mlab-leve,
  mlab-full, mlab-off, mlab-status), porta 18760 e higiene/segurança do repositório. Use sempre
  que a tarefa envolver migrações SQL, sync local<->nuvem, cmd/importer, cmd/api/main.go,
  systemd, porta do servidor, deploy local ou auditoria de segurança Git.
---

# Setor: Core Backend, Sync Offline-First & Operações (`mlab-core-sync-ops`)

Este setor mantém a espinha dorsal do Mandarim Lab confiável, rápida e segura: **SQLite local instantâneo + Supabase Cloud como hub multi-dispositivo + operação limpa em Linux (`systemd`)**.

---

## Mapa de Arquivos do Setor

| Responsabilidade | Caminhos |
| :--- | :--- |
| Bootstrap da API, escolha `local_first` vs `postgres`, middleware | `cmd/api/{main,server,store,middleware,handlers_ocr}.go` |
| Banco local SQLite WAL & Sync bidirecional | `internal/localdb/{schema,store_catalog,store_srs,store_mining,store_enrich,sync_mirror,sync_worker}.go` |
| Repositório PostgreSQL/Supabase, Auth, Storage e migrações | `internal/supabase/{db,env,migrate,user,ingest,catalog_read,srs_repo,mining,enrich_ingest,enrich_read,storage}.go` |
| CLI Importador & ETL (`.apkg`, CEDICT, MMAH, Tatoeba, áudio) | `cmd/importer/{main,catalog}.go`, `internal/anki/*` |
| Migrações SQL sequenciais (transacionais + RLS) | `supabase/migrations/0001..0005_*.sql` |
| Automação `systemd` e comandos curtos `mlab-*` | `scripts/install-systemd.sh`, `Makefile` |
| Documentação de arquitetura e schema | `docs/ARCHITECTURE.md`, `docs/DATABASE.md`, `docs/ROADMAP.md` |

---

## Regras Inegociáveis do Setor

1. **Paridade Dual-Store (`localdb` ↔ `supabase`)**:
   - Toda nova tabela, coluna ou consulta de escrita/leitura usada pela API deve ser implementada de forma consistente em `internal/localdb` (SQLite) **e** `internal/supabase` (PostgreSQL), respeitando as interfaces de `cmd/api/store.go`.
   - Escritas no SQLite local devem registrar eventos idempotentes em `sync_outbox` e disparar `s.triggerSync()`.
2. **Migrações SQL Estritas (`supabase/migrations/`)**:
   - Nomeação sequencial: `0006_descricao.sql`.
   - Sempre dentro de `BEGIN; ... COMMIT;`, usando `TIMESTAMPTZ` (nunca `TIMESTAMP`), constraints `CHECK`, políticas RLS explícitas e `GRANT`s adequados quando exposto via PostgREST/PWA.
   - Atualizar `docs/DATABASE.md` sempre que adicionar migração.
3. **Sem ORM & Sem Erros Engolidos**:
   - SQL explícito com `pgx/v5` e `modernc.org/sqlite`.
   - Sempre passar `ctx context.Context` em I/O e envolver erros com `fmt.Errorf("contexto: %w", err)`.
4. **Topologia de Portas & Serviços `systemd`**:
   - **API Go (`mandarim-api.service`)**: porta padrão **`18760`** (leve, sempre disponível via `mlab-leve`).
   - **Overlay HUD Control (`mandarim-hud`)**: porta **`18765`**.
   - **Sidecar IA Python (`mandarim-sidecar.service`, RapidOCR + CTranslate2)**: porta **`18766`** (sob demanda via `mlab-full`, desligado no `mlab-leve` para economizar RAM/VRAM).
   - Comandos instalados em `~/.local/bin`: `mlab-leve`, `mlab-full`, `mlab-off`, `mlab-status`.
5. **Segurança & Higiene Git (CRÍTICO)**:
   - **Nunca** commitar `.env`, `.apkg`, `.colpkg`, `data/raw/`, `data/media/`, `data/local/*.db`, `data/models/`, chaves Supabase ou `.venv/`.
   - Antes de qualquer `git add` ou `git commit`, rodar `git status` e confirmar que apenas código/docs/templates/migrações estão staged.

---

## Verificação do Setor

```bash
make test
make lint
make build
```
Quando alterar `scripts/install-systemd.sh`, validar sintaxe shell sem side effects:
```bash
bash -n scripts/install-systemd.sh
```
Quando alterar migrações ou schema SQLite, garantir que os testes de `internal/localdb` (`sync_test.go`, `store_test.go`) e `cmd/api` passem com `-race`.
