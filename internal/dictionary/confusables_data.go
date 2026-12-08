package dictionary

// ConfusablePair defines a pair of easily confused Hanzi with a Portuguese disambiguation note.
type ConfusablePair struct {
	A      string
	B      string
	Kind   string // "visual" | "phonetic"
	NotePT string
}

// CuratedConfusables returns high-frequency visual and phonetic look-alike pairs in Mandarin.
func CuratedConfusables() []ConfusablePair {
	return []ConfusablePair{
		// Grupo 我 / 找 / 伐 / 钱
		{A: "我", B: "找", Kind: "visual", NotePT: "我 (wǒ = eu) tem traço oblíquo no topo esquerdo; 找 (zhǎo = procurar) usa o radical de mão 扌"},
		{A: "我", B: "伐", Kind: "visual", NotePT: "我 (wǒ = eu) é uma só peça; 伐 (fá = atacar/cortar) tem pessoa 亻 + lança 戈"},
		{A: "找", B: "钱", Kind: "visual", NotePT: "找 (zhǎo = procurar) usa mão 扌; 钱 (qián = dinheiro) usa metal 钅 + dois traços horizontais"},
		{A: "钱", B: "线", Kind: "visual", NotePT: "钱 (qián = dinheiro) tem metal 钅; 线 (xiàn = linha/fio) tem seda 纟"},
		{A: "钱", B: "浅", Kind: "visual", NotePT: "钱 (qián = dinheiro) tem metal 钅; 浅 (qiǎn = raso/claro) tem água 氵"},

		// Clássicos HSK 1-3 de 1 traço de diferença
		{A: "买", B: "卖", Kind: "visual", NotePT: "买 (mǎi = comprar) não tem topo; 卖 (mài = vender) tem uma cruz 十 em cima ('tem algo a mais para vender')"},
		{A: "己", B: "已", Kind: "visual", NotePT: "己 (jǐ = si mesmo) é totalmente aberto à esquerda; 已 (yǐ = já) fecha metade da abertura"},
		{A: "已", B: "巳", Kind: "visual", NotePT: "已 (yǐ = já) é semiaberto; 巳 (sì) fecha totalmente o retângulo superior"},
		{A: "己", B: "巳", Kind: "visual", NotePT: "己 (jǐ = si mesmo) é aberto; 巳 (sì) é totalmente fechado no topo"},
		{A: "未", B: "末", Kind: "visual", NotePT: "未 (wèi = ainda não) tem o traço de cima mais curto; 末 (mò = fim) tem o traço de cima mais longo"},
		{A: "午", B: "牛", Kind: "visual", NotePT: "午 (wǔ = meio-dia) não atravessa o topo; 牛 (niú = boi) atravessa o traço superior ('chifre do boi')"},
		{A: "人", B: "入", Kind: "visual", NotePT: "人 (rén = pessoa) apoia a direita na esquerda; 入 (rù = entrar) inclina do topo direito para baixo"},
		{A: "人", B: "八", Kind: "visual", NotePT: "人 (rén = pessoa) toca os dois traços; 八 (bā = oito) deixa espaço separado no meio"},
		{A: "入", B: "八", Kind: "visual", NotePT: "入 (rù = entrar) une os traços no topo; 八 (bā = oito) mantém os dois traços separados"},
		{A: "土", B: "士", Kind: "visual", NotePT: "土 (tǔ = terra) tem a base mais larga; 士 (shì = erudito) tem o traço de cima mais largo"},
		{A: "日", B: "目", Kind: "visual", NotePT: "日 (rì = sol/dia) tem 1 traço interno; 目 (mù = olho) tem 2 traços internos"},
		{A: "日", B: "曰", Kind: "visual", NotePT: "日 (rì = sol) é estreito e alto; 曰 (yuē = dizer) é mais largo e achatado"},
		{A: "大", B: "太", Kind: "visual", NotePT: "大 (dà = grande) não tem ponto; 太 (tài = demais) ganha um ponto embaixo"},
		{A: "大", B: "犬", Kind: "visual", NotePT: "大 (dà = grande) é limpo; 犬 (quǎn = cão) tem o ponto acima à direita ('orelha do cão')"},
		{A: "太", B: "犬", Kind: "visual", NotePT: "太 (tài = demais) tem ponto embaixo; 犬 (quǎn = cão) tem ponto no alto à direita"},
		{A: "天", B: "夫", Kind: "visual", NotePT: "天 (tiān = céu) não atravessa o topo; 夫 (fū = marido/homem) atravessa o traço superior"},
		{A: "天", B: "无", Kind: "visual", NotePT: "天 (tiān = céu) abre para os lados; 无 (wú = sem) dobra a perna direita em gancho"},
		{A: "王", B: "玉", Kind: "visual", NotePT: "王 (wáng = rei) não tem ponto; 玉 (yù = jade) tem uma gota/pedra extra"},
		{A: "王", B: "主", Kind: "visual", NotePT: "王 (wáng = rei) tem 4 traços; 主 (zhǔ = dono/principal) tem um ponto aceso no topo"},
		{A: "住", B: "主", Kind: "visual", NotePT: "住 (zhù = morar) tem pessoa 亻 morando; 主 (zhǔ = principal/dono) não tem 亻"},
		{A: "住", B: "往", Kind: "visual", NotePT: "住 (zhù = morar) usa pessoa 亻 (1 traço oblíquo); 往 (wǎng = ir em direção) usa passo 彳 (2 traços)"},
		{A: "休", B: "体", Kind: "visual", NotePT: "休 (xiū = descansar: pessoa 亻 encostada na árvore 木); 体 (tǐ = corpo: tem um traço na raiz 本)"},
		{A: "左", B: "右", Kind: "visual", NotePT: "左 (zuǒ = esquerda) tem trabalho 工 embaixo; 右 (yòu = direita) tem boca 口 embaixo"},
		{A: "右", B: "石", Kind: "visual", NotePT: "右 (yòu = direita) cruza o traço superior; 石 (shí = pedra) não cruza o teto"},
		{A: "左", B: "在", Kind: "visual", NotePT: "左 (zuǒ = esquerda) termina com 工; 在 (zài = estar em) tem traço vertical à esquerda + terra 土"},
		{A: "千", B: "干", Kind: "visual", NotePT: "千 (qiān = mil) começa inclinado 丿; 干 (gān = seco/fazer) começa reto horizontal 一"},
		{A: "干", B: "于", Kind: "visual", NotePT: "干 (gān) tem haste reta; 于 (yú = em/para) termina com gancho 亅"},
		{A: "刀", B: "力", Kind: "visual", NotePT: "刀 (dāo = faca) não atravessa o topo; 力 (lì = força) atravessa o traço horizontal para cima"},
		{A: "力", B: "九", Kind: "visual", NotePT: "力 (lì = força) dobra para baixo à direita; 九 (jiǔ = nove) estica gancho para fora à direita"},
		{A: "贝", B: "见", Kind: "visual", NotePT: "贝 (bèi = concha/dinheiro) termina com dois apoios curtos; 见 (jiàn = ver) estica perna em gancho 乚"},
		{A: "今", B: "令", Kind: "visual", NotePT: "今 (jīn = hoje/agora) não tem ponto inferior; 令 (lìng = ordem/fazer) tem o ponto embaixo"},
		{A: "免", B: "兔", Kind: "visual", NotePT: "免 (miǎn = evitar/isentar) não tem ponto; 兔 (tù = coelho) tem o rabinho (ponto) à direita"},
		{A: "鸟", B: "乌", Kind: "visual", NotePT: "鸟 (niǎo = pássaro) tem o ponto do olho; 乌 (wū = corvo/escuro) é tão preto que não se vê o olho"},
		{A: "儿", B: "几", Kind: "visual", NotePT: "儿 (ér = filho) é aberto no topo; 几 (jī/jǐ = mesa/quantos) fecha o topo horizontal"},
		{A: "厂", B: "广", Kind: "visual", NotePT: "厂 (chǎng = fábrica) não tem ponto no topo; 广 (guǎng = amplo) tem ponto no telhado"},
		{A: "尸", B: "户", Kind: "visual", NotePT: "尸 (shī = corpo) não tem ponto superior; 户 (hù = porta/família) tem ponto no topo"},
		{A: "办", B: "为", Kind: "visual", NotePT: "办 (bàn = resolver) tem dois pontos laterais simétricos; 为 (wèi/wéi = para/ser) tem pontos inclinados"},
		{A: "瓜", B: "爪", Kind: "visual", NotePT: "瓜 (guā = melão) tem laço interno ム; 爪 (zhǎo = garra) são apenas traços retos"},
		{A: "看", B: "着", Kind: "visual", NotePT: "看 (kàn = olhar) é mão sobre olho 目; 着 (zhe/zháo) tem dois pontos de ovelha 丷 no topo"},
		{A: "爱", B: "受", Kind: "visual", NotePT: "爱 (ài = amar) tem amigo 友 embaixo; 受 (shòu = receber/sofrer) tem mão 又"},
		{A: "直", B: "真", Kind: "visual", NotePT: "直 (zhí = reto) repousa sobre uma linha reta 一; 真 (zhēn = verdadeiro) tem duas perninhas 八"},
		{A: "真", B: "具", Kind: "visual", NotePT: "真 (zhēn = verdadeiro) tem cruz 十 no topo; 具 (jù = ferramenta) é reto no topo"},
		{A: "东", B: "车", Kind: "visual", NotePT: "东 (dōng = leste) tem dois apoios laterais; 车 (chē = veículo) tem cruz vertical no centro"},
		{A: "书", B: "韦", Kind: "visual", NotePT: "书 (shū = livro) tem ponto à direita; 韦 (wéi = couro) tem linhas horizontais paralelas"},
		{A: "失", B: "矢", Kind: "visual", NotePT: "失 (shī = perder) atravessa o topo; 矢 (shǐ = flecha) não atravessa a cabeça"},

		// Pares Intermediários Clássicos (Troca de Radical / Mesmo Fonético)
		{A: "喝", B: "渴", Kind: "visual", NotePT: "喝 (hē = beber) precisa da boca 口; 渴 (kě = ter sede) precisa de água 氵"},
		{A: "很", B: "狠", Kind: "visual", NotePT: "很 (hěn = muito) usa passo 彳; 狠 (hěn = feroz/cruel) usa fera 犭"},
		{A: "拔", B: "拨", Kind: "visual", NotePT: "拔 (bá = arrancar) tem 友 + ponto; 拨 (bō = discar/mover) tem 发 à direita"},
		{A: "候", B: "侯", Kind: "visual", NotePT: "候 (hòu = esperar, em 时候) tem um pequeno traço vertical no meio; 侯 (hóu = marquês) não tem"},
		{A: "她", B: "他", Kind: "phonetic", NotePT: "她 (tā = ela, mulher 女) vs 他 (tā = ele, pessoa 亻): mesmo som tā!"},
		{A: "他", B: "它", Kind: "phonetic", NotePT: "他 (tā = ele, pessoa 亻) vs 它 (tā = isso/animal, teto 宀): mesmo som tā!"},
		{A: "哪", B: "那", Kind: "visual", NotePT: "哪 (nǎ = qual/onde? pergunta com boca 口) vs 那 (nà = aquele, afirmação sem 口)"},

		// Família 青 (qīng)
		{A: "请", B: "清", Kind: "phonetic", NotePT: "请 (qǐng = por favor, fala 讠) vs 清 (qīng = água limpa 氵)"},
		{A: "情", B: "晴", Kind: "phonetic", NotePT: "情 (qíng = sentimento, coração 忄) vs 晴 (qíng = dia de sol 日)"},
		{A: "晴", B: "睛", Kind: "visual", NotePT: "晴 (qíng = ensolarado, sol 日) vs 睛 (jīng = olho/pupila 目 com 2 traços dentro)"},
		{A: "请", B: "情", Kind: "phonetic", NotePT: "请 (qǐng = pedir, fala 讠) vs 情 (qíng = emoção, coração 忄)"},

		// Família 包 (bāo) & 门 (mén) & 快 (kuài)
		{A: "抱", B: "饱", Kind: "phonetic", NotePT: "抱 (bào = abraçar com a mão 扌) vs 饱 (bǎo = saciado de comida 饣)"},
		{A: "跑", B: "泡", Kind: "phonetic", NotePT: "跑 (pǎo = correr com o pé ⻊) vs 泡 (pào = bolha/chá com água 氵)"},
		{A: "间", B: "问", Kind: "visual", NotePT: "间 (jiān = espaço/tempo: sol 日 no portão 门) vs 问 (wèn = perguntar: boca 口 no portão 门)"},
		{A: "问", B: "闻", Kind: "visual", NotePT: "问 (wèn = perguntar com a boca 口) vs 闻 (wén = ouvir/cheirar com a orelha 耳)"},
		{A: "快", B: "块", Kind: "phonetic", NotePT: "快 (kuài = rápido, mente 忄) vs 块 (kuài = pedaço/yuan, terra 土)"},
		{A: "快", B: "筷", Kind: "phonetic", NotePT: "快 (kuài = rápido) vs 筷 (kuài = hashi de bambu ⺮)"},
		{A: "蓝", B: "篮", Kind: "phonetic", NotePT: "蓝 (lán = azul, planta de anil 艹) vs 篮 (lán = cesta/basquete de bambu ⺮)"},
	}
}
