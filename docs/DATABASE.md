# Modelagem de Banco de Dados — Mandarim Lab (`docs/DATABASE.md`)

A modelagem inicial implementada em [`supabase/migrations/0001_initial_schema.sql`](../supabase/migrations/0001_initial_schema.sql) foi desenhada diretamente a partir da inspeção real do deck **`Anki Xiehanzi - New HSK (2025).apkg`**, combinada com suporte ao **CC-CEDICT**, **Make Me a Hanzi**, **FSRS v5** e **Sentence Mining**.

---

## 1. Descobertas Reais do `.apkg` que Guiaram o Schema

1. **Formato Interno Anki v21b (`meta = 0x08 0x03`)**:
   - `collection.anki2` possui apenas 1 nota *stub* de aviso de versão.
   - Os dados reais estão em `collection.anki21b` (SQLite comprimido com Zstandard, 34 MB aberto) e `10.909` arquivos de mídia numerados (`0`..`10908`) individualmente comprimidos com Zstandard, mapeados pelo manifesto `media` (Zstd + Protobuf).
2. **Deduplicação 4x de Notetypes (`44.292` notas → `11.073` itens do syllabus HSK)**:
   - O deck contém 4 `notetypes` com os **exatos mesmos 7 campos** (`Simplified`, `Traditional`, `Pinyin`, `Zhuyin`, `PoS`, `Meaning`, `Audio`), repetindo as mesmas `11.073` entradas 4 vezes para simular 4 tipos de cartão no Anki (`Audio`, `Meaning`, `Pinyin`, `Write`).
   - **Impacto no Schema**: Em vez de duplicar texto e HTML 4 vezes no banco como o Anki faz, armazenamos **uma única vez** o item lexical em `vocab_items` e permitimos que o usuário tenha múltiplos `cards` FSRS apontando para o mesmo `vocab_id` através do enum `card_facet` (`meaning`, `pinyin`, `audio`, `write`, `sentence`).
3. **Homógrafos e Palavras Repetidas entre Níveis do New HSK 3.0**:
   - Entre as `11.073` entradas de cada faceta, existem `10.900` `Simplified` únicos e `10.943` pares `(Simplified, Pinyin)` únicos (125 entradas aparecem em mais de um nível HSK, ex.: `和 [hé]` no HSK 1 como preposição/conjunção e no HSK 7-9 como adjetivo; `对 [duì]` no HSK 1 e HSK 4).
   - **Impacto no Schema**:
     - `vocab_items` guarda o vocábulo deduplicado por `UNIQUE (simplified, traditional, pinyin)`, consolidando `hsk_level_min` e `hsk_levels` (`SMALLINT[]`).
     - `hsk_syllabus_entries` preserva 100% das `11.073` entradas oficiais do syllabus por nível (`HSK 1` a `HSK 7-9`, onde `7` codifica a faixa `7-9`), com o `PoS` específico e a ordem original do deck.
4. **Campo `Meaning` em HTML Estruturado (Idioma: Inglês) e `revlog` Limpo**:
   - Todos os `11.073` registros possuem `Meaning` em inglês formatado em HTML (`<div class="char">...<ul><li>...</li></ul>`), frequentemente listando múltiplas leituras do caractere/palavra.
   - **Impacto no Schema**: `vocab_items` extrai as definições limpas em `meanings_en TEXT[]`, já reserva `meanings_pt TEXT[]` para traduções em português, e mantém `meaning_raw_html` como referência auditável. Como `revlog` tem `0` linhas (deck virgem), não precisamos migrar histórico legado SM-2 deste arquivo, mas `review_logs` já nasce pronto no formato FSRS v5.

---

## 2. Arquitetura Relacional "Hanzi-First" & Diagrama ERD

O schema implementa nativamente a filosofia **Hanzi → Palavra → Tipo de Palavra (PoS)**:
1. **`hanzi` é cidadão de primeira classe para o SRS**: além de guardar decomposição (`⿰亻尔`), radicais e traços SVG, possui `meanings_en/pt`, `pinyin_readings`, `zhuyin_readings`, `pos_tags`, `audio_storage_key` e `hsk_level_min` (calculado como o menor nível HSK em que o caractere aparece, seja sozinho nas `1.654` entradas de 1 caractere do `.apkg`, seja dentro de palavras compostas).
2. **`cards` Polimórficos (`card_subject_type = 'hanzi' | 'vocab'`)**:
   - Uma constraint estrita `chk_card_subject_target` garante que cada card FSRS pertence ou a um **Hanzi individual** (`hanzi_literal`) ou a uma **Palavra** (`vocab_id`).
   - O catálogo é importado 100% na Milestone 1 **sem criar 44 mil cards de uma vez**; os cards são destravados sob demanda por nível HSK/faceta ou mineração.
