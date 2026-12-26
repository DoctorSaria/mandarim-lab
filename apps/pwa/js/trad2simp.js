const CURATED_PHRASES = {
  "頭髮": "头发",
  "發現": "发现",
  "出發": "出发",
  "發生": "发生",
  "發展": "发展",
  "乾淨": "干净",
  "餅乾": "饼干",
  "以後": "以后",
  "後來": "后来",
  "皇后": "皇后",
  "裡面": "里面",
  "這裡": "这里",
  "哪裡": "哪里",
  "那裡": "那里",
  "什麼": "什么",
  "為什麼": "为什么",
  "台灣": "台湾",
  "臺灣": "台湾",
  "圖書館": "图书馆",
  "喜歡": "喜欢",
  "怎麼": "怎么",
  "沒關係": "没关系",
  "對不起": "对不起",
  "請問": "请问",
  "謝謝": "谢谢",
  "著名": "著名",
  "著作": "著作",
  "著者": "著者",
  "名著": "名著",
  "原著": "原著",
  "巨著": "巨著",
  "合著": "合著",
  "专著": "专著",
  "專著": "专著",
  "译著": "译著",
  "譯著": "译著",
  "编著": "编著",
  "編著": "编著",
  "显著": "显著",
  "顯著": "显著",
  "土著": "土著",
  "著称": "著称",
  "著稱": "著称",
  "卓著": "卓著",
  "乾坤": "乾坤",
  "乾隆": "乾隆",
};

const CURATED_CHARS = {
  "這": "这", "來": "来", "說": "说", "時": "时", "為": "为", "爲": "为",
  "嗎": "吗", "們": "们", "個": "个", "學": "学", "體": "体", "躰": "体",
  "愛": "爱", "開": "开", "門": "门", "車": "车", "書": "书", "買": "买",
  "賣": "卖", "電": "电", "話": "话", "語": "语", "見": "见", "覺": "觉",
  "發": "发", "髮": "发", "乾": "干", "幹": "干", "後": "后", "裡": "里",
  "裏": "里", "臺": "台", "檯": "台", "颱": "台", "麼": "么", "沒": "没",
  "對": "对", "謝": "谢", "請": "请", "問": "问", "聽": "听", "讀": "读",
  "寫": "写", "給": "给", "讓": "让", "還": "还", "過": "过", "進": "进",
  "點": "点", "現": "现", "經": "经", "會": "会", "應": "应", "該": "该",
  "當": "当", "從": "从", "與": "与", "無": "无", "將": "将", "著": "着",
  "樣": "样", "種": "种", "間": "间", "題": "题", "難": "难", "東": "东",
  "長": "长", "張": "张", "國": "国", "圖": "图", "館": "馆", "飯": "饭",
  "麵": "面", "魚": "鱼", "鳥": "鸟", "馬": "马", "風": "风", "雲": "云",
  "飛": "飞", "機": "机", "場": "场", "氣": "气", "熱": "热", "歲": "岁",
  "幾": "几", "兩": "两", "萬": "万", "錢": "钱", "塊": "块", "銀": "银",
  "號": "号", "網": "网", "視": "视", "樂": "乐", "歡": "欢", "興": "兴",
  "認": "认", "識": "识", "練": "练", "習": "习", "準": "准", "備": "备",
  "幫": "帮", "關": "关", "係": "系", "繫": "系", "結": "结", "實": "实",
  "際": "际", "確": "确", "選": "选", "變": "变", "產": "产", "業": "业",
  "務": "务", "員": "员", "師": "师", "醫": "医", "藥": "药", "頭": "头",
  "臉": "脸", "腳": "脚", "腦": "脑", "衛": "卫", "潔": "洁", "淨": "净",
  "濕": "湿", "滿": "满", "漢": "汉", "灣": "湾", "廣": "广", "華": "华",
  "術": "术", "藝": "艺", "樓": "楼", "層": "层", "橋": "桥", "郵": "邮",
  "區": "区", "環": "环", "園": "园", "樹": "树", "葉": "叶", "雞": "鸡",
  "豬": "猪", "貓": "猫", "鮮": "鲜", "餓": "饿", "飽": "饱", "飲": "饮",
  "湯": "汤", "煙": "烟", "菸": "烟", "燈": "灯", "燒": "烧", "盤": "盘",
  "鍋": "锅", "櫃": "柜", "傘": "伞", "褲": "裤", "襪": "袜", "裝": "装",
  "顏": "颜", "寶": "宝", "貴": "贵", "窮": "穷", "費": "费", "貨": "货",
  "資": "资", "財": "财", "規": "规", "條": "条", "約": "约", "協": "协",
  "議": "议", "論": "论", "談": "谈", "評": "评", "價": "价", "證": "证",
  "據": "据", "錄": "录", "檔": "档", "報": "报", "紙": "纸", "雜": "杂",
  "聞": "闻", "傳": "传", "達": "达", "運": "运", "轉": "转", "動": "动",
  "續": "续", "斷": "断", "絕": "绝", "離": "离", "閉": "闭", "鎖": "锁",
  "緊": "紧", "鬆": "松", "寬": "宽", "軟": "软", "圓": "圆", "彎": "弯",
  "淺": "浅", "濃": "浓", "響": "响", "聲": "声", "亂": "乱", "煩": "烦",
  "憂": "忧", "慮": "虑", "驚": "惊", "嚇": "吓", "憤": "愤", "戀": "恋",
  "禮": "礼", "節": "节", "慶": "庆", "賀": "贺", "紀": "纪", "歷": "历",
  "統": "统", "誰": "谁", "於": "于", "餘": "余", "範": "范", "錶": "表",
  "緻": "致", "眾": "众", "衆": "众", "羣": "群", "線": "线", "綫": "线",
  "夠": "够", "眞": "真", "敎": "教",
};

