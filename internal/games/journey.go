package games

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// Supported journey formats, challenge types, and comprehension tracks.
const (
	FormatMixed    = "mixed"
	FormatAssemble = "assemble"
	FormatCloze    = "cloze"
	FormatTyping   = "typing"

	ChallengeAssemble = "assemble"
	ChallengeCloze    = "cloze"
	ChallengeTyping   = "typing"

	TrackAuto          = "auto"
	TrackConsolidation = "consolidation"
	TrackExpansion     = "expansion"
	TrackChallenge     = "challenge"
	TrackCustom        = "custom"
)

// JourneyOptions configures how a progressive sentence game session is generated.
type JourneyOptions struct {
	Format string
	Track  string
	Count  int
	Seed   int64
	Now    time.Time
}

type evaluatedCandidate struct {
	cand         supabase.GameCandidateSentence
	fullTokens   []SentenceTokenChip
	knownPercent int
	unknownCount int
	hasPT        bool
	onCooldown   bool
	bucket       string
}

// BuildJourneySession creates a non-repetitive, progressive Mandarin sentence session
// combining sentence assembly (with distractors), cloze blanks, and Mainland typing.
func BuildJourneySession(
	candidates []supabase.GameCandidateSentence,
	engine *dictionary.Engine,
	known *dictionary.UserKnownSnapshot,
	opts JourneyOptions,
) GameSession {
	format := normalizeFormat(opts.Format)
	track := normalizeTrack(opts.Track)
	if opts.Count <= 0 {
		opts.Count = 10
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	}

	sess := GameSession{
		Mode:     ModeJourney,
		Title:    "Jornada Progressiva de Frases",
		Subtitle: "Consolide o que já sabe, destrave palavras novas no contexto (i+1) e pratique escrita em Putonghua.",
	}
	if engine == nil || len(candidates) == 0 {
		return sess
	}

	rng := rand.New(rand.NewSource(opts.Seed))

	var allDistractorChips []SentenceTokenChip
	seenDistractor := make(map[string]struct{}, 128)
	seenTextIdx := make(map[string]int, len(candidates))
	var evaluated []evaluatedCandidate

	for _, cand := range candidates {
		cand.ChineseText = engine.ToSimplified(cand.ChineseText)
		hasPT := strings.TrimSpace(cand.TranslationPT) != ""
		hasEN := strings.TrimSpace(cand.TranslationEN) != ""
		if cand.Source != "custom" && !hasPT && !hasEN {
			continue
		}

		toks := engine.Segment(cand.ChineseText, known)
		chips, knownPct, unknownWords := buildTokenChips(toks, known)

		minToks, maxToks := 4, 9
		if cand.Source == "custom" {
			minToks, maxToks = 2, 14
		}
		if len(chips) < minToks || len(chips) > maxToks {
			continue
		}
		if cand.Source != "custom" && unknownWords > 4 {
			continue
		}

		for _, ch := range chips {
			if _, ok := seenDistractor[ch.Text]; !ok {
				seenDistractor[ch.Text] = struct{}{}
				d := ch
				d.IsDistractor = true
				allDistractorChips = append(allDistractorChips, d)
			}
		}

		onCooldown := cand.Progress.PassCount > 0 &&
			!cand.Progress.LastSeenAt.IsZero() &&
			opts.Now.Sub(cand.Progress.LastSeenAt) < 7*24*time.Hour

		bucket := classifyCandidateBucket(cand.Source, knownPct, unknownWords)
		ev := evaluatedCandidate{
			cand:         cand,
			fullTokens:   chips,
			knownPercent: knownPct,
			unknownCount: unknownWords,
			hasPT:        hasPT,
			onCooldown:   onCooldown,
			bucket:       bucket,
		}
		if prevIdx, dup := seenTextIdx[cand.ChineseText]; dup {
			// If a Traditional and Simplified duplicate collide after normalization, prefer PT translation or custom/unseen.
			prev := evaluated[prevIdx]
			if (!prev.hasPT && ev.hasPT) || (prev.cand.Source != "custom" && ev.cand.Source == "custom") {
				evaluated[prevIdx] = ev
			}
			continue
		}
		seenTextIdx[cand.ChineseText] = len(evaluated)
		evaluated = append(evaluated, ev)
	}

	if len(evaluated) == 0 {
		return sess
	}

	// Shuffle first for true variety across sessions, then apply priority ordering.
	rng.Shuffle(len(evaluated), func(i, j int) {
		evaluated[i], evaluated[j] = evaluated[j], evaluated[i]
	})
	sort.SliceStable(evaluated, func(i, j int) bool {
		ei, ej := evaluated[i], evaluated[j]
		if ei.onCooldown != ej.onCooldown {
			return !ei.onCooldown
		}
		failBoostI := ei.cand.Progress.FailCount > ei.cand.Progress.PassCount
		failBoostJ := ej.cand.Progress.FailCount > ej.cand.Progress.PassCount
		if failBoostI != failBoostJ {
			return failBoostI
		}
		unseenI := ei.cand.Progress.SeenCount == 0
		unseenJ := ej.cand.Progress.SeenCount == 0
		if unseenI != unseenJ {
			return unseenI
		}
		if ei.hasPT != ej.hasPT {
			return ei.hasPT
		}
		return false
	})

	selected := selectByTrack(evaluated, track, opts.Count)
	mixedOrder := []string{
		ChallengeAssemble, ChallengeAssemble, ChallengeCloze, ChallengeTyping,
		ChallengeAssemble, ChallengeCloze, ChallengeTyping,
		ChallengeAssemble, ChallengeCloze, ChallengeTyping,
	}

	for idx, ev := range selected {
		chType := format
		if format == FormatMixed {
			chType = mixedOrder[idx%len(mixedOrder)]
		}
		if chType == ChallengeAssemble && len(ev.fullTokens) < 3 {
			chType = ChallengeTyping
		}

		q := buildJourneyQuestion(idx, ev, chType, allDistractorChips, engine, known, rng)
		sess.Questions = append(sess.Questions, q)
	}
	return sess
}