3. **Gating Automático (`v_user_vocab_hanzi_progress`)**:
   - View relacional que cruza `vocab_hanzi_map` com os `cards` de `subject_type = 'hanzi'` do usuário para informar instantaneamente se todos os Hanzi de uma palavra composta já atingiram a estabilidade mínima (`user_settings.hanzi_unlock_min_stability`) para liberar o estudo da palavra.

```mermaid
erDiagram
    HANZI ||--o{ VOCAB_HANZI_MAP : "compõe em ordem"
    HANZI ||--o{ CARDS : "card atômico (subject=hanzi)"
    HANZI ||--o{ SENTENCES : "exemplificado em"
    VOCAB_ITEMS ||--o{ VOCAB_HANZI_MAP : "contém caracteres"
    VOCAB_ITEMS ||--o{ HSK_SYLLABUS_ENTRIES : "aparece no nível"
    VOCAB_ITEMS ||--o{ CARDS : "card composto (subject=vocab)"
    VOCAB_ITEMS ||--o{ SENTENCES : "exemplificado em"
    SENTENCES ||--o{ CARDS : "card de contexto"
    CARDS ||--o{ REVIEW_LOGS : "gera histórico"
    AUTH_USERS ||--|| USER_SETTINGS : "configura FSRS + Gate Hanzi-First"
    AUTH_USERS ||--o{ CARDS : "possui"
    AUTH_USERS ||--o{ SENTENCES : "minera"
    AUTH_USERS ||--o{ REVIEW_LOGS : "registra"

    HANZI {
        text literal PK
        text traditional
        text_array pinyin_readings
        text_array meanings_en
        text_array pos_tags
        text radical
        smallint stroke_count
        text decomposition
        jsonb strokes_svg
        smallint hsk_level_min
    }

    VOCAB_ITEMS {
        uuid id PK
        text simplified
        text traditional
        text pinyin
        text zhuyin
        text_array pos_tags
        text_array meanings_en
        text_array meanings_pt
        smallint hsk_level_min
        text audio_storage_key
    }

    CEDICT_ENTRIES {
        bigint id PK
        text simplified
        text traditional
        text pinyin_numbered
        text pinyin_marks
        text_array pos_tags
        text_array definitions
    }

    CARDS {
        uuid id PK
        uuid user_id FK
        card_subject_type subject_type
        text hanzi_literal FK
        uuid vocab_id FK
        uuid sentence_id FK
        card_facet facet
        fsrs_state state
        timestamptz due_at
        float8 stability
        float8 difficulty
    }

    REVIEW_LOGS {
        uuid id PK
        uuid card_id FK
        uuid user_id FK
        smallint rating
        fsrs_state state_before
        float8 stability_before
        float8 difficulty_before
        timestamptz reviewed_at
    }
```

---

## 3. Mapeamento Direto `.apkg` → PostgreSQL & Supabase Storage

| Origem no `.apkg` | Exemplo Real | Destino no Schema PostgreSQL / Storage |
| :--- | :--- | :--- |
| Nome do Subdeck (`decks.name`) | `...::HSK 3::Meaning` / `...::HSK 7-9::Audio` | `hsk_syllabus_entries.hsk_level` (`1..7`), `vocab_items.hsk_level_min` e `cards.facet` |
| `[0] Simplified` | `发展` | `vocab_items.simplified` + decomposição em `vocab_hanzi_map` (`发`, `展`) |
| `[1] Traditional` | `發展` | `vocab_items.traditional` |
| `[2] Pinyin` | `fāzhǎn` | `vocab_items.pinyin` |
| `[3] Zhuyin` | `ㄈㄚ ㄓㄢˇ` | `vocab_items.zhuyin` |
| `[4] PoS` | `动` / `形、介、（动、量）` | `hsk_syllabus_entries.pos_raw` e `vocab_items.pos_tags` (`{"动"}`) |
| `[5] Meaning` | `<div>...<ul><li>development</li><li>to develop</li></ul>` | Parse dos `<li>` para `vocab_items.meanings_en` + backup em `meaning_raw_html` |
| `[6] Audio` + arquivo Zstd `0..10908` | `[sound:cmn-发展.mp3]` (MP3 32kbps 24kHz mono) | Upload para bucket Supabase Storage (`cmn/cmn-发展.mp3`) + `vocab_items.audio_storage_key` |

