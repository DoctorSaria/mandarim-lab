---
name: mlab-games-hud
description: >-
  Setor especialista em Jogos, Game Translator HUD (mandarim-hud), OCR/CTranslate2
  offline em jogos Linux/Wayland, troubleshooting de jogos específicos (como Arknights: Endfield,
  Overwatch, gachas, RPGs/VNs) e mini-jogos ativos (/games), incluindo biblioteca e treino de
  frases/voicelines de personagens de jogos (ex.: Endfield, Mei, Anran). Use sempre que a tarefa
  envolver mandarim-hud, overlay de jogos, captura Wayland, sidecar OCR/CT2, problemas em um jogo
  específico, perfis de jogo ou modos de jogo ativo em /games.
---

# Setor: Games & Game HUD (`mlab-games-hud`)

Esta skill governa todo o ecossistema de **jogos** do Mandarim Lab:
1. **Mandarim HUD (`mandarim-hud`)**: overlay Wayland transparente estilo *Language Reactor para Jogos* (captura de tela + OCR + tradução offline + popup 3 camadas + mineração `game_ocr`).
2. **Troubleshooting & Perfis por Jogo**: ajustes para anti-cheat, Proton/Wine/Steam/Lutris, fontes estilizadas, resolução/multi-monitor e layout de legendas por jogo específico.
3. **Jogos Ativos (`/games`) & Voicelines de Jogos**: motor determinístico em Go (`internal/games`) e expansão para biblioteca/treino de falas reais de personagens de jogos.

---

## Mapa de Arquivos do Setor

| Responsabilidade | Caminhos |
| :--- | :--- |
| Entrypoint `mandarim-hud` (wrapper & `--standalone` & `ctl`) | `cmd/game-translator/main.go`, `proc_linux.go`, `proc_other.go` |
| Motor HUD (captura, frame-diff, perfis, hub WS, hotkeys) | `internal/gametranslator/{capture,clipboard,config,hub,profile,hotkeys_linux}.go` |
| UI do Overlay & Painel de Controle ao Vivo (`:18765`) | `internal/gametranslator/ui/{index.html,control.html,overlay.css,overlay.js}` |
| Overlay Wayland (`gtk-layer-shell` + `webkit2gtk-4.1`) | `apps/game-translator/overlay/overlay.py` |
| Sidecar Python Isolado (`RapidOCR` + `CTranslate2`, `:18766`) | `apps/game-translator/sidecar/{worker.py,download_models.py}`, `apps/game-translator/setup.sh` |
| Editor Web de Perfis HUD (`/game-hud`) | `web/templates/game_hud.templ`, `cmd/api/handlers_web.go` |
| Tradutor Plugável (`domain.Translator` + CT2 + slot Cloud) | `internal/translator/translator.go` |
| Motor de Mini-Jogos Ativos (`/games` e `/api/v1/games/session`) | `internal/games/generator.go`, `cmd/api/handlers_games.go`, `web/templates/games.templ`, `web/static/js/games.js` |
| Documentação & Playbook por Jogo | `apps/game-translator/README.md`, [`references/game-profiles-playbook.md`](./references/game-profiles-playbook.md) |

---

## Regras Inegociáveis do Setor

1. **Zero Rede Durante Gameplay (Offline-First)**:
   - `mandarim-hud` lê e grava exclusivamente no SQLite local `data/local/mandarim.db` (`source_type = 'game_ocr'`, enfileirando em `sync_outbox`).
   - Nunca faça chamadas diretas ao Supabase durante o jogo; o sync acontece quando `./bin/api` estiver ativo fora do jogo.
2. **Segurança Anti-Cheat Primeiro**:
   - Para jogos competitivos ou com anti-cheat restritivo (ex.: *Overwatch*, gachas com kernel/user-mode AC como *Arknights: Endfield*), **jamais** injete bibliotecas no processo do jogo nem recomende wrappers invasivos.
   - Prefira sempre `--standalone` + `evdev` desligado + atalhos do compositor (COSMIC) chamando `mandarim-hud ctl <comando>` (ex.: `capture-full`, `capture`, `toggle-visible`).
3. **Python Estritamente Isolado**:
   - Python é permitido **apenas** em `apps/game-translator/` (`.venv` isolada para `RapidOCR`, `CTranslate2` e `gtk-layer-shell`/`webkit2gtk`).
   - Toda lógica de dicionário, segmentação 3 camadas, perfis, hub HTTP/WS e geração de mini-jogos permanece em **Go**.
4. **Filosofia Hanzi-First em Jogos**:
   - Toda palavra minerada de uma tela de jogo ou de uma voiceline de personagem deve decompor nos **Hanzi constituintes** e respeitar `enforce_hanzi_first_gate`.

---

## Fluxos de Trabalho do Setor

