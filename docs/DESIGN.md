# Regras de design do Mandarim Lab

## Concorrência em Go

- Use goroutines para tarefas independentes, como amostrar a tela enquanto outro worker faz OCR, analisar o dicionário enquanto o tradutor responde e processar arquivos de mídia em paralelo. Use operações síncronas quando o chamador precisa do resultado imediato ou quando a tarefa já é serial por natureza.
- Cada goroutine de longa duração tem um dono, um contexto cancelável e um ponto de encerramento. O dono cancela o trabalho, aguarda o término e então fecha banco, conexões e processos. Use um único `Wait` por processo filho.
- Limite o trabalho em voo. Use um pool com número conhecido de workers para lotes, uma fila curta para atalhos e uma fila de um quadro para OCR automático. A próxima captura pode substituir a que ainda aguarda na fila.
- Passar um contexto a uma goroutine é parte do contrato. Esperas por fila, vaga ou nova tentativa precisam reagir ao cancelamento. Um mutex protege estado compartilhado. Trabalho de rede e espera por workers acontecem fora do mutex de estado.
- Mantenha o ajuste do estado do estudo e o registro da operação na mesma transação. O SQLite local usa uma conexão por processo. Distribua em goroutines as tarefas ao redor da transação, como leituras de rede ou decodificação.
- Teste cancelamento, chamadas iguais em paralelo, resultado antigo que chega depois do novo e saída limpa. Use `make test` com o detector de condições de corrida.

## Leitor de tela e traduções

- Verifique diferenças de imagem antes de enviar OCR. Compare também texto e posição das caixas reconhecidas. Uma caixa que muda de posição precisa atualizar o overlay mesmo se a tradução estiver em cache.
- Traduza o menor trecho que preserva o contexto, normalmente uma linha ou caixa do OCR. Reaproveite o mesmo trecho no cache limitado por provedor, modelo e par de idiomas. Chamadas simultâneas para o mesmo trecho aguardam um resultado compartilhado.
- Uma alteração de texto exige nova tradução para a caixa alterada. As outras caixas reaproveitam suas traduções enquanto estiverem no cache. Uma captura manual invalida o trabalho automático anterior.
- Mantenha o HUD capaz de capturar, analisar e minerar offline. As etapas de leitura e segmentação continuam em Go. O sidecar continua responsável pela inferência de OCR e tradução.

## Paridade de estudo e dados pessoais

- O FSRS em Go é a fonte das notas e intervalos. O PWA usa o mesmo motor via WebAssembly. Compare mudanças na fila com os dois frontends e valide a atualização do Service Worker.
- Os limites diários usam o dia UTC. Combine revisões do servidor e do dispositivo pelo ID do evento para contar cada revisão uma vez. Os dois aparelhos conciliam o que ocorreu offline quando reconectam.
- No Leitor, presença na fila e domínio têm significados diferentes. Para contar um Hanzi ou uma palavra como dominado, exija uma revisão e a estabilidade mínima configurada.
- Grave conteúdo pessoal fora do catálogo público, com tipo, dono e ID estável. Textos ficam na biblioteca pessoal. Frases próprias podem entrar na Jornada normal, sempre com o marcador **Minha frase**, e também têm uma vista dedicada.
- A remoção de conteúdo pessoal grava um marcador sincronizável. Atualizações anteriores à remoção perdem para esse marcador. A versão mais recente resolve conflitos entre edições dos dois aparelhos.
- Grave o progresso de jogo por dispositivo e por frase. Some tentativas de dispositivos diferentes e combine o nível de domínio mais alto. Reaplicar uma versão da mesma origem não duplica XP nem tentativas.
- Ao integrar geração ou tutoria por IA, registre a origem do material sugerido. Identifique-o na interface e permita revisar ou remover o que tiver sido salvo na biblioteca.
