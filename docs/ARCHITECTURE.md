# Arquitetura do Sistema — Mandarim Lab

Este documento descreve a arquitetura de referência dos 4 pilares do **Mandarim Lab**, as fronteiras de responsabilidade e as decisões técnicas sobre segmentação lexical, áudio e sincronização com o Supabase.

---

## 1. Visão Geral (Topologia dos 4 Pilares)

```mermaid
flowchart TD
    subgraph DataSources["Fontes Lexicais Locais (Offline ETL)"]
        APKG["Anki .apkg (New HSK 2025)\nSQLite v21b + Zstd + 10.901 MP3s"]
        CEDICT["CC-CEDICT\n(~120k entradas)"]
        MMAH["Make Me a Hanzi\n(Radicais, Decomposição & Traços SVG)"]
    end

    subgraph GoBackend["Monorepo Go (Core & Servidores)"]
        IMP["cmd/importer\n(CLI de Ingestão & Storage)"]
        API["cmd/api\n(HTTP Server: API JSON + Web Templ/HTMX + Preview /pwa/)"]
        DOM["internal/domain (Entidades, Rules & Ports) + internal/srs (FSRS 6)"]
        LDB["internal/localdb\n(SQLite WAL Local-First + SyncWorker)"]
        DICT["internal/dictionary\n(Trie/DAG Segmenter + Lookup)"]
    end

    subgraph Supabase["Supabase Backend-as-a-Service"]
        PG[("PostgreSQL\n(pgxpool + RLS)")]
        AUTH["Supabase Auth\n(JWT Validation)"]
        STOR["Supabase Storage\n(Bucket: mandarim-audio/*.mp3)"]
    end

    subgraph Clients["Interfaces de Estudo & Mineração (Multi-Device Sync via Supabase)"]
        WEB["1. Web SRS (Templ + HTMX)\nRevisão FSRS, Áudio, Tons, Radicais & Sósias"]
        EXT["2. Browser Extension (MV3 - Brave/Chrome)\nPopup Shadow DOM 3 Camadas + Modo Raio-X"]
        MOB["3. Mobile PWA Unificado (apps/pwa/ - GitHub Pages)\nGo FSRS WASM + IndexedDB + Supabase Direto"]
        GAME["4. Futuro Pleco Desktop & Game Translator\nScreen Capture + OCR + Tradutor Plugável (domain.Translator)"]
    end

    APKG --> IMP
    CEDICT --> IMP
    MMAH --> IMP

    IMP -->|"Batch Copy / Upsert"| PG
    IMP -->|"Upload concorrente idempotente"| STOR

    API --> DOM
    API --> DICT
    API <-->|"pgx/v5"| PG
    API -->|"Valida JWT"| AUTH
    API -->|"URLs assinadas/públicas"| STOR

    WEB <-->|"HTML Fragments (HTMX)"| API
    EXT <-->|"REST JSON (/api/v1/*) + Cache IndexedDB"| API
    GAME <-->|" Core Go direto ou REST local "| API
```

---

## 2. Detalhamento dos 4 Pilares

### Pilar 1: Core & Backend em Go (`cmd/api`, `cmd/importer`, `internal/`)
- **Monólito Modular Enxuto**: um único binário `cmd/api` serve tanto as páginas HTML/fragmentos HTMX do estudo web quanto os endpoints JSON (`/api/v1/*`) consumidos pela extensão MV3 e pelo preview local do PWA em `/pwa/` (`/mobile` redireciona para `/pwa/`).
- **Regras & Portas Puras (`internal/domain`)**:
  - `rules.go` centraliza normalização de `UserSettings`, validação estrita de Hanzi/Sósias, sanitização de facetas, cálculo de streak e `SafeAudioStorageKey`.
  - `ports.go` define contratos extensíveis para futuras evoluções sem acoplamento (ex.: `domain.Translator` para tradução plugável local ou via API).
- **Camada Local-First Modular (`internal/localdb`)**:
  - Dividida por responsabilidade em `schema.go`, `store_catalog.go`, `store_srs.go`, `store_mining.go`, `store_enrich.go`, `sync_mirror.go` e `sync_worker.go` (SQLite WAL + outbox transacional).
- **Conexão com Supabase (`internal/supabase`)**:
  - Pool nativo `pgxpool` com SQL explícito, Auth JWT e Storage (`mandarim-audio`) compatível com chaves seguras ASCII (`domain.SafeAudioStorageKey`).
- **Motor FSRS (`internal/srs`)**:
  - Implementação Go pura do **FSRS 6** com 21 pesos em `user_settings.fsrs_weights`, compilada para o servidor e para WebAssembly (`cmd/wasm` → `apps/pwa/wasm/fsrs.wasm`). O estado salvo alimenta o novo cálculo na próxima nota.