func normalizeFormat(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case FormatAssemble, "sentence_builder":
		return FormatAssemble
	case FormatCloze:
		return FormatCloze
	case FormatTyping:
		return FormatTyping
	default:
		return FormatMixed
	}
}

func normalizeTrack(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TrackConsolidation:
		return TrackConsolidation
	case TrackExpansion:
		return TrackExpansion
	case TrackChallenge:
		return TrackChallenge
	case TrackCustom:
		return TrackCustom
	default:
		return TrackAuto
	}
}

func buildTokenChips(toks []dictionary.SegmentToken, known *dictionary.UserKnownSnapshot) ([]SentenceTokenChip, int, int) {
	var chips []SentenceTokenChip
	hanziTotal, hanziKnown := 0, 0
	unknownWords := 0

	minStab := 1.0
	if known != nil && known.HanziUnlockMinStab > 0 {
		minStab = known.HanziUnlockMinStab
	}

	for _, tok := range toks {
		if !tok.IsChinese {
			continue
		}

		py := ""
		pyNum := ""
		mean := ""
		audioURL := ""
		status := "none"
		if tok.Word != nil {
			py = tok.Word.Pinyin
			pyNum = tok.Word.PinyinNumbered
			if pyNum == "" && py != "" {
				pyNum = dictionary.MarksToNumbered(py)
			}
			if len(tok.Word.MeaningsPT) > 0 {
				mean = tok.Word.MeaningsPT[0]
			} else if len(tok.Word.MeaningsEN) > 0 {
				mean = tok.Word.MeaningsEN[0]
			}
			audioURL = tok.Word.AudioURL
			if tok.Word.CardStatus != "" {
				status = tok.Word.CardStatus
			}
		}

		posLabel := ""
		if len(tok.PoS) > 0 {
			posLabel = tok.PoS[0].Code + " · " + tok.PoS[0].LabelPT
		}

		var hanziMinis []TokenHanziMini
		allHanziKnown := len(tok.Hanzi) > 0
		for _, hl := range tok.Hanzi {
			hanziTotal++
			hKnown := known != nil && (hl.Reps > 0 || (hl.CardStatus != "" && hl.CardStatus != "none" && hl.Stability >= minStab))
			if hKnown {
				hanziKnown++
			} else {
				allHanziKnown = false
			}

			hPy := ""
			if len(hl.PinyinReadings) > 0 {
				hPy = hl.PinyinReadings[0]
			}
			hMean := ""
			if len(hl.MeaningsPT) > 0 {
				hMean = hl.MeaningsPT[0]
			} else if len(hl.MeaningsEN) > 0 {
				hMean = hl.MeaningsEN[0]
			}
			hStatus := hl.CardStatus
			if hStatus == "" {
				hStatus = "none"
			}
			hanziMinis = append(hanziMinis, TokenHanziMini{
				Literal:    hl.Literal,
				Pinyin:     hPy,
				Meaning:    hMean,
				AudioURL:   hl.AudioURL,
				CardStatus: hStatus,
				IsNew:      hStatus == "none",
			})
		}
		if audioURL == "" && len(hanziMinis) == 1 {
			audioURL = hanziMinis[0].AudioURL
		}

		if py == "" && len(hanziMinis) > 0 {
			var pys []string
			for _, hm := range hanziMinis {
				if hm.Pinyin != "" {
					pys = append(pys, hm.Pinyin)
				}
			}
			py = strings.Join(pys, " ")
			if py != "" {
				pyNum = dictionary.MarksToNumbered(py)
			}
		}

		if mean == "" && len(hanziMinis) > 0 {
			mean = hanziMinis[0].Meaning
		}

		isWordNew := status == "none" && !allHanziKnown
		if isWordNew {
			unknownWords++
		}

		chips = append(chips, SentenceTokenChip{
			Text:           tok.Text,
			Pinyin:         py,
			PinyinNumbered: pyNum,
			GrammarClass:   classifyGrammar(tok),
			PoSLabel:       posLabel,
			Meaning:        mean,
			AudioURL:       audioURL,
			CardStatus:     status,
			IsNew:          isWordNew,
			Hanzi:          hanziMinis,
		})
	}

	knownPct := 0
	if hanziTotal > 0 {
		knownPct = (hanziKnown * 100) / hanziTotal
	}
	return chips, knownPct, unknownWords
}

