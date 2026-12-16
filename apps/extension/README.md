# Mandarim Lab Companion (`apps/extension`)

Extensão **Manifest V3** (Chrome / **Brave** / Chromium / Firefox) em **Vanilla JS enxuto** (zero frameworks pesados), integrada diretamente ao backend Go do Mandarim Lab (`http://localhost:18760`).

## Como Instalar e Testar no Brave

1. No terminal (na raiz do projeto), suba o servidor Go local:
   ```bash
   make dev
   # ou: ./bin/api
   ```
2. No **Brave**, abra `brave://extensions` na barra de endereços.
3. No canto superior direito, ative o **Modo do desenvolvedor**.
4. Clique em **Carregar sem compactação** (*Load unpacked*) e selecione a pasta:
   `apps/extension/`
5. *(Opcional para testar em arquivo local)*: se quiser abrir o arquivo `apps/extension/test-page.html` direto via `file://`, ative **"Permitir acesso a URLs de arquivo"** nos detalhes da extensão em `brave://extensions`. Em qualquer site `https://` da internet (ex.: Wikipedia em chinês, Zhihu, Bilibili), funciona direto sem precisar disso!

## Recursos Implementados (Bloco C)

- **Imune a Brave Shields e Mixed Content**: todo acesso à API e aos áudios `.mp3` locais passa pelo Service Worker (`src/background.js`) via mensagens internas.
- **Popup Isolado em Shadow DOM em 3 Camadas**:
  1. **Camada 1 — Hanzi**: mostra cada caractere individual da palavra (radical, traços, decomposição IDS, significado atômico, traços SVG sob demanda e botão `+ Card Hanzi`).
  2. **Camada 2 — Palavra no Contexto**: Pinyin colorido pelos 5 tons, Zhuyin opcional, definições, áudio `.mp3` e indicador do Gate Hanzi-First.
  3. **Camada 3 — Tipo de Palavra (PoS) & Sentence Mining**: chips gramaticais (`动 · Verbo`, `名 · Substantivo`), prévia da frase completa e botão **`+ Card Palavra + Frase`** em 1 clique.
- **Modo Raio-X (Gramática vs Meu SRS)**: separa visualmente palavras chinesas na página e colore por Função Gramatical ou progresso FSRS, com pílula de estatísticas no canto inferior direito (`src/xray.js`).
- **Arquitetura Modular MV3 (`src/`)**:
  - `src/text_utils.js` — detecção Unicode CJK e extração de contexto.
  - `src/popup_view.js` — renderização isolada em Shadow DOM, áudio e traços SVG.
  - `src/xray.js` — classificadores gramaticais/SRS e coloração DOM.
  - `src/content.js` & `src/background.js` — coordenador hover/mineração e ponte CORS com `localhost:18760`.
- **Atalho Rápido**: `Alt+Shift+M` liga/desliga o leitor hover a qualquer momento.
- **Testes**: `node --test apps/extension/tests/*.test.mjs`.