### Pilar 2: Frontend Web SRS em Go (`web/`)
- **Templ + HTMX**:
  - Fluxo de revisão ultra-rápido: ao abrir `/study`, o servidor entrega o card atual pré-renderizado e já faz `<link rel="preload" as="audio">` do `.mp3`.
  - Virar o card e responder (`1`, `2`, `3`, `4`) dispara `hx-post="/study/cards/{id}/review"` trocando apenas o container `#study-stage` em poucos milissegundos, sem SPA bundle.
- **Recursos específicos para Mandarim**:
  - Renderização automática de sílabas de Pinyin coloridas por tom (`--tone-1` a `--tone-5`).
  - Painel expansível sob demanda (`hx-get="/web/hanzi/{char}/drawer"`), **Atlas de Radicais (`/radicals`)** e card **Não Confunda!** para sósias visuais/fonéticos.

### Pilar 3: Extensão de Navegador MV3 (`apps/extension/`)
- **Arquitetura Modular Leve (Zero Framework / Zero Bundler)**:
  - `src/text_utils.js`: helpers puros de detecção CJK, extração de sentença e badge SRS.
  - `src/popup_view.js`: renderização em **Shadow DOM** isolado do popup 3 camadas (Hanzi → Palavra → PoS), áudio, traços SVG, sósias e exemplo Tatoeba `i+1`.
  - `src/xray.js`: classificadores puros + motor DOM do **Modo Raio-X** (coloração por Função Gramatical ou Progresso SRS + legenda flutuante).
  - `src/content.js` & `src/background.js`: coordenador leve de hover/clique, cache local e comunicação segura com `localhost:18760`.

### Pilar 4: PWA Unificado (`apps/pwa/`) & Game HUD Linux (`apps/game-translator/`)
- **PWA Offline Standalone em ES Modules Nativo (`apps/pwa/js/`)**:
  - Organizado sem bundler em `config.js`, `idb.js`, `fsrs.js` (Go WASM), `supabase.js` (Auth + PostgREST RPC + cache de áudio via Service Worker `sw.js`) e `app.js`.
