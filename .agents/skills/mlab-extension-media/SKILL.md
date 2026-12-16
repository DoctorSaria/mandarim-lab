---
name: mlab-extension-media
description: >-
  Setor especialista na Extensão de Navegador Manifest V3 (apps/extension/) para Brave,
  Chrome e Firefox, incluindo Shadow DOM 3 camadas, Modo Raio-X (Gramática vs SRS), ponte
  Service Worker imune ao Brave Shields, legendas em tempo real e OCR de mídia (YouTube,
  Bilibili, iQIYI, Netflix) e futuro player local de vídeo com recorte ffmpeg. Use sempre que
  a tarefa envolver apps/extension/, content.js, background.js, xray.js, media_ocr.js ou
  mineração em páginas/vídeos da web.
---

# Setor: Extensão MV3 & Mídia Web (`mlab-extension-media`)

Este setor governa a leitura assistida e a mineração de frases em qualquer site ou player web pelo **Brave / Chromium / Firefox**, com impacto mínimo de memória e CPU nas abas do usuário.

---

## Mapa de Arquivos do Setor

| Responsabilidade | Caminhos |
| :--- | :--- |
| Manifesto MV3 (permissões, host_permissions, content_scripts) | `apps/extension/manifest.json` |
| Service Worker (ponte HTTP local/remota, cache LRU, áudio Base64, OCR) | `apps/extension/src/background.js` |
| Coordenador de hover/clique, MutationObserver e comunicação | `apps/extension/src/content.js` |
| Helpers puros (CJK, UTF-16→rune offset, extração de frase, badges) | `apps/extension/src/text_utils.js` |
| Popup flutuante 3 camadas em Shadow DOM isolado | `apps/extension/src/popup_view.js`, `apps/extension/src/popup-overlay.css` |
| Motor do Modo Raio-X (Gramática vs Meu SRS + pílula flutuante) | `apps/extension/src/xray.js` |
| Legendas ao vivo (YouTube) & OCR de mídia sob demanda | `apps/extension/src/media_ocr.js` |
| Popup do ícone da extensão (configurações, URL API, status) | `apps/extension/src/{popup.html,popup.js,popup.css}` |
| Página de testes local & suíte unitária Node | `apps/extension/test-page.html`, `apps/extension/tests/*.test.mjs` |

---

## Regras Inegociáveis do Setor

1. **Zero Frameworks / Zero Bundler**:
   - Vanilla JS modular puro (namespace `globalThis.MandarimLabExt`), sem React/Vue e sem build step obrigatório para carregar via *Carregar sem compactação* em `brave://extensions`.
2. **Imunidade ao Brave Shields & Mixed Content**:
   - Content scripts (`content.js`, `xray.js`, `media_ocr.js`) **nunca** fazem `fetch()` direto para `http://localhost:18760` a partir de páginas `https://`.
   - Toda requisição HTTP (análise, segmentação em lote, `known-map`, mineração, áudio `.mp3`, OCR `/api/v1/ocr/analyze`, tradução `/api/v1/translate`) passa obrigatoriamente por `chrome.runtime.sendMessage` → `background.js`.
3. **Isolamento Total de DOM & CSS**:
   - Popups flutuantes, toolbars de OCR e barras de legenda devem viver dentro de **Shadow DOM** (`attachShadow({ mode: "open" })`) para não sofrer nem causar vazamento de CSS na página hospedeira.
   - Nunca reprocessar nós dentro do próprio host Shadow DOM nem dentro de `SKIP_TAGS` (`SCRIPT`, `STYLE`, `TEXTAREA`, `INPUT`, `SVG`, `CODE`, `PRE`) ou da própria interface Web SRS (`ext.xray.isOwnSRSInterface()`).
4. **Porta Padrão Alinhada**:
   - A URL local padrão da API Go é `http://localhost:18760` (mantendo o campo editável no popup da extensão para instâncias customizadas/remotas).
5. **Segurança de Scripts em Players (YouTube / Bilibili / iQIYI / Netflix)**:
   - Captura de legendas deve ser **somente leitura do DOM** (MutationObserver leve + debounce), sem quebrar controles nativos do player nem injetar código no contexto da página sem necessidade.
   - Sempre limpar timers/observers ao navegar em SPAs (`yt-navigate-finish`, `popstate`, mudança de `location.href`).

---

## Fluxo de Desenvolvimento & Testes

1. Extraia lógica pura (parsing de legenda, offsets UTF-16→rune, classificação gramatical/SRS, sanitização HTML) para módulos testáveis sem DOM (`text_utils.js`, funções puras de `xray.js`).
2. Sempre rode a suíte unitária em Node após qualquer mudança:
   ```bash
   node --test apps/extension/tests/*.test.mjs
   ```
3. Valide sintaxe de todos os scripts JS modificados:
   ```bash
   node --check apps/extension/src/background.js apps/extension/src/content.js apps/extension/src/popup_view.js apps/extension/src/xray.js apps/extension/src/media_ocr.js apps/extension/src/popup.js apps/extension/src/text_utils.js
   ```
4. Teste manualmente em `http://localhost:18760/test-page` após recarregar a extensão em `brave://extensions`.