---

## 4. Segurança e Row Level Security (RLS)

Todas as tabelas nascem com `ENABLE ROW LEVEL SECURITY`:
- **Catálogo Lexical (`hanzi`, `cedict_entries`, `vocab_items`, `vocab_hanzi_map`, `hsk_syllabus_entries`, `radicals`, `corpus_sentences`)**: política `SELECT` aberta para usuários autenticados (`authenticated`); escrita exclusiva pelo backend/importador Go (`service_role` ou conexão direta Postgres).
- **Dados de Estudo (`user_settings`, `sentences`, `cards`, `review_logs`, e pares pessoais em `hanzi_confusables`)**: isolamento estrito por `auth.uid() = user_id`, garantindo suporte multi-usuário seguro desde o primeiro dia caso a API ou o Supabase sejam acessados externamente.

---

## 5. Enriquecimento Pedagógico — Migração `0002_radicals_confusables_corpus.sql`

A migração [`supabase/migrations/0002_radicals_confusables_corpus.sql`](../supabase/migrations/0002_radicals_confusables_corpus.sql) adiciona três bases abertas integradas ao motor Hanzi-First (populadas via `./bin/importer enrich`):

1. **`radicals` (214 Radicais de Kangxi em PT-BR)**:
   - Chave primária `radical TEXT`, `kangxi_number SMALLINT UNIQUE (1..214)`, `variants TEXT[]` (ex.: `水` → `{"氵","氺"}`, `心` → `{"忄"}`, `手` → `{"扌"}`), `stroke_count`, `pinyin`, `name_pt` e `meaning_pt`.
   - Permite buscar Hanzi por raiz semântica ou contagem de traços no **Atlas de Radicais (`/radicals`)** e destravar lotes de Hanzi por radical diretamente no SRS.
2. **`hanzi_confusables` ("Não Confunda!" — Sósias Visuais e Fonéticos)**:
   - Armazena pares bidirecionais `(hanzi_a, hanzi_b)` com `kind` (`visual`, `phonetic`, `tone`, `user`) e `note_pt` explicando como diferenciá-los (ex.: `我` vs `找` vs `伐` vs `钱`, `买` vs `卖`, `未` vs `末`, `己` vs `已` vs `巳`).
   - Suporta tanto pares globais curados (`user_id IS NULL`) quanto confusões pessoais registradas pelo próprio usuário durante a revisão (`user_id = auth.uid()`, botão **"+ Confundi com este"** no verso do card).
3. **`corpus_sentences` (Corpus Bilíngue/Trilíngue Tatoeba `cmn → por / eng` com Ranking `i+1`)**:
   - Armazena dezenas de milhares de frases naturais em mandarim do **Tatoeba** (CC-BY 2.0 FR) com `pinyin_text` gerado automaticamente pelo motor Go, `translation_pt` (prioritária), `translation_en`, `hsk_max_level` e `hanzi_chars TEXT[]` indexado via **GIN (`idx_corpus_sentences_hanzi_gin`)**.
   - As consultas `FindIPlusOneSentences` filtram via operador `hanzi_chars @> $1::text[]` em milissegundos e ranqueiam no Go priorizando traduções em português e frases **`i+1`** (onde o usuário já conhece os demais Hanzi da frase).

---

## 6. Banco Local-First (`data/local/mandarim.db` — SQLite WAL + `sync_outbox`)