func classifyCandidateBucket(source string, knownPct, unknownWords int) string {
	if source == "custom" || source == "mined" {
		return TrackCustom
	}
	switch {
	case knownPct >= 85 && unknownWords <= 1:
		return TrackConsolidation
	case knownPct >= 65 && unknownWords <= 2:
		return TrackExpansion
	default:
		return TrackChallenge
	}
}

func selectByTrack(evaluated []evaluatedCandidate, track string, count int) []evaluatedCandidate {
	var fresh, cooldown []evaluatedCandidate
	for _, ev := range evaluated {
		if ev.onCooldown {
			cooldown = append(cooldown, ev)
		} else {
			fresh = append(fresh, ev)
		}
	}

	used := make(map[string]struct{}, count)
	var picked []evaluatedCandidate

	pickFromPool := func(pool []evaluatedCandidate) {
		byBucket := map[string][]evaluatedCandidate{
			TrackCustom:        nil,
			TrackConsolidation: nil,
			TrackExpansion:     nil,
			TrackChallenge:     nil,
		}
		for _, ev := range pool {
			byBucket[ev.bucket] = append(byBucket[ev.bucket], ev)
		}
		takeFrom := func(bucket string, maxN int) {
			for _, ev := range byBucket[bucket] {
				if len(picked) >= count || maxN <= 0 {
					return
				}
				if _, dup := used[ev.cand.ChineseText]; dup {
					continue
				}
				used[ev.cand.ChineseText] = struct{}{}
				picked = append(picked, ev)
				maxN--
			}
		}

		switch track {
		case TrackCustom:
			takeFrom(TrackCustom, count)
		case TrackConsolidation:
			takeFrom(TrackConsolidation, count)
			takeFrom(TrackExpansion, count-len(picked))
		case TrackExpansion:
			takeFrom(TrackExpansion, count)
			takeFrom(TrackConsolidation, count-len(picked))
			takeFrom(TrackChallenge, count-len(picked))
		case TrackChallenge:
			takeFrom(TrackChallenge, count)
			takeFrom(TrackExpansion, count-len(picked))
		default: // TrackAuto: balanced progressive journey
			takeFrom(TrackCustom, 2)
			takeFrom(TrackConsolidation, 3)
			takeFrom(TrackExpansion, 4)
			takeFrom(TrackChallenge, count-len(picked))
			takeFrom(TrackExpansion, count-len(picked))
			takeFrom(TrackConsolidation, count-len(picked))
			takeFrom(TrackCustom, count-len(picked))
		}
	}

	pickFromPool(fresh)
	if len(picked) < count {
		pickFromPool(cooldown)
	}

	// Final fallback across any remaining evaluated sentences so we always fill the session if data exists.
	if len(picked) < count {
		for _, ev := range evaluated {
			if len(picked) >= count {
				break
			}
			if _, dup := used[ev.cand.ChineseText]; dup {
				continue
			}
			used[ev.cand.ChineseText] = struct{}{}
			picked = append(picked, ev)
		}
	}
	return picked
}

