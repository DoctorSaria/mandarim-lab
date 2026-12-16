---
name: mlab-srs-pedagogy
description: >-
  Setor especialista em Pedagogia Hanzi-First, motor FSRS v5, algoritmo de agendamento e
  gating de palavras por estabilidade dos Hanzi, estatísticas de retenção/heatmap, detector
  de leeches, Atlas de 214 Radicais Kangxi (PT-BR), sósias Não Confunda!, frases i+1 do
  Tatoeba, decomposição IDS/árvore genealógica de Hanzi e Pleco Desktop (/dictionary + escrita).
  Use sempre que a tarefa envolver FSRS, cards, revisões, retenção, leeches, radicais, sósias,
  Tatoeba, escrita SVG ou regras pedagógicas Hanzi-First.
---

# Setor: Pedagogia Hanzi-First & Motor SRS (`mlab-srs-pedagogy`)

Este setor protege o núcleo pedagógico do Mandarim Lab: **Hanzi antes de Palavra**, com repetição espaçada **FSRS v5** pura, determinística e testável offline.

---

## Mapa de Arquivos do Setor

| Responsabilidade | Caminhos |
| :--- | :--- |
| Entidades puras, regras e validadores de domínio | `internal/domain/{entities,rules,cjk,ports}.go` |
| Motor FSRS v5 puro (19 pesos, `Again`/`Hard`/`Good`/`Easy`) | `internal/srs/fsrs.go`, `internal/srs/fsrs_test.go` |
| Motor Lexical 3 Camadas (Trie dual-script, PoS, busca Pleco) | `internal/dictionary/{engine,search,pos,pinyin}.go` |
| Datasets pedagógicos (214 Radicais PT-BR, Sósias, Tatoeba, MMAH) | `internal/dictionary/{radicals_data,confusables_data,tatoeba,makemeahanzi,cedict}.go` |
| Persistência SRS & enriquecimento (SQLite + Supabase) | `internal/localdb/{store_srs,store_enrich,store_mining}.go`, `internal/supabase/{srs_repo,enrich_read,mining}.go` |
| UI de Estudo, Radicais, Pleco & Canvas de Escrita | `web/templates/{study,radicals,dictionary,hanzi_drawer,dashboard}.templ`, `web/static/js/{study,writing_pad}.js` |

---

## Princípios Inegociáveis

1. **Dependência Limpa (Clean Core)**:
   - `internal/domain` e `internal/srs` **nunca** importam `pgx`, `net/http`, `database/sql` ou SDKs externos.
   - Qualquer mudança no FSRS em `internal/srs` impacta tanto o servidor Go quanto o `fsrs.wasm` do PWA (`make wasm` deve ser rodado e testado).
2. **Gating Hanzi-First (`cards`)**:
   - Cards são polimórficos (`subject_type = 'hanzi' | 'vocab'`).
   - Quando `enforce_hanzi_first_gate = true`, palavras compostas só entram na fila automática quando todos os Hanzi em `vocab_hanzi_map` já atingiram `reps > 0` e `stability >= hanzi_unlock_min_stability`.
   - Ao minerar ou destravar uma palavra manualmente, os Hanzi faltantes dela devem ser enfileirados automaticamente.
3. **Pipeline de 3 Camadas em Toda Consulta**:
   - Sempre preserve a separação: **1º Hanzi** (radical, decomposição IDS, traços, status SRS) → **2º Palavra** (Simplificado/Tradicional, Pinyin por tom, definições, áudio) → **3º Tipo de Palavra (PoS)**.
4. **Linguagem, Foco PT-BR & Pronúncia Mainland (Putonghua)**:
   - Toda a interface e rótulos pedagógicos devem estar em **Português do Brasil**, usando traduções/frases em **Inglês (EN)** livremente quando ampliarem a cobertura `i+1` (o usuário lê inglês normalmente).
   - Para pronúncia, leitura contextual e *erhua* (`儿` / `哪儿` `nar3`, `一点儿` `yi4 dianr3`) e *tone sandhi* (`一`, `不`, 3º+3º tom), priorize sempre o padrão **Mainland China (Putonghua)** sobre variantes de Taiwan.

---

## Diretrizes para Evoluções Pedagógicas

### Estatísticas & Retenção FSRS
- Calcular métricas diretamente de `review_logs` e `cards` em `internal/localdb/store_srs.go` (e espelhar em `internal/supabase/srs_repo.go` para modo Postgres direto):
  - **Retenção real**: `COUNT(rating >= 2) / COUNT(*)` em revisões de cards em estado `review` (janelas de 7d, 30d e total, quebrado por `hanzi` vs `vocab`).
  - **Heatmap diário**: agrupamento por data no fuso local (`DATE(reviewed_at, 'localtime')` no SQLite / `AT TIME ZONE` no Postgres).
  - **Previsão de carga (14 dias)**: distribuição de `due_at` futuro dos cards ativos.
  - **Maturidade**: `new`, `learning/relearning`, `young` (`stability < 21`), `mature` (`stability >= 21`).

### Detector de *Leeches* & Árvore Genealógica IDS
- **Leech**: card com `lapses >= 4` (ou limiar configurável) e taxa de erro alta; oferecer sessão isolada de reforço (escrita no `writing_pad.js` + sósias + áudio) sem poluir o limite diário de novos cards.
- **Árvore Genealógica (IDS)**: usar o campo `decomposition` do Make Me a Hanzi + `radicals_data.go` para agrupar caracteres que compartilham o mesmo componente fonético ou semântico (`青 → 请/清/情/晴`), ligando direto ao status SRS do usuário.

---

## Verificação do Setor

```bash
go test -v -race ./internal/domain/... ./internal/srs/... ./internal/dictionary/... ./internal/localdb/...
```
Se alterar `internal/srs`, execute também `make wasm` para manter `apps/pwa/wasm/fsrs.wasm` sincronizado.
