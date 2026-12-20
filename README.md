# Mandarim Lab

Ecossistema pessoal, modular e de alta performance para estudo de Mandarim (Simplificado e Tradicional), construído **Go-first** com repetição espaçada **FSRS**, dicionário completo **CC-CEDICT + Make Me a Hanzi**, mineração de frases via extensão de navegador e suporte futuro a OCR de jogos no Linux.

---

## Os 4 Pilares do Ecossistema

1. **Core & Backend em Go (`cmd/api`, `cmd/importer`, `internal/`)**
   - Servidor HTTP em Go conectando ao **Supabase** (PostgreSQL via `pgx`, validação Auth JWT e Storage para áudios `.mp3`).
   - Motor de repetição espaçada **FSRS 6** nativo em Go, também usado offline pelo PWA.
   - CLI Importador capaz de ler pacotes `.apkg` modernos do Anki (`collection.anki21b` comprimido com `zstd` + manifesto Protobuf), **CC-CEDICT** e **Make Me a Hanzi**.
2. **Frontend Web SRS (`web/`)**
   - Interface de revisão rápida focada em Mandarim (tons coloridos, Pinyin/Zhuyin, áudio nativo, decomposição de Hanzi e palavras compostas) escrita com **Go + Templ + HTMX** e CSS enxuto — zero frameworks JS pesados.
3. **Extensão de Navegador (`apps/extension/`)**
   - Extensão **Manifest V3** (Chrome/Firefox) em Vanilla JS/TS leve: popup de tradução no hover, destaque visual de palavras já conhecidas/em estudo e **Sentence Mining em 1 clique** direto para o FSRS.
4. **Futuro Tradutor de Jogos Linux (`apps/game-translator/`)**
   - Captura de região da tela + OCR local rápido para chinês orquestrado em Go (com sidecar Python RapidOCR/PaddleOCR apenas se necessário) integrado ao mesmo banco e dicionário.

---

## Pré-requisitos Locais

| Ferramenta | Uso | Instalação sugerida |
| :--- | :--- | :--- |
| **Go 1.24+** (instalado: `1.27.4`) | Compilação da API, Web e CLI Importer | Já instalado |
| **Templ CLI** (`templ`) | Geração de templates HTML tipados em Go | `go install github.com/a-h/templ/cmd/templ@latest` |
| **Supabase CLI** (`supabase`) | Gestão local/push de migrações SQL | Pacote oficial / binário GitHub Releases |
| **Zstd & SQLite3** | Inspeção e suporte a pacotes `.apkg` | Já instalados |
| **Make & Git** | Automação de tarefas e versionamento | Já instalados |

Verifique seu ambiente a qualquer momento com:

```bash
make tools-check
```

---

## Configuração Rápida

1. Copie o arquivo de variáveis de ambiente e preencha com as credenciais do seu projeto Supabase:
   ```bash
   cp .env.example .env
   ```
2. Coloque o deck `.apkg` local (não versionado no Git) em `data/raw/`:
   - `data/raw/Anki Xiehanzi - New HSK (2025).apkg`
   - *(Os dicionários CC-CEDICT, Make Me a Hanzi e Tatoeba são baixados automaticamente pelo importador).*
3. Popule o banco Supabase Cloud e gere o espelho SQLite offline local:
   ```bash
   make build
   ./bin/importer all
   ./bin/importer enrich
   ./bin/importer sync-local
   ```
4. Comandos do dia a dia:
   ```bash
   ./bin/api      # Inicia servidor Offline-First (SQLite + Sync Supabase + API + Web SRS + Preview /pwa/)
   ./bin/mandarim-hud --standalone  # Overlay "Language Reactor para Jogos" (Wayland + CTranslate2 + OCR offline)
   make test      # Executa a suíte de testes Go com -race
   make lint      # Executa go vet (e golangci-lint se instalado)
   node --test apps/extension/tests/*.test.mjs  # Testes unitários JS da extensão
   ```
   *(Na Steam/Lutris, use `"/mnt/Jogos/Mandarim Lab/bin/mandarim-hud" %command%` como opção de inicialização; veja detalhes em [`apps/game-translator/README.md`](./apps/game-translator/README.md)).*
5. **App Android Offline no GitHub Pages (`apps/pwa/` — Zero Servidor Go)**:
   - Em **Settings → Pages → Source**, selecione **GitHub Actions** e crie as Repository Variables `SUPABASE_URL` e `SUPABASE_ANON_KEY`.
   - O workflow [`.github/workflows/deploy-pages.yml`](./.github/workflows/deploy-pages.yml) compila `fsrs.wasm` e publica o PWA estático (`apps/pwa/js/` em ES Modules nativos) no GitHub Pages (com preview local em `http://localhost:18760/pwa/`, para onde `/mobile` também redireciona).
   - Para subir os áudios `.mp3` para o Supabase Storage:
     ```bash
     ./bin/importer upload-audio -hsk-max 3 -email="seu@email.com" -password="sua_senha"
     ```
6. **Extensão Chromium / Brave (`apps/extension/`)**:
   - Abra `brave://extensions`, ative o **Modo do desenvolvedor**, clique em **Carregar sem compactação** e selecione a pasta `apps/extension`.
   - Acesse `http://localhost:18760/test-page` (ou qualquer site em chinês) para testar o **Modo Raio-X** (Gramática vs Meu SRS), o popup em 3 camadas e a mineração em 1 clique.

---

## Documentação do Projeto

- [`AGENTS.md`](./AGENTS.md) & [`CLAUDE.md`](./CLAUDE.md) — Governança técnica e regras para agentes de IA.
- [`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md) — Arquitetura detalhada, fluxos e estratégia do segmentador/dicionário.
- [`docs/DATABASE.md`](./docs/DATABASE.md) — Modelagem relacional baseada na auditoria real do deck `.apkg`.
- [`docs/ROADMAP.md`](./docs/ROADMAP.md) — Plano de entrega incremental por Milestones (M1 a M5).