- **Language Reactor para Jogos no Linux (`cmd/game-translator` + `internal/gametranslator` + `apps/game-translator/`)**:
  - Binário [`mandarim-hud`](file:///mnt/Jogos/Mandarim%20Lab/cmd/game-translator/main.go) com suporte a wrapper estilo MangoHud (`mandarim-hud %command%`) e modo avulso (`--standalone`), conectado exclusivamente ao SQLite local `data/local/mandarim.db` (zero tráfego de nuvem durante a gameplay).
  - Motor híbrido Wayland (`grim` + `slurp` + frame-diff em Go) e camada visual transparente `gtk-layer-shell` + `webkit2gtk-4.1` com popup 3 camadas, cores Raio-X e mineração `source_type = 'game_ocr'`.
  - Sidecar Python isolado para `RapidOCR` e **CTranslate2** (`internal/translator`), com espaço reservado em `domain.Translator` para provedores Cloud API futuros.

---

## 3. Pipeline Lexical "Hanzi-First" & Onde Roda o Segmentador

Para respeitar o princípio **Hanzi antes de Palavra**, todo lookup ou análise de frase em `internal/dictionary` retorna uma estrutura hierárquica de 3 níveis:

```text
Texto Bruto ("中国企业发展很快")
  └── Tokens Segmentados (Trie/DAG)
        ├── Token: "企业"
        │     ├── [1] Hanzi Constituintes:
        │     │     ├── '企' (radical 人, significado atômico, status SRS do Hanzi)
        │     │     └── '业' (radical 一, significado atômico, status SRS do Hanzi)
        │     ├── [2] Palavra: "企业" (Trad: 企業 | Pinyin: qǐyè | Significado: company/enterprise)
        │     └── [3] Tipo de Palavra (PoS): ["名" (Substantivo)]
```

### Motor de Agendamento & Gating Hanzi-First (`internal/srs`)
- Os cards FSRS são polimórficos (`subject_type = 'hanzi'` ou `subject_type = 'vocab'`).
- Na fila diária de novos itens (`enforce_hanzi_first_gate = true`):
  1. O sistema prioriza apresentar os **cards de Hanzi** fundamentais ainda não aprendidos.
  2. Uma **palavra composta** (`vocab_items`) fica elegível na fila automática de novos cards assim que todos os seus `hanzi` em `vocab_hanzi_map` já tiverem sido estudados (`reps > 0` e `stability >= hanzi_unlock_min_stability`), evitando tentar memorizar palavras inteiras cujos blocos visuais ainda são desconhecidos.
  3. Se o usuário clicar manualmente em `+ Card Hanzi` ou `+ Card Palavra` na extensão web, o item escolhido é criado sob demanda respeitando sua escolha explícita (podendo inclusive enfileirar automaticamente os Hanzi faltantes daquela palavra!).

### Estratégia de Execução (Servidor RAM + Cache na Extensão)

1. **No Servidor Go (`cmd/api`) — Carregado em Memória RAM no Boot**:
   - O CC-CEDICT inteiro (~120 mil entradas) ocupa apenas ~15–25 MB em uma Trie compacta em Go.
   - No startup do `cmd/api`, o servidor carrega a Trie em memória (a partir do banco ou arquivo local), oferecendo segmentação de frases inteiras e lookup em **sub-milissegundo (< 0.2 ms)** sem bater no Postgres a cada hover.
   - Endpoints como `GET /api/v1/dictionary/lookup?text=...` e `POST /api/v1/dictionary/segment` servem tanto o Web SRS, quanto o Game Translator Linux e a Extensão MV3.
2. **Na Extensão de Navegador (`apps/extension/`) — Cache Local + Sync Incremental**:
   - **Fase Inicial (M4.1)**: a extensão consulta `http://localhost:18760/api/v1/dictionary/lookup` (ou a instância publicada) com cache LRU no memória/IndexedDB do Service Worker + sincroniza um mapa compacto `Map<simplified, card_state>` (~200 KB) das palavras conhecidas/em estudo do usuário para fazer o *Known-Word Highlighting* instantâneo na página inteira sem N chamadas HTTP.
   - **Evolução Offline Opcional (M4.2)**: como `internal/dictionary` em Go é puro (sem CGO), ele pode ser compilado diretamente para `dictionary.wasm` (ou exportar um snapshot JSON compacto para IndexedDB) permitindo hover popup 100% offline dentro do Service Worker da extensão.

---

## 4. Sincronização Multi-Dispositivo, Áudio Portável & Futuro App Mobile

Como o **Supabase Cloud** é o hub central para sincronizar **PC Principal, outros Computadores, Extensão Brave e um futuro App Mobile**, a mídia e a identidade seguem três regras de portabilidade desde o MVP:

1. **Chave Canônica de Áudio (`audio_storage_key`) + Hashing Seguro**:
   - O banco e o disco local preservam o nome lógico (ex.: `cmn/cmn-发展.mp3`), enquanto no **Supabase Storage** chaves não-ASCII são mapeadas deterministicamente para `cmn/<sha256_24>.mp3` via `domain.SafeAudioStorageKey` e `public.safe_audio_storage_key(TEXT)`.
2. **Resolução Local-First + Pacote Único de Áudio (`Audio Pack Bundle`)**:
   - **No PC Local**: os `10.901` `.mp3` (`~42 MB`) ficam extraídos em `data/media/` para resposta em `< 1 ms` offline; se um áudio novo (ex.: frase minerada em outro dispositivo) não estiver no disco local, o Go busca automaticamente no Supabase Storage e faz cache local.
   - **No Supabase Storage (Para Celular / Novo PC em Qualquer Lugar)**: além de suportar arquivos individuais (`mandarim-audio/cmn/*.mp3`) para streaming sob demanda, o `cmd/importer` poderá publicar um **pacote único compactado (`mandarim-audio-hsk-v1.zip` / `.tar.zst`, ~38 MB)** no Storage/Release. Assim, quando você instalar o futuro **App Mobile** ou abrir o programa em outro computador, ele baixa **1 único arquivo de 38 MB** uma vez (em segundos) em vez de abrir 10.901 conexões HTTP pequenas!
3. **Identidade Compatível com `auth.users` Desde o Dia 1**:
   - No MVP local (`AUTH_MODE=local_single_user`), usamos o UUID real do seu usuário em `auth.users` do Supabase (`LOCAL_USER_ID` no `.env`). Dessa forma, todo card estudado localmente já fica salvo na sua conta real na nuvem, pronto para sincronizar com o celular sem migração de dados.
4. **Compatibilidade Brave / Chromium na Extensão MV3**:
   - `content.js` renderiza o popup em **Shadow DOM** isolado e nunca faz `fetch` direto para `http://localhost:18760` a partir de páginas `https://` (evitando bloqueio do **Brave Shields** e Mixed Content). Toda chamada passa via `chrome.runtime.sendMessage` pelo Service Worker `background.js`.

---

## 5. Estratégia do Leitor `.apkg` (`internal/anki`)

Com base na auditoria real do arquivo `Anki Xiehanzi - New HSK (2025).apkg`, o pacote `internal/anki` suportará nativamente o **formato moderno Anki v21b** em Go puro:
1. Abre o `.apkg` via `archive/zip` da stdlib.
2. Detecta `collection.anki21b` (prioritário sobre o stub `collection.anki2`) e descomprime via `github.com/klauspost/compress/zstd` (Go puro, sem CGO).
3. Lê o banco SQLite extraído registrando collation case-insensitive compatível com `unicase` do Anki.
4. Decodifica o arquivo `media` (comprimido em `zstd` contendo mensagens Protobuf `MediaEntry { filename, size, sha1 }`) e descomprime cada arquivo numérico (`0` .. `10908`, também comprimidos em `zstd`) para obter os `.mp3` originais (`cmn-*.mp3`).