const JP_SHINJITAI_MAP = {
  "亜": ["亚", "亞"], "悪": ["恶", "惡"], "圧": ["压", "壓"], "囲": ["围", "圍"],
  "為": ["为", "為"], "壱": ["壹", "壹"], "栄": ["荣", "榮"], "円": ["圆", "圓"],
  "塩": ["盐", "鹽"], "奥": ["奥", "奧"], "応": ["应", "應"], "欧": ["欧", "歐"],
  "殴": ["殴", "毆"], "穏": ["稳", "穩"], "仮": ["假", "假"], "価": ["价", "價"],
  "画": ["画", "畫"], "会": ["会", "會"], "絵": ["绘", "繪"], "拡": ["扩", "擴"],
  "覚": ["觉", "覺"], "楽": ["乐", "樂"], "陥": ["陷", "陷"], "渇": ["渴", "渴"],
  "巻": ["卷", "卷"], "寛": ["宽", "寬"], "勧": ["劝", "勸"], "歓": ["欢", "歡"],
  "観": ["观", "觀"], "気": ["气", "氣"], "帰": ["归", "歸"], "犠": ["牺", "犧"],
  "戯": ["戏", "戲"], "拠": ["据", "據"], "挙": ["举", "舉"], "暁": ["晓", "曉"],
  "勲": ["勋", "勳"], "薫": ["熏", "薰"], "渓": ["溪", "溪"], "経": ["经", "經"],
  "軽": ["轻", "輕"], "掲": ["揭", "揭"], "蛍": ["萤", "螢"], "鶏": ["鸡", "雞"],
  "検": ["检", "檢"], "剣": ["剑", "劍"], "圏": ["圈", "圈"], "権": ["权", "權"],
  "厳": ["严", "嚴"], "広": ["广", "廣"], "黒": ["黑", "黑"], "歳": ["岁", "歲"],
  "済": ["济", "濟"], "斎": ["斋", "齋"], "剤": ["剂", "劑"], "雑": ["杂", "雜"],
  "産": ["产", "產"], "桟": ["栈", "棧"], "残": ["残", "殘"], "歯": ["齿", "齒"],
  "児": ["儿", "兒"], "辞": ["辞", "辭"], "湿": ["湿", "濕"], "実": ["实", "實"],
  "釈": ["释", "釋"], "従": ["从", "從"], "渋": ["涩", "澀"], "獣": ["兽", "獸"],
  "縦": ["纵", "縱"], "処": ["处", "處"], "証": ["证", "證"], "称": ["称", "稱"],
  "焼": ["烧", "燒"], "乗": ["乘", "乘"], "剰": ["剩", "剩"], "浄": ["净", "淨"],
  "畳": ["叠", "疊"], "嬢": ["娘", "孃"], "譲": ["让", "讓"], "醸": ["酿", "釀"],
  "嘱": ["嘱", "囑"], "慎": ["慎", "愼"], "粋": ["粹", "粹"], "酔": ["醉", "醉"],
  "穂": ["穗", "穗"], "図": ["图", "圖"], "瀬": ["濑", "瀨"], "摂": ["摄", "攝"],
  "節": ["节", "節"], "銭": ["钱", "錢"], "繊": ["纤", "纖"], "専": ["专", "專"],
  "戦": ["战", "戰"], "禅": ["禅", "禪"], "挿": ["插", "插"], "巣": ["巢", "巢"],
  "捜": ["搜", "搜"], "総": ["总", "總"], "騒": ["骚", "騷"], "増": ["增", "增"],
  "蔵": ["藏", "藏"], "臓": ["脏", "臟"], "続": ["续", "續"], "荘": ["庄", "莊"],
  "対": ["对", "對"], "帯": ["带", "帶"], "滝": ["泷", "瀧"], "択": ["择", "擇"],
  "沢": ["泽", "澤"], "単": ["单", "單"], "弾": ["弹", "彈"], "団": ["团", "團"],
  "鋳": ["铸", "鑄"], "庁": ["厅", "廳"], "徴": ["征", "徵"], "聴": ["听", "聽"],
  "鎮": ["镇", "鎮"], "逓": ["递", "遞"], "鉄": ["铁", "鐵"], "転": ["转", "轉"],
  "伝": ["传", "傳"], "闘": ["斗", "鬥"], "徳": ["德", "德"], "読": ["读", "讀"],
  "呑": ["吞", "吞"], "縄": ["绳", "繩"], "弐": ["贰", "貳"], "悩": ["恼", "惱"],
  "脳": ["脑", "腦"], "廃": ["废", "廢"], "拝": ["拜", "拜"], "売": ["卖", "賣"],
  "抜": ["拔", "拔"], "発": ["发", "發"], "髪": ["发", "髮"], "払": ["拂", "拂"],
  "仏": ["佛", "佛"], "変": ["变", "變"], "辺": ["边", "邊"], "歩": ["步", "步"],
  "舗": ["铺", "鋪"], "毎": ["每", "每"], "満": ["满", "滿"], "麺": ["面", "麵"],
  "黙": ["默", "默"], "戻": ["戾", "戾"], "訳": ["译", "譯"], "薬": ["药", "藥"],
  "揺": ["摇", "搖"], "様": ["样", "樣"], "謡": ["谣", "謠"], "頼": ["赖", "賴"],
  "竜": ["龙", "龍"], "猟": ["猎", "獵"], "緑": ["绿", "綠"], "涙": ["泪", "淚"],
  "霊": ["灵", "靈"], "暦": ["历", "曆"], "歴": ["历", "歷"], "齢": ["龄", "齡"],
  "隣": ["邻", "鄰"], "錬": ["炼", "鍊"], "労": ["劳", "勞"], "録": ["录", "錄"],
  "恵": ["惠", "惠"], "駅": ["驿", "驛"], "桜": ["樱", "櫻"], "氷": ["冰", "冰"],
};
for (const [k, [simp, trad]] of Object.entries(JP_SHINJITAI_MAP)) {
  if (k === simp || (trad && k === trad)) delete JP_SHINJITAI_MAP[k];
}

