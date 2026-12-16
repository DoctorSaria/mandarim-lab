---
name: mlab-web-reader
description: >-
  Setor especialista no Frontend Web do Mandarim Lab em Go + Templ + HTMX + CSS limpo +
  Vanilla JS (zero frameworks JS pesados), incluindo o Leitor Graduado i+1 (/reader) com
  Pinyin inteligente e destrave Hanzi-First por texto, Dashboard, Sessão de Revisão,
  Coleção, Configurações e fragmentos HTMX. Use sempre que a tarefa envolver páginas web,
  templates .templ, handlers_web.go, CSS, atalhos de teclado na web ou o leitor /reader.
---

# Setor: Frontend Web & Leitor Graduado (`mlab-web-reader`)

Este setor cuida de toda a interface Web servida pelo binário `cmd/api`, mantendo latência de milissegundos, zero bundler JS e visual limpo orientado ao estudo diário de Mandarim.

---

## Mapa de Arquivos do Setor

| Responsabilidade | Caminhos |
| :--- | :--- |
| Registro de rotas Web & API | `cmd/api/server.go` |
| Handlers Web HTML / Fragmentos HTMX | `cmd/api/{handlers_web,handlers_dictionary,handlers_games}.go` |
| Templates tipados Templ (`.templ` → `*_templ.go`) | `web/templates/{layout,dashboard,study,radicals,dictionary,games,collection,settings,game_hud,hanzi_drawer,sync_badge}.templ` |
| Helpers de apresentação (cores de tom, porcentagens, badges) | `web/templates/helpers.go` |
| Assets embarcados (`embed.FS`), CSS e micro-JS | `web/embed.go`, `web/static/css/app.css`, `web/static/js/{htmx.min,study,writing_pad,games}.js` |

---

## Regras Inegociáveis do Setor

1. **Zero Frameworks JS Pesados**:
   - Proibido introduzir React, Vue, Svelte, Next.js, Vite ou Webpack.
   - Toda renderização estrutural é feita no servidor em **Templ** (`.templ`) e atualizações parciais usam **HTMX** (`hx-get`, `hx-post`, `hx-target`, `hx-swap`).
   - Vanilla JS em `web/static/js/` deve ficar restrito a micro-interações: áudio `.mp3`, atalhos de teclado (`Space`, `1-4`, `R`), canvas SVG de escrita (`writing_pad.js`), gráficos SVG leves ou interações instantâneas de leitura.
2. **Sempre Regenerar Templ Antes de Compilar/Testar**:
   - Após qualquer edição em `web/templates/*.templ`, rode `make generate` (`templ generate`) para atualizar `*_templ.go`.
   - Os arquivos `*_templ.go` são versionados junto com `.templ` para que `go build` e `go test` funcionem mesmo sem `templ` no ambiente.
3. **Sistema Visual & Semântica de Tons**:
   - Tema escuro consistente (`#0b1120` fundo, cartões contrastados, variáveis CSS em `web/static/css/app.css`).
   - Preservar coloração por tom (`--tone-1` a `--tone-5`) e badges padronizados de status SRS (`known`, `learning`, `new`, `gated`).
   - Gráficos (heatmap FSRS, barras de previsão, termômetro `i+1`) devem ser renderizados em **SVG inline no Templ ou CSS puro** — sem bibliotecas externas pesadas (como Chart.js/D3).
4. **Padrão HTMX para Fragmentos**:
   - Quando um handler atende tanto carregamento de página completa quanto atualização HTMX, cheque `r.Header.Get("HX-Request") == "true"` para devolver apenas o fragmento interno em vez do `@Layout(...)` inteiro.

---

## Diretrizes para o Leitor Graduado `i+1` (`/reader`)

Ao construir ou evoluir `/reader`:
- **Entrada**: textarea para colar texto chinês (artigo, capítulo, diálogo de jogo, letra de música) + textos de exemplo/salvos localmente em SQLite (`reader_texts` opcional).
- **Segmentação no Servidor**: usar `s.engine.Segment(text, known)` em RAM (sub-milissegundo) para devolver tokens com:
  - Status SRS do vocábulo e de cada Hanzi constituinte (`known`, `learning`, `new`, `leech`).
  - Pinyin colorido por tom + PoS (`grammar_class`) + definições curtas.
- **Pinyin Inteligente (`<ruby>`)**:
  - Modo padrão `smart`: renderiza `<rt>` apenas em palavras/Hanzi **não dominados** ou marcados como *leech*; palavras conhecidas ficam limpas para forçar leitura real.
  - Alternância instantânea via atributo `data-pinyin-mode="smart|all|off"` (CSS puro, sem roundtrip ao servidor).
- **Termômetro `i+1` & Destrave Hanzi-First**:
  - Calcular cobertura única e por ocorrência (`% Hanzi dominados` no texto).
  - Listar os Hanzi desconhecidos ordenados por **frequência dentro do texto** (quantas ocorrências cada Hanzi destrava) e oferecer botão HTMX para enfileirar lote (*"+ Destravar top N Hanzi deste texto"*).
- **Inspeção & Mineração**:
  - Clique em qualquer palavra abre a gaveta lateral 3 camadas (reaproveitando `/web/hanzi/{char}/drawer` ou fragmento equivalente) com áudio, traços SVG e botões `+ Card Hanzi` / `+ Card Palavra + Frase do Texto`.

---

## Verificação do Setor

```bash
make generate
go test -v -race ./cmd/api/...
make build
```
Sempre valide também no navegador (`http://localhost:18760`) se a navegação na topbar, fragmentos HTMX e responsividade mobile estão intactos.
