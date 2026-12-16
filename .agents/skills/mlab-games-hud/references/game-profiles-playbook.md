# Playbook de Jogos Específicos & Voicelines (`mlab-games-hud`)

Este documento registra peculiaridades técnicas, perfis recomendados e ideias de vocabulário/voicelines por jogo no **Mandarim Lab**. Atualize-o sempre que um novo jogo receber ajustes no `mandarim-hud` ou novos packs de falas.

---

## 1. Matriz de Diagnóstico Rápido (Linux / Wayland / COSMIC)

| Sintoma | Causa Provável | Solução Recomendada |
| :--- | :--- | :--- |
| Overlay some atrás do jogo em tela cheia | Jogo em *Exclusive Fullscreen* ou camada `layer-shell` abaixo | Trocar jogo para *Borderless Windowed* e confirmar `gtk-layer-shell` em `LAYER_OVERLAY` |
| Cliques não chegam no jogo | Modo interativo ligado ou máscara Cairo vazia não aplicada | Alternar `mandarim-hud ctl toggle-interactive` (`Alt+Shift+I`) e checar `cairo.Region()` em `overlay.py` |
| OCR confunde Hanzi estilizado / com brilho | Fonte artística com contorno/sombra ou texto pequeno | Recortar região mais justa (`slurp`), testar upscale 1.5x–2x e binarização adaptativa antes do RapidOCR |
| Caixas AR antigas ficam "presas" na tela | Cena mudou mas não houve novo texto substituindo a box | Implementar/configurar TTL de expiração por perfil + limpeza automática em frame-diff alto |
| Lag ou alto uso de CPU durante combate | Auto-OCR rodando com intervalo curto demais | Pausar Auto-OCR (`toggle-auto`) em combate e usar `capture-full` (`[`) ou `capture` (`]`) sob demanda |
| Menus repetidos demoram a traduzir | CTranslate2 recalculando texto idêntico | Ativar/implementar cache persistente de traduções CT2 no SQLite (`data/local/mandarim.db`) |

---

## 2. Perfis & Notas por Jogo

### Arknights: Endfield (`-p endfield`)
- **Perfil de Execução**: Preferir `--standalone` com atalhos do COSMIC (`mandarim-hud ctl ...`) e `evdev` desligado por segurança com anti-cheat.
- **Peculiaridades de UI / Texto**:
  - Diálogos narrativos têm caixa de legenda previsível na parte inferior (ótimo para região fixa via `slurp` + Auto-OCR).
  - Telas de menu, habilidades, itens e lore usam texto espalhado em colunas (melhor capturado sob demanda com `capture-full` no modo `inplace` AR).
  - Contém muitos termos de ficção científica / lore próprios (*Endfield*, facções, habilidades) que se beneficiam de um **glossário de overrides por perfil** antes da tradução neural.
- **Ideias de Voicelines & Estudo**:
  - Gravar/catalogar falas recorrentes de operadores, combate, menu de base e frases-assinatura ouvidas durante a campanha para virar pack no `/games`.

### Overwatch (`-p overwatch`)
- **Perfil de Execução**: **Estritamente `--standalone`** sem wrapper na Steam/Battle.net e sem `evdev` (anti-cheat competitivo).
- **Peculiaridades de UI / Texto**:
  - Partidas são rápidas demais para Auto-OCR contínuo; o valor principal está em **menus/galeria de heróis**, **legendas/diálogos pré-partida** e **treinamento de escuta das voicelines em mandarim** fora da partida.
- **Personagens & Voicelines de Interesse**:
  - **Mei (美)** — falas icônicas em mandarim (ex.: *ultimate* `冻住，不许走！`, interações e cumprimentos).
  - **Anran** — falas em chinês e expressões de combate/interação para catalogar no banco de voicelines.
  - *Outros heróis com linhas em mandarim ou dublagem completa em `zh-CN`*: usar o futuro **Banco de Voicelines** para treinar escuta real (velocidade nativa + entonação emocional) e destravar os Hanzi dessas falas no FSRS.

---

## 3. Template para Adicionar um Novo Jogo

Ao diagnosticar um novo jogo, adicione uma seção acima com:
1. **Nome do Perfil (`-p <slug>`)** e modo seguro (`--standalone` vs wrapper).
2. **Tipo de Texto predominante**: legenda inferior fixa, balões espalhados, menus densos ou áudio/voicelines.
3. **Problemas encontrados & Workarounds**: resolução, fonte, contraste, glossário de termos próprios.
4. **Pack de Frases / Voicelines** desejado para o módulo `/games`.
