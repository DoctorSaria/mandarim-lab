# Roadmap de Desenvolvimento — Mandarim Lab (`docs/ROADMAP.md`)

O projeto está organizado para entregar primeiro um **MVP v0.1 Completo e Usável Diariamente** (Banco no Supabase Cloud + Plugin Brave funcionando em qualquer site + Web SRS estilo Anki com filosofia *Hanzi-First*), antes do primeiro marco de release/commit, e depois expandir para multi-dispositivo/mobile e tradutor de jogos.

---

## [x] Fase 0 — Auditoria, Arquitetura & Scaffolding (Concluída)
- [x] Auditoria das ferramentas locais (`go 1.27`, `templ v0.3`, `supabase v3.5`, `zstd`, `sqlite3`).
- [x] Inspeção profunda de `Anki Xiehanzi - New HSK (2025).apkg` (`collection.anki21b`, 11.073 itens HSK 1–9, 10.901 áudios `.mp3`).
- [x] Estrutura do monorepo Go + governança (`AGENTS.md`, `CLAUDE.md`) + modelagem SQL **Hanzi-First** (`supabase/migrations/0001_initial_schema.sql`).

---

## MVP v0.1 — Ecossistema Local Completo (Supabase Cloud + Brave Plugin + Web SRS)

### [x] Bloco A — Banco Supabase & Importador Unificado (`cmd/importer`) — Concluído
**Objetivo**: Popular o Supabase Cloud com o combo lexical completo (**`.apkg` New HSK + CC-CEDICT ~122k palavras + Make Me a Hanzi ~9.5k caracteres**) e extrair os `10.901` áudios `.mp3` para `data/media/` (com suporte a empacotamento/upload para o Supabase Storage).
- [x] Conexão `pgxpool` e aplicação/validação de `0001_initial_schema.sql` em `internal/supabase`.
- [x] Utilitário de download automático (`cmd/importer download` / `make download-dicts`) para baixar **CC-CEDICT** (`cedict_ts.u8.gz`) e **Make Me a Hanzi** (`dictionary.txt` + `graphics.txt`) em `data/raw/`.
- [x] Leitor Go puro do `.apkg` v21b em `internal/anki` (`modernc.org/sqlite` + `klauspost/compress/zstd` + parser Protobuf de `media`), extraindo os `10.901` `.mp3` para `data/media/cmn/`.
- [x] Ingestão cruzada **Hanzi-First**:
  1. Popula `hanzi` (9.574 caracteres com radical, decomposição IDS, traços SVG, leituras, significados e áudio dos monossílabos do `.apkg`).
  2. Popula `vocab_items` (10.943), `vocab_hanzi_map` (21.645) e `hsk_syllabus_entries` (11.073 itens HSK com `PoS` curado e `audio_storage_key` portável).
  3. Popula `cedict_entries` (125.557 entradas com conversão Pinyin e inferência básica de classe gramatical `pos_tags`).
- [x] Criação/vínculo automático do usuário principal em `user_settings` (`LOCAL_USER_ID` sincronizado com `auth.users` do Supabase) sem pré-criar 44 mil cards.
- [x] Testes unitários orientados a tabela para os parsers (`.apkg`, CC-CEDICT, Make Me a Hanzi e Pinyin).

### [x] Bloco B — Motor Lexical "3 Camadas" & API (`internal/dictionary` + `cmd/api`) — Concluído
**Objetivo**: Responder em `< 1 ms` a qualquer consulta de leitura, separando **1º Hanzi → 2º Palavra → 3º Tipo de Palavra (PoS)**.
- [x] Carregamento da Trie dual-script (Simplificado + Tradicional, 198.904 termos indexados) em memória RAM no startup do `cmd/api` + servidor local-first de áudio (`GET /media/{path...}` com fallback para Supabase Storage).
- [x] Endpoint `POST /api/v1/analyze`: recebe trecho chinês + posição do cursor e retorna:
  - **Camada 1 (`hanzi`)**: cada caractere individual da palavra/cursor, radical, decomposição, significado atômico e estado atual do card FSRS do usuário.
  - **Camada 2 (`word`)**: palavra composta segmentada no contexto, Tradicional, Pinyin colorido por tom, definições (HSK + CEDICT) e URL de áudio.
  - **Camada 3 (`pos`)**: classe gramatical (`PoS` oficial do HSK ou inferida do CEDICT, com rótulo legível ex.: `动 · Verbo`).
