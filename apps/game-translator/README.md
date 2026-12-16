# Mandarim HUD — "Language Reactor para Jogos" (`apps/game-translator/`)

Overlay Wayland transparente **sem moldura e com *blur* fosco** (`gtk-layer-shell` + `webkit2gtk-4.1` + Cairo *click-through*), com ativação estilo **MangoHud** e gravação 100% offline/local-first direto em `data/local/mandarim.db` (o sync com a nuvem acontece apenas quando você abre o app principal `./bin/api` fora do jogo).

---

## Como ativar nos jogos

1. Compile os binários:
   ```bash
   make build
   ```
2. *(Opcional, para OCR + Tradução local CTranslate2)* Instale a `.venv` isolada:
   ```bash
   make game-hud-setup
   ```
3. **Perfis nomeados (`-p`) e Perfil Padrão:**
   ```bash
   # Usar um perfil específico (ex.: segundo monitor sem overlay, ou perfil por jogo)
   ./bin/mandarim-hud -p endfield --standalone

   # Alterar o perfil padrão permanente (sem precisar passar -p depois)
   ./bin/mandarim-hud --set-default endfield

   # Listar perfis salvos e qual está como padrão
   ./bin/mandarim-hud --list-profiles
   ```
4. **Na Steam / Lutris / Heroic (se quiser usar como wrapper):**
   ```bash
   "/mnt/Jogos/Mandarim Lab/bin/mandarim-hud" -p endfield %command%
   ```
   *(Para jogos com anti-cheat mais restritivo, prefira rodar o HUD **separado** da Steam via `--standalone` e com `evdev` desligado — padrão seguro de fábrica — usando atalhos do COSMIC com `mandarim-hud ctl`.)*

---

## Modo Sem Cursor (Click-Through) & Comandos Globais

Por padrão, o overlay nasce **sem moldura, sem barra de botões e puramente visual (`click-through` via `cairo.Region()`)**: mesmo em jogos que prendem o cursor na janela em tela cheia, seus cliques e movimentos de mouse passam direto para o jogo.

Para controlar o HUD sem sair do jogo, há **3 caminhos integrados**:

1. **Comandos globais via `mandarim-hud ctl <comando>` (COSMIC / Terminal):**
   Nos **Atalhos Personalizados do COSMIC**, aponte qualquer tecla para:
   ```bash
   "/mnt/Jogos/Mandarim Lab/bin/mandarim-hud" ctl <comando>
   ```
2. **Atalhos globais diretos via Linux `evdev` (`/dev/input/event*`):**
   Se seu usuário tiver leitura em `/dev/input/event*` (`sudo usermod -aG input $USER` + relogin), o próprio `mandarim-hud` captura os atalhos mesmo com o jogo em tela cheia.
3. **Painel ao vivo fora do jogo (`http://127.0.0.1:18765/control`) e Editor Web (`/game-hud`):**
   - Enquanto o jogo roda, abra `http://127.0.0.1:18765/control` no navegador (ou segundo monitor) para clicar nos botões, testar legendas e navegar no histórico.
   - Para editar visual (blur, opacidade, fontes) e remapear todos os atalhos padrão fora do jogo, acesse **`http://localhost:18760/game-hud`** no Web App principal (salva em `data/local/game_hud_config.json`).

### Lista de Comandos & Atalhos Padrão

| Ação | Comando `ctl` | Atalho Padrão | Função |
| :--- | :--- | :--- | :--- |
| Capturar tela toda | `capture-full` | `[` | Captura a tela inteira (`grim` + OCR) sem precisar marcar região |
| Capturar região marcada | `capture` | `]` | Captura apenas a área selecionada |
| Ativar / Desativar HUD | `toggle-visible` | `Alt+Shift+C` | Liga/desliga o overlay e pausa o Auto-OCR enquanto desativado |
| Auto-OCR híbrido | `toggle-auto` | `Alt+Shift+A` | Liga/pausa a leitura automática por mudança de quadro |
| Cobrir / Acima | `toggle-mode` | `Alt+Shift+M` | Alterna entre tampar a legenda original ou flutuar acima |
| Cores Raio-X | `toggle-xray` | `Alt+Shift+X` | Cicla Gramática → Meu SRS → Sem cores |
| Passivo / Clicável | `toggle-interactive` | `Alt+Shift+I` | Libera cliques/toolbar no HUD ou volta para *click-through* |
| Palavra anterior / próxima | `prev-word` / `next-word` | `Alt+Shift+Left` / `Right` | Navega pelas palavras e abre o popup 3 camadas sem mouse |
| Legenda anterior / próxima | `prev-line` / `next-line` | `Alt+Shift+Up` / `Down` | Navega pelo histórico da sessão (até 30 falas) |
| Minerar Palavra + Frase | `mine-word` | `Alt+Shift+S` | Salva a palavra selecionada em `sync_outbox` (`game_ocr`) |
| Minerar Hanzi | `mine-hanzi` | `Alt+Shift+H` | Salva o Hanzi selecionado em `sync_outbox` (`game_ocr`) |
| Ouvir Áudio | `play-audio` | `Alt+Shift+P` | Toca `.mp3` local ou TTS da seleção |
| Trocar idioma | `cycle-lang` | `Alt+Shift+L` | Cicla `ZH→EN` → `ZH→PT` → `Off` |
| Selecionar região | `select-region` | `Alt+Shift+R` | Abre `slurp` para marcar a caixa da legenda |
