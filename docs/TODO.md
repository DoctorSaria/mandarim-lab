# Mandarim Lab — Backlog de Evolução & Ideias (`TODO.md`)

Este arquivo guarda as ideias curadas de próximas evoluções para o ecossistema **Mandarim Lab**, priorizando alto impacto no aprendizado *Hanzi-First*, baixo custo de infraestrutura e execução offline-first.

---

## Alta Prioridade (Leitura, Vídeo & Extensão)

- [ ] **Legendas no Bilibili & Players Chineses (`apps/extension/src/media_ocr.js`)**
  - Estender o observador de legendas em tempo real (além do YouTube) para Bilibili / iQIYI / Netflix Web, mantendo captura de DOM somente-leitura com barra Shadow DOM clicável.
- [ ] **Leitor Graduado Local `i+1` + Pinyin Inteligente (`web/`)**
  - Aba `/reader` para colar textos, capítulos ou letras em mandarim; calcula `%` de Hanzis já dominados pelo usuário no FSRS, esconde Pinyin das palavras já aprendidas e exibe Pinyin apenas nos itens novos ou marcados como *leech*.
- [ ] **Player Local para Filmes & Vídeos (`MPV` / Web + `ffmpeg` sob demanda)**
  - Abrir arquivos `.mp4`/`.mkv` + `.srt`/`.ass` armazenados localmente (sem enviar gigabytes de vídeo para o Supabase!).
  - Botão de mineração com `ffmpeg` local para recortar apenas os 3–6s de áudio `.mp3` e 1 frame `.webp` comprimido da frase selecionada para o card SRS.

## Pedagógico & Hanzi-First

- [ ] **Árvore Genealógica de Hanzi (Decomposição IDS + Pista Fonética/Semântica)**
  - Exibir na gaveta/Pleco a hierarquia completa de radicais e componentes fonéticos (ex.: `青 -> 请 / 清 / 情 / 晴`), facilitando memorização de famílias inteiras e sósias.
- [ ] **Comparador Visual de Tons F0 (Prática de Fala)**
  - No estudo ativo e no Pleco, gravar pelo microfone no navegador (Web Audio API / FFT) e plotar a curva de pitch F0 do usuário sobre a curva dos 4 tons do áudio nativo.
- [ ] **Detector Automático de *Leeches* + Treino Cirúrgico de Escrita**
  - Identificar cards com `lapses >= 4` ou alta taxa de erro no FSRS e gerar sessões rápidas de reforço no Pleco/Writing Pad e nos mini-jogos, sem inflar a fila diária principal.

## Game Translator HUD (`mandarim-hud`)

- [ ] **Atalho de Limpeza Automática / TTL Configurável no Modo AR**
  - Opção por perfil para limpar caixas AR antigas automaticamente após mudança brusca de cena ou após *N* segundos sem texto detectado.
- [ ] **Cache Persistente de Traduções CT2 Offline**
  - Cache local em SQLite para falas repetidas de UI/menus de jogos, reduzindo latência de OCR + tradução para <15ms em telas recorrentes.