- [x] Endpoints de Mineração em 1 Clique:
  - `POST /api/v1/cards/mine-hanzi` (cria/ativa card FSRS do Hanzi isolado).
  - `POST /api/v1/cards/mine-vocab` (salva palavra + frase de contexto + URL de origem e, se `enforce_hanzi_first_gate = true`, já enfileira automaticamente qualquer Hanzi desconhecido daquela palavra!).
- [x] Endpoint `GET /api/v1/user/known-map` para o plugin destacar caracteres/palavras conhecidas na página e `GET /api/v1/hanzi/{char}` para traços SVG e palavras relacionadas.

### [x] Bloco C — Extensão Chromium / Brave (`apps/extension/`) — Concluído
**Objetivo**: Leitura assistida fluida no **Brave** em qualquer site chinês.
- [x] Ponte `content.js <-> background.js (Service Worker) <-> localhost:8080` imune a bloqueios do **Brave Shields** e CORS (incluindo cache LRU para análises, áudio `.mp3` em Base64 e `known-map`).
- [x] Detecção precisa do caractere e frase completa sob o cursor do mouse (conversão UTF-16 → rune offset com testes unitários em Node).
- [x] Popup flutuante isolado em **Shadow DOM** exibindo claramente as **3 camadas** (tiles dos Hanzi individuais + traços SVG sob demanda + Palavra com tons + Tipo de Palavra), áudio `.mp3` em 1 clique e botões **`+ Card Hanzi`** / **`+ Card Palavra + Frase`**.
- [x] Popup de controle no ícone da extensão (ligar/desligar hover via `Alt+Shift+M`, exigir `Shift`, mostrar Zhuyin, toggle de destaque visual na página e status ao vivo do servidor Go) + `test-page.html`.

### [x] Bloco D — Estudo Web SRS "Estilo Anki Hanzi-First" (`internal/srs` + `web/`) — Concluído
**Objetivo**: Substituir o uso diário do Anki para Mandarim com agendamento FSRS v5 e foco em Hanzi antes de Palavra.
- [x] Motor **FSRS v5** completo e testado em `internal/srs` (`1=Again`, `2=Hard`, `3=Good`, `4=Easy`).
- [x] Fila inteligente **Hanzi-First**: prioriza Hanzi novos/em revisão e destrava palavras compostas automaticamente conforme seus Hanzi atingem estabilidade mínima.
- [x] Interface Web rápida em **Go + Templ + HTMX** (`http://localhost:8080`):
  - **Dashboard Principal**: contadores *Novos / Aprendendo / Revisar Hoje* (separados por Hanzi e Palavras) + botão para destravar lotes do currículo (ex.: *Destravar Hanzi & Palavras do HSK 1*).
  - **Sessão de Revisão**: atalhos de teclado (`Espaço`, `1–4`, `R` áudio), layout específico para **Card de Hanzi** (traços SVG animados/estáticos, radical, decomposição, palavras exemplo) e **Card de Palavra** (frase minerada do Brave, tons coloridos, PoS, áudio e decomposição clicável dos Hanzi).
  - **Explorador de Coleção**: busca rápida nos seus cards, Hanzi aprendidos e progresso HSK + página de **Configurações FSRS**.

### [x] Bloco E — Super-Anki Datasets & Modo Raio-X na Extensão (`0002` + `enrich`) — Concluído
**Objetivo**: Elevar a leitura no Brave e a revisão SRS antes do primeiro commit, integrando bases abertas e separação visual de palavras.
- [x] **Modo Raio-X na Extensão Brave (`apps/extension/`)**:
  - Segmentação em lote (`POST /api/v1/dictionary/segment-batch`) que separa visualmente as palavras chinesas na página e as colore por **Função Gramatical** (*Pronome/Sujeito*, *Verbo*, *Partícula/Estrutura*, *Substantivo*, *Adjetivo/Advérbio*, *Numeral/Classificador*) ou por **Progresso SRS** (*Dominado*, *Aprendendo*, *Na fila*, *Hanzi parcial*).
  - Pílula flutuante colapsável no canto inferior direito mostrando a `% de Hanzi conhecidos na página` e troca de modo em 1 clique.
- [x] **Atlas dos 214 Radicais de Kangxi em PT-BR (`/radicals`)**:
  - Busca instantânea HTMX por radical/variante (`水`/`氵`, `手`/`扌`), Pinyin ou significado em português (*água*, *mão*, *coração*), filtro por número de traços (`1–17`), inspeção de traços SVG e botão para destravar lotes de Hanzi por radical.
