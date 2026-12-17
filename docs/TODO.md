# Mandarim Lab — Backlog de Evolução & Mapa de Setores (`docs/TODO.md`)

Este arquivo registra as ideias curadas e a organização por **Setores Especialistas** do ecossistema **Mandarim Lab**, sempre priorizando aprendizado **Hanzi-First**, execução **offline-first** e baixo custo de infraestrutura.

Cada setor abaixo possui sua própria skill especialista em [`.agents/skills/`](../.agents/skills/) para orientar implementações futuras com contexto técnico completo.

---

## Próxima Fila Prioritária (Selecionadas)

### 1. Leitor Graduado `i+1` (`/reader`) — Setor `mlab-web-reader` + `mlab-srs-pedagogy`
- [x] **Aba `/reader` (Templ + HTMX + Motor Trie em RAM)**:
  - Colar textos, artigos, capítulos, letras de músicas ou diálogos em mandarim e salvar na biblioteca local SQLite (`reader_texts`) + 3 presets graduados.
  - **Termômetro de Compreensão `i+1`**: calcula `%` de Hanzis já dominados pelo usuário no FSRS (`known`, `learning`, `new`, `leech`).
  - **Pinyin Inteligente (Ruby Seletivo)**: oculta Pinyin automaticamente em palavras/Hanzi já dominados e exibe apenas nos desconhecidos, recém-aprendidos ou marcados como *leech* (com toggle instantâneo: *Inteligente*, *Todos*, *Oculto*).
  - **Cores Raio-X + Drawer 3 Camadas**: clique em qualquer palavra abre a análise Hanzi → Palavra → PoS + áudio/TTS + tradução IA opcional + traços SVG + mineração em 1 clique com a frase do texto como contexto.
  - **Destrave Hanzi-First por Texto ("Plano de Estudo do Texto")**: lista ordenada por frequência dos Hanzi desconhecidos daquele texto e botão para enfileirar um lote (*ex.: destravar os top 10 Hanzi que mais destravam compreensão deste texto*).

### 2. Polimento Operacional (`18760` / `systemd`) & Painel de Estatísticas FSRS — Setor `mlab-core-sync-ops` + `mlab-srs-pedagogy`
- [x] **Consolidação da Porta `18760` & Operação Diária (`systemd`)**:
  - Unificar porta padrão `18760` em `cmd/api`, extensão (`apps/extension/`), `scripts/install-systemd.sh` (`mlab-leve`, `mlab-full`, `mlab-off`, `mlab-status`), `/game-hud` e documentação (`README.md`, `apps/game-translator/README.md`).
  - Manter fix do `MutationObserver` (`ext.xray.isOwnSRSInterface()` + `SKIP_TAGS`) e instalador `systemd` prontos para commit.
  - **Indicador do Sidecar IA na Topbar**: badge ao vivo mostrando se `mandarim-sidecar` (`:18766`, RapidOCR + CTranslate2) está ativo (`IA Ativa`) ou desligado (`Modo Leve`).
- [x] **Estatísticas & Saúde FSRS (no Dashboard `/`)**:
  - **Heatmap de Constância** (últimas 16 semanas / 112 dias em grade CSS, estilo Anki, alimentado por `review_logs`).
  - **Taxa de Retenção Real vs Meta FSRS (`90%`)** (7 dias, 30 dias, separado por Hanzi vs Palavras + tempo médio/card).
  - **Previsão de Carga (próximos 14 dias)**: gráfico em barras empilhadas Hanzi/Palavras para ajustar `new_cards_per_day` sem sobrecarregar a fila.
  - **Distribuição de Maturidade & Detector de Leeches**: *Novos*, *Aprendendo*, *Jovens (<21d)* e *Maduros (≥21d)* + lista clicável de cards com `lapses >= 4` ligada ao Pleco/Escrita.
- [x] **Jornada Progressiva de Frases (`/games`) & TTS Universal (`/api/v1/tts`)**:
  - Progressão sem repetição (`game_sentence_progress` + cooldown 7d + XP/Nível), Montagem com distratores, Lacuna (Cloze), Digitação Mainland Putonghua (Hanzi ou Pinyin `1–5` com *sandhi* e *erhua*), mineração em 1 clique na frase, frases próprias (`custom_game_sentences`), atalhos `Enter` / `R` e endpoint `/api/v1/tts` em 4 camadas (MP3 nativo → cache → `zh-CN` online → concatenação MP3 offline).

---

## Setor Games & Game HUD (`mlab-games-hud`)

### Game HUD (`mandarim-hud` + `apps/game-translator/`)
- [ ] **Cache Persistente de Traduções CT2 no SQLite (`data/local/mandarim.db`)**:
  - Salvar pares `(source_text, target_lang, provider) -> translated_text` localmente para UI/menus/habilidades repetidas, reduzindo latência para `<15ms` em telas recorrentes.
- [ ] **TTL Configurável & Limpeza Automática no Modo AR (`inplace`)**:
  - Opção por perfil para apagar caixas AR antigas automaticamente após mudança brusca de cena (frame-diff alto) ou após *N* segundos sem texto detectado.
- [ ] **Playbook & Resolução de Problemas por Jogo Específico**:
  - Documentar e suportar perfis otimizados para jogos específicos (ex.: **Arknights: Endfield**, **Overwatch**, JRPGs/gachas/visual novels): ajustes de anti-cheat (`--standalone` sem `evdev`), fontes estilizadas/contraste para RapidOCR, coordenadas de legenda/diálogo e captura multi-monitor no Wayland/COSMIC.
