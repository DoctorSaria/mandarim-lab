---
name: mlab-pwa-mobile
description: >-
  Setor especialista no App Mobile PWA Offline Standalone (apps/pwa/), usando ES Modules
  nativos sem bundler, motor FSRS v5 em Go compilado para WebAssembly (cmd/wasm -> fsrs.wasm),
  IndexedDB, Service Worker (sw.js), Supabase Cloud direto via PostgREST RPCs (0003-0005),
  cache offline de áudio .mp3 + fallback speechSynthesis e deploy no GitHub Pages. Use sempre
  que a tarefa envolver apps/pwa/, cmd/wasm/, mobile offline, IndexedDB, RPCs mobile do
  Supabase ou GitHub Pages.
---

# Setor: App Mobile PWA Offline (`mlab-pwa-mobile`)

Este setor mantém o aplicativo mobile standalone em `apps/pwa/` funcionando **100% offline no celular (Android/iOS)** sem depender do PC ligado, sincronizando direto com o **Supabase Cloud** quando houver internet.

---

## Mapa de Arquivos do Setor

| Responsabilidade | Caminhos |
| :--- | :--- |
| Shell HTML, estilos e manifesto PWA | `apps/pwa/{index.html,app.css,manifest.webmanifest,sw.js}` |
| Módulos ES nativos (zero bundler) | `apps/pwa/js/{config,idb,fsrs,supabase,dictionary,games,writing,app}.js` |
| Motor FSRS v5 compilado de Go → WebAssembly | `cmd/wasm/main.go` → `apps/pwa/wasm/{fsrs.wasm,wasm_exec.js}` |
| RPCs Supabase & chaves seguras de áudio | `supabase/migrations/{0003_supabase_direct_pwa,0004_safe_audio_keys,0005_mobile_dictionary_and_games}.sql` |
| Preview local servido pelo `cmd/api` (`/pwa/` e `/pwa/config.js`) | `cmd/api/server.go` (`handlePWAConfigJS`, `/pwa/`) |
| Deploy automatizado | `.github/workflows/deploy-pages.yml` (quando configurado) |

---

## Regras Inegociáveis do Setor

1. **Zero Bundler / ES Modules Nativos**:
   - Todo JavaScript em `apps/pwa/js/` usa ES Modules padrão do navegador (`import`/`export`), sem Webpack/Vite/npm build.
2. **Fonte Única de Verdade do FSRS (`internal/srs` → `fsrs.wasm`)**:
   - Nunca reescreva fórmulas do FSRS em JavaScript. O PWA deve sempre chamar `MandarimFSRS.preview` e `MandarimFSRS.review` expostos pelo `cmd/wasm/main.go`.
   - Sempre que `internal/srs` ou `cmd/wasm` mudar, recompilar com `make wasm` (ou `make pwa-build`).
3. **Offline Real & Sync Idempotente**:
   - Revisões feitas offline são gravadas em IndexedDB e enviadas via RPC `sync_mobile_reviews` com `client_event_id` idempotente.
   - Minerações feitas offline no Pleco Mobile ficam na fila `pending_mines` até o próximo sync.
   - Áudios `.mp3` usam chaves ASCII seguras (`domain.SafeAudioStorageKey` / `public.safe_audio_storage_key`) no bucket `mandarim-audio`, com cache no Service Worker e fallback automático para `speechSynthesis` (`zh-CN`).
4. **Segurança na Data API do Supabase**:
   - Toda RPC consumida pelo PWA deve ser `SECURITY INVOKER`, respeitando RLS do usuário autenticado via Supabase Auth JWT — **nunca** expor `SUPABASE_SERVICE_ROLE_KEY` em `apps/pwa/`.
   - `apps/pwa/config.js` local não deve vazar credenciais privadas; usar `config.example.js` + injeção em runtime (`/pwa/config.js` localmente ou Repository Variables no GitHub Actions).
5. **Cache Busting do Service Worker**:
   - Ao alterar arquivos em `apps/pwa/` (HTML, CSS, JS ou `fsrs.wasm`), incrementar a versão de cache em `apps/pwa/sw.js` para garantir atualização limpa no celular.

---

## Verificação do Setor

```bash
make pwa-build
go test -v -race ./internal/srs/...
```
Validar sintaxe JS dos módulos ES modificados:
```bash
node --check apps/pwa/js/app.js apps/pwa/js/config.js apps/pwa/js/idb.js apps/pwa/js/fsrs.js apps/pwa/js/supabase.js apps/pwa/js/dictionary.js apps/pwa/js/games.js apps/pwa/js/writing.js apps/pwa/sw.js
```
Testar no preview local em `http://localhost:18760/pwa/` (incluindo simulação offline no DevTools).