- [x] **Sistema "Não Confunda!" (`hanzi_confusables`)**:
  - Base curada em português de caracteres sósias (ex.: `我/找/伐/钱`, `买/卖`, `己/已/巳`, `晴/睛/请/清/情`) exibida tanto no verso dos cards de estudo quanto no popup da extensão Brave, mais formulário rápido **"+ Confundi com este"** durante a revisão.
- [x] **Frases Reais `i+1` do Tatoeba (`corpus_sentences`, `cmn → por / eng`)**:
  - Download e cruzamento em Go puro (`./bin/importer enrich`) de frases em mandarim do Tatoeba com traduções em **Português** e Inglês, Pinyin automático, índice GIN em `hanzi_chars` e ranqueamento `i+1` personalizado conforme os Hanzi já estudados pelo usuário.

### [x] Bloco F — Offline-First no PC (`SQLite + Sync`) & App Android PWA (`Go FSRS WASM`) — Concluído
**Objetivo**: Permitir estudo, leitura e mineração instantâneos no PC mesmo sem internet e levar o estudo offline real para o Android sem reescrever o motor FSRS.
- [x] **Camada Local-First (`internal/localdb`)**:
  - Banco SQLite WAL em `data/local/mandarim.db` (populado por `./bin/importer sync-local` ou automaticamente na 1ª execução) com índice invertido `corpus_sentence_hanzi` para consultas `i+1` offline.
  - Gravações atômicas com fila `sync_outbox` + `SyncWorker` bidirecional em segundo plano com o Supabase Cloud e selo ao vivo na barra superior (`Sincronizado` / `Offline · N pendentes`).
- [x] **Motor FSRS v5 em WebAssembly (`cmd/wasm`)**:
  - Compilação direta de `internal/srs` para `web/static/wasm/fsrs.wasm` (`GOOS=js GOARCH=wasm`), expondo `MandarimFSRS.preview` e `MandarimFSRS.review` para o navegador.
- [x] **App Android PWA Offline (`/mobile`)**:
  - `manifest.webmanifest`, ícones PWA (`192px` / `512px`) e Service Worker (`sw.js`) com cache de shell + cache local de áudios `.mp3`.
  - Interface móvel em `mobile.templ` + `mobile_offline.js` persistindo cards no **IndexedDB**, baixando pacotes de áudio/cards para modo avião e sincronizando revisões idempotentemente (`POST /api/v1/mobile/sync-reviews`).

### [x] Bloco G — PWA Unificado (`apps/pwa/` + Supabase Direto) & Higienização Pré-Commit — Concluído
**Objetivo**: Consolidar uma única experiência mobile standalone em `apps/pwa/` (GitHub Pages + Supabase Cloud direto) e preparar a arquitetura para expansão futura sem dívidas técnicas.
- [x] **Migrações `0003_supabase_direct_pwa.sql` e `0004_safe_audio_keys.sql`**: `GRANT`s explícitos na Data API para `authenticated`, criação do bucket `mandarim-audio`, 4 RPCs `SECURITY INVOKER` (`get_mobile_offline_bundle`, `sync_mobile_reviews`, `unlock_mobile_hsk_batch`, `add_mobile_confusable`) e função determinística `safe_audio_storage_key` compatível com o Storage.
- [x] **Uploader de Áudio (`./bin/importer upload-audio`)**: envio paralelo em Go para o Supabase Storage com cache retomável e filtros `-only-cards` e `-hsk-max`.
- [x] **PWA Standalone Unificado (`apps/pwa/`) + GitHub Actions (`.github/workflows/deploy-pages.yml`)**: ES Modules nativos (`apps/pwa/js/{config,idb,fsrs,supabase,app}.js`), `fsrs.wasm`, IndexedDB, cache offline de `.mp3`, fallback `speechSynthesis` (`zh-CN`), destrave HSK direto no celular, suporte `#setup=` e preview local em `/pwa/` (`/mobile` redireciona via `302` para `/pwa/`).
- [x] **Refatoração Arquitetural Pré-Commit**:
  - Regras e validadores de domínio centralizados em `internal/domain/rules.go` + contrato extensível `domain.Translator` em `internal/domain/ports.go`.
  - Camada SQLite modularizada em `internal/localdb/{store_catalog,store_srs,store_mining,store_enrich,sync_mirror,sync_worker}.go` com interfaces compostas em `cmd/api/store.go`.
  - Extensão MV3 modularizada em `apps/extension/src/{text_utils,popup_view,xray,content}.js` com suíte `node --test`.