func buildJourneyQuestion(
	idx int,
	ev evaluatedCandidate,
	chType string,
	distractorPool []SentenceTokenChip,
	engine *dictionary.Engine,
	known *dictionary.UserKnownSnapshot,
	rng *rand.Rand,
) GameQuestion {
	phon := BuildSentencePhonology(ev.cand.ChineseText, engine, known)
	prompt := strings.TrimSpace(ev.cand.TranslationPT)
	hint := strings.TrimSpace(ev.cand.TranslationEN)
	if prompt == "" {
		prompt = hint
		hint = ""
	}
	if prompt == "" {
		prompt = phon.DisplayPinyinMarks
	}

	trackLabel := formatTrackSub(ev.bucket, ev.knownPercent, ev.unknownCount, ev.cand.SourceNote)
	q := GameQuestion{
		ID:                    fmt.Sprintf("j-%d-%s", idx, ev.cand.SentenceKey),
		SentenceKey:           ev.cand.SentenceKey,
		Source:                ev.cand.Source,
		SourceNote:            ev.cand.SourceNote,
		Track:                 ev.bucket,
		ChallengeType:         chType,
		Prompt:                prompt,
		PromptSub:             trackLabel,
		AnswerText:            joinChipsText(ev.fullTokens),
		Pinyin:                phon.DisplayPinyinMarks,
		DisplayPinyin:         phon.DisplayPinyinMarks,
		DisplayPinyinNumbered: phon.DisplayPinyinNumbered,
		SandhiNotes:           phon.SandhiNotes,
		TTSText:               ev.cand.ChineseText,
		HintPT:                hint,
		HasPT:                 ev.hasPT,
		KnownPercent:          ev.knownPercent,
		UnknownCount:          ev.unknownCount,
		CorrectTokens:         ev.fullTokens,
		FullTokens:            ev.fullTokens,
	}

	switch chType {
	case ChallengeAssemble:
		chips := append([]SentenceTokenChip(nil), ev.fullTokens...)
		extraTarget := 1
		if ev.bucket == TrackExpansion || ev.bucket == TrackChallenge {
			extraTarget = 2
		}
		if len(chips) > 9 {
			extraTarget = 0
		}
		inSentence := make(map[string]struct{}, len(chips))
		for _, ch := range chips {
			inSentence[ch.Text] = struct{}{}
		}
		var extras []SentenceTokenChip
		for _, candChip := range distractorPool {
			if _, exists := inSentence[candChip.Text]; exists {
				continue
			}
			if utf8.RuneCountInString(candChip.Text) > 3 {
				continue
			}
			extras = append(extras, candChip)
		}
		rng.Shuffle(len(extras), func(i, j int) { extras[i], extras[j] = extras[j], extras[i] })
		for i := 0; i < extraTarget && i < len(extras); i++ {
			chips = append(chips, extras[i])
		}
		rng.Shuffle(len(chips), func(i, j int) { chips[i], chips[j] = chips[j], chips[i] })
		if sameChipOrder(ev.fullTokens, chips) && len(chips) >= 2 {
			chips[0], chips[len(chips)-1] = chips[len(chips)-1], chips[0]
		}
		q.ShuffledChips = chips

	case ChallengeCloze:
		blankIdx := pickClozeBlankIndex(ev.fullTokens)
		targetChip := ev.fullTokens[blankIdx]
		q.ClozeBlankIdx = blankIdx
		q.ClozeTarget = targetChip.Text

		opts := []GameOption{{
			Label:   targetChip.Text,
			Sub:     targetChip.Pinyin,
			Meaning: targetChip.Meaning,
		}}
		usedOpt := map[string]struct{}{targetChip.Text: {}}

		// Prefer distractors with the same grammar class and similar rune length
		targetLen := utf8.RuneCountInString(targetChip.Text)
		var sameClass, fallbackPool []SentenceTokenChip
		for _, dc := range distractorPool {
			if _, dup := usedOpt[dc.Text]; dup {
				continue
			}
			if dc.GrammarClass == targetChip.GrammarClass && absInt(utf8.RuneCountInString(dc.Text)-targetLen) <= 1 {
				sameClass = append(sameClass, dc)
			} else {
				fallbackPool = append(fallbackPool, dc)
			}
		}
		rng.Shuffle(len(sameClass), func(i, j int) { sameClass[i], sameClass[j] = sameClass[j], sameClass[i] })
		rng.Shuffle(len(fallbackPool), func(i, j int) { fallbackPool[i], fallbackPool[j] = fallbackPool[j], fallbackPool[i] })

		for _, pool := range [][]SentenceTokenChip{sameClass, fallbackPool} {
			for _, dc := range pool {
				if len(opts) >= 4 {
					break
				}
				if _, dup := usedOpt[dc.Text]; dup {
					continue
				}
				usedOpt[dc.Text] = struct{}{}
				opts = append(opts, GameOption{
					Label:   dc.Text,
					Sub:     dc.Pinyin,
					Meaning: dc.Meaning,
				})
			}
		}

		rng.Shuffle(len(opts), func(i, j int) { opts[i], opts[j] = opts[j], opts[i] })
		for i, o := range opts {
			if o.Label == targetChip.Text {
				q.AnswerIdx = i
				break
			}
		}
		q.Options = opts
	}

	return q
}