const phraseMap = new Map(Object.entries(CURATED_PHRASES));
const charMap = new Map(Object.entries(CURATED_CHARS));
const tradHanziMap = new Map();
let maxPhraseLen = 3;

export function hydrateTradConverter(hanziList = [], vocabList = []) {
  const seenSimplified = new Set();
  for (const h of hanziList || []) {
    if (h?.literal) seenSimplified.add(h.literal);
  }
  for (const v of vocabList || []) {
    for (const ch of Array.from(String(v?.simplified || ""))) {
      if (/[\u4E00-\u9FFF]/.test(ch)) seenSimplified.add(ch);
    }
  }

  for (const h of hanziList || []) {
    if (!h?.literal || !h?.traditional || h.traditional === h.literal) continue;
    const tr = Array.from(h.traditional);
    const sr = Array.from(h.literal);
    if (tr.length === 1 && sr.length === 1) {
      if (!tradHanziMap.has(tr[0])) tradHanziMap.set(tr[0], sr[0]);
      if (!seenSimplified.has(tr[0]) && !charMap.has(tr[0])) {
        charMap.set(tr[0], sr[0]);
      }
    }
  }

  for (const v of vocabList || []) {
    if (!v?.simplified || !v?.traditional || v.traditional === v.simplified) continue;
    const tr = Array.from(v.traditional);
    const sr = Array.from(v.simplified);
    if (tr.length !== sr.length) continue;
    if (tr.length >= 2 && tr.length <= 10 && !Object.prototype.hasOwnProperty.call(CURATED_PHRASES, v.traditional)) {
      phraseMap.set(v.traditional, v.simplified);
      if (tr.length > maxPhraseLen) maxPhraseLen = tr.length;
    }
    for (let i = 0; i < tr.length; i++) {
      if (tr[i] !== sr[i] && !seenSimplified.has(tr[i]) && !charMap.has(tr[i])) {
        charMap.set(tr[i], sr[i]);
      }
    }
  }
}