*(Marco de revisão geral pronto para o primeiro `git commit` e futuras extensões: Tradutor Plugável `domain.Translator`, Modo Games e Pleco Desktop!)*

---

## Evoluções Pós-MVP

### [ ] Milestone 2 — Cloud Media Pack, Auth UI Completa & Sync Remoto
- [ ] Comando `cmd/importer upload-audio` gerando tanto os `.mp3` no Supabase Storage quanto o bundle único `mandarim-audio-hsk-v1.zip` para download rápido em novos dispositivos.
- [ ] Tela de Login Supabase Auth JWT na Web e na Extensão Brave para uso contra servidor remoto além de `localhost`.

### [ ] Milestone 3 — App Mobile Sincronizado (Android / iOS)
- [ ] Aplicativo mobile consumindo o mesmo banco/FSRS no Supabase + download único do `Audio Pack` para revisão 100% offline no celular.

### [x] Milestone 4 (Fase 1) — Language Reactor para Jogos (`mandarim-hud`) & Tradutor Plugável — Concluído
- [x] **Tradutor Plugável (`internal/translator`)**: roteador implementando `domain.Translator` com cache limitado, endpoints `/api/v1/translate` e `/api/v1/translate/status`, cliente para sidecar local **CTranslate2** (padrão `zh → en` com `opus-mt-zh-en` ou `nllb-600m` multilíngue) e adaptador reservado `cloud_api` + botão de tradução local na extensão Brave.
- [x] **Motor HUD Offline-First (`internal/gametranslator` + `cmd/game-translator`)**: wrapper estilo MangoHud (`mandarim-hud -p <perfil> -- %command%` na Steam/Lutris e `--standalone`), captura Wayland híbrida (`grim` + `slurp` + frame-diff), modo visual **AR em cima das palavras (`inplace`)**, gravação offline direta no `mandarim.db` (`source_type = 'game_ocr'`) sem depender do servidor principal nem da nuvem durante o jogo.
- [x] **Overlay Wayland Layer-Shell + Sidecar Isolado (`apps/game-translator/`)**: janela transparente *click-through* (`gtk-layer-shell` + `webkit2gtk-4.1`) com modos **Acima / Cobrir / Em cima (AR)**, perfis nomeados e editor `/game-hud` / `/control`, popup em 3 camadas, menu de cores Raio-X/idiomas e sidecar Python (`RapidOCR` + `CTranslate2`).
- [ ] **Milestone 4 (Fase 2 — Futura)**: listeners diretos para mods/hooks de jogos offline (`POST /api/subtitle`).

### [x] Bloco H — Pleco Desktop (`/dictionary`), Jogos Ativos (`/games`) & PWA Mobile Unificado — Concluído
- [x] **Pleco Desktop (`/dictionary` + `GET /api/v1/dictionary/search`)**: busca universal em RAM (Hanzi, Pinyin com/sem tons, PT/EN, radical + traços), explorador da família de palavras, sósias, frases Tatoeba `i+1`, mineração em 1 clique e **Canvas Interativo de Escrita Livre** guiado pelo Make Me a Hanzi (`web/static/js/writing_pad.js`).
- [x] **Módulo Jogos Ativos (`internal/games` + `/games`)**: Montagem de Frases (`corpus_sentences` `i+1`), Áudio & Tons contra Sósias (`hanzi_confusables`) e Sprint de Radicais Kangxi (PT-BR).
- [x] **PWA Mobile Unificado (`apps/pwa/` + Migração `0005`)**: 5 abas (*Estudar | Dicionário | Jogos | HSK | Sync*), busca híbrida (online 125k+ CC-CEDICT via RPC + pacote compacto offline HSK/SVG no IndexedDB), prática de escrita touch, mineração offline com fila `pending_mines` e os 3 mini-games offline.