Implementado em [`internal/localdb/`](../internal/localdb/schema.go) usando `modernc.org/sqlite` em Go puro para resposta instantânea (`< 1 ms`) e funcionamento 100% offline:
- **Espelho local completo (`./bin/importer sync-local`)**: replica catálogo (`hanzi` com `strokes_svg`, `vocab_items`, `vocab_hanzi_map`, `hsk_syllabus_entries`, `radicals`, `hanzi_confusables`, `corpus_sentences`) + índice invertido **`corpus_sentence_hanzi (hanzi_char, tatoeba_id)`** para buscas `i+1` offline rápidas.
- **Fila transacional `sync_outbox` + `sync_meta`**: toda mutação local (revisão FSRS, frase minerada, destrave HSK/radical, confusão de Hanzi ou alteração de `user_settings`) grava no SQLite e enfileira o evento em `sync_outbox` na **mesma transação**.
- **Worker bidirecional em segundo plano (`SyncWorker`)**: envia (`push`) a `sync_outbox` idempotentemente para o Supabase Cloud e puxa (`pull`) alterações incrementais (`updated_at` / `reviewed_at`) sempre que há internet, sem bloquear a abertura do servidor caso esteja offline.

---

## 7. Acesso Direto PWA (GitHub Pages → Supabase) — Migração `0003_supabase_direct_pwa.sql`

A migração [`supabase/migrations/0003_supabase_direct_pwa.sql`](../supabase/migrations/0003_supabase_direct_pwa.sql) habilita o PWA estático (`apps/pwa/`) hospedado no **GitHub Pages** a falar diretamente com o **Supabase** (sem depender de servidor Go ligado):
1. **Permissões explícitas Data API (`authenticated`)**: `GRANT SELECT` nas tabelas de catálogo e `GRANT SELECT, INSERT, UPDATE, DELETE` em `user_settings`, `sentences`, `cards`, `review_logs` e `hanzi_confusables` (protegidas por RLS `auth.uid()`).
2. **Bucket `mandarim-audio` no Supabase Storage**: leitura pública de `.mp3` para cache offline no celular e upload autenticado via `./bin/importer upload-audio`.
3. **4 RPCs `SECURITY INVOKER` (RLS ativa via JWT)**:
   - `public.get_mobile_offline_bundle(p_limit INT)`: entrega settings, estatísticas HSK e até 250 cards Hanzi-First hidratados (com traços SVG, sósias e frases Tatoeba).
   - `public.sync_mobile_reviews(p_reviews JSONB)` grava `review_logs` idempotentemente por `log_id` e atualiza `cards` com o estado FSRS calculado pelo Go WASM no celular.
   - `public.unlock_mobile_hsk_batch(p_level SMALLINT, p_target TEXT, p_batch INT)`: destrava novos Hanzi/Palavras HSK direto do celular respeitando o gate Hanzi-First.
   - `public.add_mobile_confusable(p_hanzi_a TEXT, p_hanzi_b TEXT, p_note_pt TEXT)`: registra sósia bidirecional pessoal no banco.

---

## 8. Chaves Seguras de Áudio no Storage — Migração `0004_safe_audio_keys.sql`

A migração [`supabase/migrations/0004_safe_audio_keys.sql`](../supabase/migrations/0004_safe_audio_keys.sql) resolve a rejeição `InvalidKey` do Supabase Storage para objetos com caracteres CJK no caminho:
- Define a função determinística imutável `public.safe_audio_storage_key(TEXT)` usando SHA-256 (`digest(..., 'sha256')` via `pgcrypto`, preservando os 24 primeiros hexadecimais quando há caracteres não-ASCII: `cmn/<hash24>.mp3`), espelhando exatamente `domain.SafeAudioStorageKey` no Go.
- Atualiza `public.get_mobile_offline_bundle` para retornar `audio_storage_key` e `audio_keys` já sanitizadas com `public.safe_audio_storage_key(...)`, mantendo compatibilidade com os arquivos locais em `data/media/cmn/*.mp3`.

---

## 9. Dicionário Mobile Híbrido, Pacote Offline & Jogos — Migração `0005_mobile_dictionary_and_games.sql`

A migração [`supabase/migrations/0005_mobile_dictionary_and_games.sql`](../supabase/migrations/0005_mobile_dictionary_and_games.sql) transforma o PWA móvel em um hub completo (**Anki + Pleco + Jogos**) e preserva chaves ASCII para Storage via `safe_audio_storage_key`:
1. **`public.strip_pinyin_search(TEXT)`**: normalizador `IMMUTABLE` de Pinyin sem tons/números/espaços para buscas rápidas (`nihao`, `xue2`).
2. **RPCs de leitura `SECURITY INVOKER`**:
   - `public.search_mobile_dictionary(p_query TEXT, p_limit INT)`: busca ranqueada unificada entre `vocab_items`, `hanzi` e `cedict_entries` (125k+ termos) com status do card do usuário.
   - `public.get_mobile_hanzi_detail(p_literal TEXT)`: detalhes completos do Hanzi, vetores `strokes_svg`, sósias (`hanzi_confusables`), palavras da família e frases Tatoeba.
   - `public.get_mobile_offline_dictionary_pack(p_hsk_max INT, p_limit INT)`: pacote compacto para IndexedDB com Hanzi (incluindo array `strokes` do Make Me a Hanzi), vocabulário HSK, os 214 radicais de Kangxi, sósias e frases curtas do Tatoeba para os 3 mini-games offline.