### A. Resolver Problema em um Jogo Específico
Antes de propor mudanças no código, consulte [`references/game-profiles-playbook.md`](./references/game-profiles-playbook.md) e siga este diagnóstico:
1. **Identifique o ambiente do jogo**:
   - Rodando via Steam/Proton, Lutris, Heroic ou nativo?
   - Modo de janela: *Borderless Fullscreen* (ideal para `gtk-layer-shell` + `grim`) ou *Fullscreen Exclusivo*?
   - Possui anti-cheat sensível? (Se sim, manter `--standalone`, sem wrapper `%command%` e sem `evdev`).
2. **Classifique a falha**:
   - **Overlay não aparece / rouba foco**: verificar `layer-shell` (`TOP`/`OVERLAY`), `cairo.Region()` *click-through* em `overlay.py`, e monitor alvo no perfil.
   - **OCR lê mal ou corta caracteres**: verificar contraste/borda da fonte do jogo, resolução de captura do `grim`, região marcada (`slurp`), pré-processamento de imagem no `worker.py` (upscale, contraste, limiar) e idioma do modelo RapidOCR.
   - **Tradução lenta ou caixas AR acumulando**: ajustar frame-diff / intervalo de polling, TTL automático no modo `inplace` e cache persistente CT2 no SQLite.
   - **Termos de lore / nomes próprios errados**: usar glossário/override por perfil de jogo (mapeamento termo do jogo → leitura/tradução antes do CT2).
3. **Registre a solução como perfil reutilizável**:
   - Salvar ajustes específicos no perfil nomeado em `data/local/game_hud_config.json` (`-p <nome-do-jogo>`) e documentar o aprendizado em [`references/game-profiles-playbook.md`](./references/game-profiles-playbook.md).

### B. Evoluir Mini-Jogos Ativos (`/games`) e Biblioteca de Voicelines de Jogos
O modo principal ativo na UI `/games` é `journey` (**Jornada Progressiva de Frases** em `internal/games/journey.go` + `pinyin_match.go`):
- Combina **Montagem com distratores**, **Completar Lacuna (Cloze)** e **Digitação em Mandarim** (Hanzi ou Pinyin numerado `1–5` com leitura contextual da palavra, *tone sandhi* de `一`/`不`/3º tom e *erhua* `儿` no padrão **Mainland China / Putonghua**).
- Prioriza interface e enunciados em **PT-BR**, usando livremente frases em **EN** para ampliar variedade `i+1`, com histórico local anti-repetição (`game_sentence_progress`), frases adicionadas da internet (`custom_game_sentences`) e mineração em 1 clique direto na frase.
- Os modos `audio_confusables` e `radical_sprint` permanecem **guardados no backend** (`internal/games/generator.go` e `/api/v1/games/session`), ocultos da UI `/games` até futura retomada.
- **Futuro Módulo Dedicado — Mandarim RPG (`/rpg`)**: experiência de RPG separada da aba `/games`, com cenários contextualizados, inimigos criados por IA e sistema de combate onde palavras e frases em mandarim substituem golpes/habilidades, integrado ao FSRS do usuário.

Ao implementar o futuro módulo de **Voicelines & Frases de Personagens de Jogos** (ex.: *Arknights: Endfield*, *Overwatch* — Mei, Anran, etc.):
1. **Modelo de Dados (SQLite + Migração Supabase)**:
   - Armazenar `game_title`, `character_name`, `context_tag` (*ultimate*, *combate*, *diálogo*, *menu*), `chinese_text`, `pinyin`, `translation_pt`, `audio_storage_key` (áudio local curto `.mp3` gravado/importado, com fallback TTS `zh-CN`), `source_type` (`game_voiceline` ou `game_ocr`).
   - Manter compatibilidade offline-first em `internal/localdb` e chaves seguras ASCII via `domain.SafeAudioStorageKey`.
2. **Modos de Treino no `internal/games`**:
   - Reaproveitar `GameSession` / `GameQuestion` com filtro opcional por `game_title` e `character_name`.
   - Suportar submodos: **Escuta de Voiceline → Montar Frase (chips)**, **Escuta → Escolher Tradução/Personagem** e **Destravar Hanzi da Fala para o FSRS**.
3. **Higiene de Mídia**:
   - Áudios gravados/importados pelo usuário ficam em `data/media/games/...` (nunca versionados no Git).

---

## Verificação do Setor

Sempre que alterar código deste setor, execute:
```bash
go test -v -race ./internal/gametranslator/... ./internal/games/... ./internal/translator/... ./cmd/game-translator/...
make build
```
Se alterar `apps/game-translator/sidecar/worker.py` ou `overlay/overlay.py`, valide também a sintaxe Python com a `.venv` isolada:
```bash
apps/game-translator/.venv/bin/python -m py_compile apps/game-translator/sidecar/worker.py apps/game-translator/overlay/overlay.py
```