### [x] Bloco I — Leitor Graduado `i+1`, Saúde FSRS, Jornada Putonghua `/games` & TTS Universal — Concluído
- [x] **Polimento Operacional (`18760` + `systemd` + Sidecar Badge)**: porta padrão `18760` unificada em todo o ecossistema (`cmd/api`, extensão MV3, docs e `scripts/install-systemd.sh` com `mlab-leve`/`mlab-full`/`mlab-off`/`mlab-status`) + indicador ao vivo `🍃 Modo Leve` / `🧠 IA Ativa` na topbar.
- [x] **Painel de Saúde FSRS no Dashboard (`/`)**: retenção 7d/30d (Hanzi vs Palavras), ritmo médio, detector de *leeches* (`lapses >= 4`) clicável direto para o Pleco/escrita, barra de maturidade, Heatmap de 16 semanas (112 dias) e Previsão de Carga de 14 dias.
- [x] **Leitor Graduado `i+1` (`/reader`)**: termômetro de compreensão, Pinyin Inteligente (`smart` / `all` / `off`), cores Raio-X, biblioteca local em SQLite (`reader_texts`) + presets, inspetor 3 camadas com tradução IA e Plano de Estudo Hanzi-First por texto.
- [x] **Jornada Progressiva de Frases (`/games`)**: substitui a UI legada por progressão sem repetição (cooldown 7d + XP/Nível), mistura Montagem com distratores, Lacuna (Cloze) e Digitação em **Mainland Putonghua** (Hanzi ou Pinyin `1–5` com *tone sandhi* e *erhua* `儿`), mineração em 1 clique na frase, frases próprias da internet e atalhos `Enter` / `R`.
- [x] **TTS Universal Híbrido (`GET /api/v1/tts`)**: serve `.mp3` nativo local → cache em disco → TTS `zh-CN` online → fallback 100% offline por concatenação de `.mp3` locais (corrigindo reprodução no desktop Linux sem motor `speechSynthesis`).

### Manutenção do Bloco I — Paridade e ciclo de vida

- [x] Estudar abre os cards de Hanzi e palavras. O menu da aba oferece **Escuta**, com agendamento e limites próprios para os áudios existentes. A prática de traços fica no Pleco.
- [x] Motor atualizado para **FSRS 6** no desktop e no PWA. A primeira avaliação após a atualização usa o estado de memória já salvo. A migração `0008` atualiza os pesos padrão para novas configurações no Supabase.

- [x] Limites diários do PWA alinhados ao estudo local. Leitor mobile separa itens na fila de termos dominados.
- [x] Biblioteca do Leitor, frases próprias e progresso dos Jogos sincronizados por conta após aplicar a migração `0006`. Frases próprias têm marcador e remoção replicada.
- [x] Captura do HUD desacoplada de OCR e tradução. Trabalho em segundo plano cancelável, traduções reaproveitadas por caixa e testes de concorrência.

### [x] Tutor AI (Gemini Isolado), Exemplos Aprovados & Extensão MV3 v0.2.0 — Concluído
- [x] **Motor Gemini Interactions API v1 (`internal/llm/gemini.go`, `tutor_prompts.go`)**: totalmente isolado do `char_ai`, usando `POST /v1/interactions` (`gemini-3.5-flash-lite` padrão, `gemini-3.1-flash-lite`, `gemini-4-hydrogen`), `thinking_level` (`minimal`/`low` em modo conciso, `medium` em modo detalhado, sem `temperature`/`top_p`/`top_k`), reconstrução contextual em fragmentos curtos e chat livre de estudo em mandarim simplificado.
- [x] **Sync PC-First (`supabase/migrations/0009_tutor_ai_sync.sql`)**: tabelas `tutor_config`, `tutor_threads`, `tutor_messages` e `user_word_examples` com RLS e RPCs `apply_tutor_sync` / `sync_mobile_tutor` / `get_mobile_tutor_state` (desktop vence conflitos; mobile/extensão preservam appends em tópicos ativos).
- [x] **Desktop Web (`/tutor` + Pleco/Leitor híbrido)**: página dedicada de tópicos e chat livre, menu inline `🤖 Tutor ▾` no overlay Pleco e no inspetor do Leitor `i+1`, e cartões de aprovação para salvar frases sugeridas como `🤖 Exemplo IA` junto ao Tatoeba (com remoção `✕`).
- [x] **Paridade Mobile PWA (`apps/pwa/`, `SHELL_CACHE v20`)**: aba `#pane-tutor`, IndexedDB v5, Tutor inline no Pleco/Leitor mobile, exemplos `🤖 IA` nos cards de estudo e dicionário, sync PC-first e suporte a deep-link `#thread=`/`#sentence=`/`#word=`/`#lens=`.
- [x] **Extensão Chromium/Brave MV3 `v0.2.0` (`apps/extension/`)**: tokens clicáveis da frase no popup, menu inline `🤖 Tutor ▾`, pílula flutuante de seleção explícita (privacidade estrita: hover não chama IA; extração de página só ocorre após preview e confirmação manual no popup da extensão), fallback de áudio TTS/`speechSynthesis` e suporte a modo local/nuvem com abertura direta na aba Tutor.