3. **RPCs de mineração em 1 clique (`SECURITY DEFINER` com verificação estrita de `auth.uid()`)**:
   - `public.mine_mobile_hanzi(p_literal TEXT, p_sentence TEXT)` e `public.mine_mobile_vocab(...)`: permitem salvar qualquer Hanzi ou palavra (inclusive entradas não-HSK do CC-CEDICT) diretamente do celular respeitando o gating *Hanzi-First*.

---

## 10. Biblioteca e progresso entre dispositivos — Migração `0006_learning_sync.sql`

A [migração 0006](../supabase/migrations/0006_learning_sync.sql) adiciona `learning_items`, com acesso limitado ao dono por RLS. Os registros distinguem textos do Leitor, frases próprias e progresso por frase e dispositivo. As RPCs do PWA aplicam alterações com a identidade da sessão.

- **Desktop offline** grava no SQLite e registra a alteração no `sync_outbox` na mesma transação. O worker envia suas versões ao Supabase e mescla as versões remotas no SQLite.
- **Celular offline** usa IndexedDB para armazenar a biblioteca, o estado pendente e os eventos de revisão recentes. Confirma uma alteração somente se a versão enviada ainda for a mesma. A importação inicial vincula a biblioteca mobile antiga à conta ativa.
- **Exclusões e conflitos** são versionados por data UTC, marcador de exclusão e ID da revisão. O marcador impede que uma versão anterior recoloque um texto ou frase na biblioteca. O histórico de prática é preservado.
- **Progresso** mantém uma contagem acumulada por frase e dispositivo. A mesclagem soma contagens de dispositivos diferentes e mantém o maior domínio. SQLite e PWA importam seus registros antigos uma vez.
- **Estudo** recebe o dia UTC, os IDs das revisões e os termos dominados por `get_mobile_study_state()`. Os limites e a compreensão podem usar dados de cards que ficaram fora do pacote offline.

## 11. Filas Cards e Escuta — Migração `0007_study_audio_queue.sql`

A [migração 0007](../supabase/migrations/0007_study_audio_queue.sql) cria novos cards de Hanzi apenas na faceta `meaning` e deixa os cards `write` fora do pacote offline. Os IDs e logs antigos permanecem disponíveis para sincronizar revisões já registradas. Cada card de áudio conserva o ID e os parâmetros FSRS atuais.

O pacote intercala as duas filas. O estado diário inclui a faceta de cada revisão para que Cards e Escuta apliquem seus limites separadamente no desktop e no PWA. A migração deve ser aplicada antes da distribuição do novo PWA.

## 12. Pesos do FSRS 6

A [migração 0008](../supabase/migrations/0008_fsrs6_defaults.sql) atualiza o valor padrão de `user_settings.fsrs_weights` para os 21 pesos do FSRS 6. O Go usa esses mesmos valores quando recebe um vetor legado de 19 pesos, inclusive de um pacote offline já baixado. Um vetor válido de 21 pesos continua em uso. Salvar as preferências persiste os pesos em uso.

O estado de cada card, o vencimento atual e o histórico de avaliações são preservados na migração. A próxima nota usa a estabilidade e a dificuldade existentes para calcular o novo vencimento. Revisões pendentes continuam sincronizando com o estado calculado na hora da nota.

## 13. Tutor AI (Gemini Isolado) e Exemplos Aprovados — Migração `0009_tutor_ai_sync.sql`

A [migração 0009](../supabase/migrations/0009_tutor_ai_sync.sql) adiciona a camada de persistência e sincronização do **Tutor AI**, totalmente isolada do **Char AI** (que permanece local-only com Venice e sem sincronização):