export function analyzeScriptVariant(text) {
  const raw = String(text || "");
  if (!raw) return { original: raw, simplified: raw, kind: "", label_pt: "", mappings: [] };
  const chars = Array.from(raw);
  const n = chars.length;
  const out = [];
  const mappings = [];
  const seen = new Set();
  let hasTrad = false;
  let hasJP = false;

  const record = (orig, simp, trad, kind) => {
    if (!orig || !simp || orig === simp) return;
    if (kind === "japanese") hasJP = true;
    else if (kind === "traditional") hasTrad = true;
    if (seen.has(orig)) return;
    seen.add(orig);
    mappings.push({
      original: orig,
      simplified: simp,
      traditional: trad && trad !== orig && trad !== simp ? trad : "",
      kind,
    });
  };

  for (let i = 0; i < n; ) {
    const ch = chars[i];
    if (!/[\u4E00-\u9FFF]/.test(ch)) {
      out.push(ch);
      i++;
      continue;
    }

    let matched = false;
    const lim = Math.min(maxPhraseLen, n - i);
    for (let l = lim; l >= 2; l--) {
      const sub = chars.slice(i, i + l).join("");
      const repl = phraseMap.get(sub);
      if (repl) {
        out.push(repl);
        const rr = Array.from(repl);
        if (rr.length === l) {
          for (let k = 0; k < l; k++) {
            if (chars[i + k] !== rr[k]) record(chars[i + k], rr[k], chars[i + k], "traditional");
          }
        }
        i += l;
        matched = true;
        break;
      }
    }
    if (matched) continue;

    const jp = Object.prototype.hasOwnProperty.call(JP_SHINJITAI_MAP, ch) ? JP_SHINJITAI_MAP[ch] : null;
    if (jp) {
      out.push(jp[0]);
      record(ch, jp[0], jp[1], "japanese");
      i++;
      continue;
    }

    const trRepl = charMap.get(ch) || tradHanziMap.get(ch);
    if (trRepl && trRepl !== ch) {
      out.push(trRepl);
      record(ch, trRepl, ch, "traditional");
      i++;
      continue;
    }

    out.push(ch);
    i++;
  }

  let kind = "";
  let label_pt = "";
  if (hasTrad && hasJP) {
    kind = "mixed";
    label_pt = "Versão tradicional e japonesa";
  } else if (hasJP) {
    kind = "japanese";
    label_pt = "Versão japonesa (Shinjitai)";
  } else if (hasTrad) {
    kind = "traditional";
    label_pt = "Versão tradicional";
  }

  return { original: raw, simplified: out.join(""), kind, label_pt, mappings };
}

export function toSimplified(text) {
  const raw = String(text || "");
  if (!raw) return raw;
  const chars = Array.from(raw);
  const n = chars.length;
  const out = [];

  for (let i = 0; i < n; ) {
    const ch = chars[i];
    if (!/[\u4E00-\u9FFF]/.test(ch)) {
      out.push(ch);
      i++;
      continue;
    }

    let matched = false;
    const lim = Math.min(maxPhraseLen, n - i);
    for (let l = lim; l >= 2; l--) {
      const sub = chars.slice(i, i + l).join("");
      const repl = phraseMap.get(sub);
      if (repl) {
        out.push(repl);
        i += l;
        matched = true;
        break;
      }
    }
    if (matched) continue;

    const jp = Object.prototype.hasOwnProperty.call(JP_SHINJITAI_MAP, ch) ? JP_SHINJITAI_MAP[ch] : null;
    if (jp) {
      out.push(jp[0]);
    } else {
      out.push(charMap.get(ch) || ch);
    }
    i++;
  }
  return out.join("");
}