func pickClozeBlankIndex(tokens []SentenceTokenChip) int {
	// 1. Prefer a new word (10-20% unknown target)
	for i, t := range tokens {
		if t.IsNew && utf8.RuneCountInString(t.Text) >= 1 {
			return i
		}
	}
	// 2. Otherwise prefer a 2-char content word (verb/noun/adj)
	for i, t := range tokens {
		if utf8.RuneCountInString(t.Text) >= 2 && (t.GrammarClass == "verb" || t.GrammarClass == "noun" || t.GrammarClass == "adj") {
			return i
		}
	}
	// 3. Fallback middle token
	if len(tokens) > 2 {
		return len(tokens) / 2
	}
	return 0
}

func formatTrackSub(bucket string, knownPct, unknownWords int, sourceNote string) string {
	switch bucket {
	case TrackCustom:
		if sourceNote != "" {
			return fmt.Sprintf("Minha Frase (%s) · %d%% conhecido", sourceNote, knownPct)
		}
		return fmt.Sprintf("Minha Frase · %d%% conhecido", knownPct)
	case TrackConsolidation:
		return fmt.Sprintf("Consolidação · %d%% conhecido", knownPct)
	case TrackExpansion:
		if unknownWords == 1 {
			return fmt.Sprintf("Expansão i+1 · %d%% conhecido (1 palavra nova)", knownPct)
		}
		if unknownWords > 1 {
			return fmt.Sprintf("Expansão i+1 · %d%% conhecido (%d novas)", knownPct, unknownWords)
		}
		return fmt.Sprintf("Expansão · %d%% conhecido", knownPct)
	default:
		return fmt.Sprintf("Desafio · %d%% conhecido", knownPct)
	}
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