- **4 tabelas com RLS (`auth.uid() = user_id`)**:
  - `tutor_config`: configuração do Gemini por usuário (`base_url`, `api_key`, `model`, `response_mode`, `pinyin_mode`, `use_srs_context`, `allow_example_suggestions`, `source_device`, `updated_at`).
  - `tutor_threads`: tópicos por consulta/contexto (`kind = 'context'`) ou chat livre (`kind = 'chat'`), com âncoras de frase/palavra/hanzi, overrides opcionais e soft-delete (`deleted_at`).
  - `tutor_messages`: histórico de mensagens com lente pedagógica (`lens`), modelo usado, `meta_json`, pinagem e soft-delete.
  - `user_word_examples`: frases de exemplo sugeridas pela IA (ou manuais) **salvas apenas após aprovação explícita do usuário**, com `source = 'tutor_ai' | 'manual'`, exibidas junto ao Tatoeba com selo `🤖 Exemplo IA` / `🤖 IA` e remoção `✕`.
- **Espelho local-first (`internal/localdb/store_tutor.go`)**: gravações locais no SQLite enfileiram `tutor_sync:upsert` na `sync_outbox`. O `SyncWorker` verifica `to_regclass('public.tutor_threads')` antes de sincronizar para degradar graciosamente caso a `0009` ainda não tenha sido aplicada.
- **Sincronização PC-First com append do celular/extensão**: as RPCs `apply_tutor_sync(p_user_id, p_payload)`, `sync_mobile_tutor(p_payload)` e `get_mobile_tutor_state()` garantem que o desktop sempre vence conflitos em configuração, metadados de tópicos, exclusões e edições do mesmo ID, enquanto novas mensagens, novos tópicos e exemplos salvos adicionados no celular ou na extensão em tópicos ativos são preservados e incorporados pelo PC.

## 14. Busca Rápida no Pleco Mobile e PoS de Hanzi — Migração `0010_mobile_dict_fast_and_pos.sql`

A [migração 0010](../supabase/migrations/0010_mobile_dict_fast_and_pos.sql) otimiza a latência e a paridade pedagógica do Pleco no PWA:
- **Índices B-tree**: `idx_cedict_entries_simplified`, `idx_cedict_entries_traditional`, `idx_hanzi_traditional` e `idx_vocab_items_traditional` para consultas CJK exatas em sub-milissegundo.
- **`public.search_mobile_dictionary`**: detecta consultas CJK e executa caminho rápido indexado (`= v_q`), evitando varredura completa com `unnest(definitions)` e `strip_pinyin_search` nas 125k entradas do CC-CEDICT.
- **`public.get_mobile_hanzi_detail` e `public.get_mobile_offline_dictionary_pack`**: passam a incluir `pos_tags` nos objetos de Hanzi e nas palavras relacionadas, garantindo a exibição das classes gramaticais (`动 · Verbo`, `助 · Partícula`, etc.) no celular mesmo para caracteres isolados.

## 15. Curso de Gramática, Padrões & Dúvidas — Migração `0011_grammar_course_sync.sql`

A [migração 0011](../supabase/migrations/0011_grammar_course_sync.sql) estende as constraints `CHECK` de `public.learning_items` para sincronizar:
- **`grammar_lesson`**: aulas criadas pelo Tutor AI (Gemini) ou pelo usuário (`title`, `summary`, `pattern`, `uses`, `examples`, `pitfall`, `quiz`, `tags`, `track`, `hsk_level`).
- **`grammar_progress`**: status de domínio por aula (`not_started` | `studying` | `mastered`) e `quiz_passed`.

Preserva integralmente a RLS por dono (`auth.uid()`), soft-delete com tombstone e as RPCs `apply_learning_items`, `sync_mobile_learning_items` e `get_mobile_learning_items`.

## 16. Biblioteca de Músicas & Vídeos Traduzidos — Migração `0012_media_tracks_sync.sql`

A [migração 0012](../supabase/migrations/0012_media_tracks_sync.sql) estende as constraints `CHECK` de `public.learning_items` para sincronizar `kind = 'media_track'`, armazenando links canônicos do YouTube/Bilibili (`track_key`, `url`, `title`, `artist`, `source`, `duration_sec`, `cues[]` com `start_sec`, `end_sec`, `zh`, `pinyin`, `pt`). Assim, toda música ou vídeo traduzido/forçado na extensão MV3 sincroniza automaticamente entre PC, Supabase e PWA.