- [ ] **Listeners Diretos para Hooks/Mods de Jogos Offline (`POST /api/subtitle`)**:
  - Receber texto limpo direto de plugins/mods sem depender de OCR quando o jogo permitir.

### Novo Mini-Jogo & Biblioteca de Frases/Voicelines de Jogos (`/games` + `internal/games`)
- [ ] **Banco de Voicelines & Frases de Personagens de Jogos**:
  - Permitir cadastrar, gravar pelo microfone/loopback ou importar clipes curtos `.mp3` de falas reais ouvidas em jogos (ex.: falas recorrentes do **Arknights: Endfield**, voicelines em chinês de personagens de **Overwatch** como **Mei** e **Anran**, etc.).
  - Metadados estruturados por frase: `game_title`, `character_name`, `context_tag` (ex.: *ultimate*, *combate*, *diálogo*, *menu*), `chinese_text`, `pinyin`, `translation_pt`, `audio_path` e vínculo automático com os Hanzi/palavras do SRS.
  - Integração direta com o fluxo de mineração do `mandarim-hud` (`source_type = 'game_ocr'` / `'game_voiceline'`).
- [ ] **Novo Modo em `/games`: "Treino de Voicelines & Frases de Jogos"**:
  - Reutilizar o motor de jogos (`internal/games`) para gerar rodadas com as falas salvas dos jogos do usuário:
    1. **Escuta & Compreensão**: toca o áudio da fala (ou TTS) → identificar a transcrição/significado ou montar os blocos segmentados (estilo *Sentence Builder*).
    2. **Filtro por Jogo / Personagem**: treinar um pack específico (ex.: *"Só Endfield"* ou *"Overwatch: Mei & Anran"*).
    3. **Destrave Hanzi-First da Fala**: botão para mandar os Hanzi desconhecidos de uma voiceline favorita direto para a fila FSRS.

### Mandarim RPG (Jogo Dedicado Separado de `/games`)
- [ ] **RPG Tático/Narrativo com Cenários & Inimigos Criados por IA (`/rpg`)**:
  - Experiência de jogo completa e separada da aba `/games` (com mapa/cenários contextualizados como mercado, estação espacial, templo, cafeteria, etc.).
  - **Inimigos & Encontros Gerados por IA**: adversários temáticos ligados ao contexto do cenário, com diálogos curtos e objetivos claros.
  - **Combate Baseado em Palavras & Frases em Mandarim**: em vez de golpes genéricos, o jogador usa palavras e frases reais (conectadas ao seu nível no FSRS/SRS, leitura contextual Putonghua e digitação/resposta situacional) para atacar, defender, negociar ou lançar magias — com recompensas e *loot* de vocabulário novo minerável para o SRS.

---

## Setor Extensão & Mídia Web (`mlab-extension-media`)

- [ ] **Legendas no Bilibili, iQIYI & Netflix Web (`apps/extension/src/media_ocr.js`)**:
  - Estender o observador de legendas em tempo real (hoje focado no YouTube) para players chineses e streaming, mantendo captura de DOM somente-leitura com barra Shadow DOM clicável.
- [ ] **Player Local para Filmes & Vídeos (`MPV` / Web + `ffmpeg` sob demanda)**:
  - Abrir arquivos `.mp4`/`.mkv` + `.srt`/`.ass` armazenados localmente (sem enviar gigabytes para o Supabase).
  - Recorte sob demanda com `ffmpeg` local gerando apenas 3–6s de áudio `.mp3` + 1 frame `.webp` comprimido para o card SRS.

---

## Setor Pedagógico & SRS Hanzi-First (`mlab-srs-pedagogy`)

- [ ] **Árvore Genealógica de Hanzi (Decomposição IDS + Pista Fonética/Semântica)**:
  - Exibir na gaveta (`/web/hanzi/{char}/drawer`) e no Pleco (`/dictionary`) a hierarquia completa de radicais e componentes fonéticos (ex.: `青 → 请 / 清 / 情 / 晴`), ligando famílias inteiras aos sósias e ao SRS.
- [ ] **Detector Automático de *Leeches* + Treino Cirúrgico**:
  - Identificar cards com `lapses >= 4` ou alta taxa de erro no FSRS e montar sessões focadas (Writing Pad + sósias + mini-jogos) sem inflar a fila diária principal.
- [ ] **Comparador Visual de Tons F0 (Prática de Fala)**:
  - Gravar pelo microfone no navegador (Web Audio API / autocorrelação F0) e plotar a curva de pitch do usuário sobre a curva dos 4 tons do áudio nativo.

---

## Setor Infra, Sync & PWA Mobile (`mlab-core-sync-ops` & `mlab-pwa-mobile`)

- [ ] **Audio Pack Único (`mandarim-audio-hsk-v1.zip`)**:
  - Comando no `cmd/importer upload-audio` para publicar também um bundle compactado único para setup rápido em novos PCs/celulares.
- [ ] **Auth JWT Completa na Web & Extensão**:
  - Permitir login Supabase Auth JWT na interface Web e na extensão Brave para apontar para uma instância remota além de `localhost:18760`.
- [ ] **Paridade de Novos Recursos no PWA Mobile (`apps/pwa/`)**:
  - Trazer estatísticas básicas de retenção e o novo modo de *Voicelines de Jogos* (quando criado) para funcionar offline no IndexedDB + `fsrs.wasm`.
