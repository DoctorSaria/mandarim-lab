// Package main implements the Mandarim Lab CLI importer for .apkg, CC-CEDICT, and Make Me a Hanzi.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/anki"
	"github.com/rubuska/mandarim-lab/internal/coverage"
	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "ERRO: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	_ = supabase.LoadEnv(".env")

	cmd := "all"
	var subArgs []string
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd = args[0]
		subArgs = args[1:]
	} else {
		subArgs = args
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	switch cmd {
	case "migrate":
		return runMigrate(ctx)
	case "download":
		return runDownload(ctx, subArgs)
	case "enrich":
		return runEnrich(ctx, subArgs)
	case "freq":
		return runFreq(ctx, subArgs)
	case "sync-local":
		return runSyncLocal(ctx, subArgs)
	case "upload-audio":
		return runUploadAudio(ctx, subArgs)
	case "stats":
		return runStats(ctx)
	case "all":
		return runAll(ctx, subArgs)
	case "help", "-h", "--help":
		printUsage()
		return nil
	default:
		printUsage()
		return fmt.Errorf("subcomando desconhecido: %s", cmd)
	}
}

func printUsage() {
	fmt.Println(`Mandarim Lab Importer CLI

Uso:
  importer [subcomando] [flags]

Subcomandos:
  all           (padrão) Migra banco, vincula usuário local, baixa dicionários, extrai áudios e popula Supabase
  enrich        Aplica migração 0002 e importa 214 Radicais PT-BR, Sósias Confundíveis e Frases Tatoeba (PT/EN)
  freq          Popula hanzi.frequency_rank no SQLite local e no Supabase Cloud com o corpus de frequência
  sync-local    Espelha o banco do Supabase Cloud para o SQLite local offline (data/local/mandarim.db)
  upload-audio  Envia áudios .mp3 para o bucket Supabase Storage (para o App PWA offline no GitHub Pages)
  migrate       Aplica migrações SQL em supabase/migrations/ e vincula LOCAL_USER_ID no .env
  download      Baixa CC-CEDICT e Make Me a Hanzi para data/raw/ (-force para baixar novamente)
  stats         Exibe contagens atuais das tabelas no PostgreSQL/Supabase`)
}

func runMigrate(ctx context.Context) error {
	pool, err := supabase.OpenPool(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := supabase.RunMigrations(ctx, pool, "supabase/migrations")
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		fmt.Println("[migrate] Banco já atualizado (0 migrações pendentes).")
	} else {
		for _, v := range applied {
			fmt.Printf("[migrate] Aplicada: %s\n", v)
		}
	}

	uid, email, err := resolveAndPersistUser(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Printf("[user] Conta ativa vinculada: %s (%s)\n", uid, email)
	return nil
}

func runDownload(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	force := fs.Bool("force", false, "Forçar novo download mesmo se arquivos já existirem")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return dictionary.DownloadDatasets(ctx, "data/raw", *force)
}

func runStats(ctx context.Context) error {
	pool, err := supabase.OpenPool(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	stats, err := supabase.GetCatalogStats(ctx, pool)
	if err != nil {
		return err
	}
	printStats(stats)
	return nil
}

func runAll(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("all", flag.ContinueOnError)
	skipAudio := fs.Bool("skip-audio", false, "Pular extração dos arquivos .mp3 do .apkg")
	skipCedict := fs.Bool("skip-cedict", false, "Pular ingestão da tabela cedict_entries")
	forceDownload := fs.Bool("force-download", false, "Forçar novo download do CC-CEDICT e Make Me a Hanzi")
	if err := fs.Parse(args); err != nil {
		return err
	}

	totalStart := time.Now()

	// 1. Conectar e aplicar migrações + usuário local
	pool, err := supabase.OpenPool(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := supabase.RunMigrations(ctx, pool, "supabase/migrations")
	if err != nil {
		return err
	}
	for _, v := range applied {
		fmt.Printf("[migrate] Aplicada: %s\n", v)
	}

	uid, email, err := resolveAndPersistUser(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Printf("[user] Conta ativa vinculada: %s (%s)\n", uid, email)

	// 2. Baixar datasets abertos (CC-CEDICT + Make Me a Hanzi)
	if err := dictionary.DownloadDatasets(ctx, "data/raw", *forceDownload); err != nil {
		return err
	}

	// 3. Ler .apkg e extrair áudios locais
	apkgPath := envOrDefault("ANKI_APKG_PATH", filepath.Join("data/raw", "Anki Xiehanzi - New HSK (2025).apkg"))
	mediaDir := envOrDefault("LOCAL_MEDIA_CACHE_DIR", "data/media")

	fmt.Printf("[anki] Lendo notas de %s...\n", apkgPath)
	notes, err := anki.ReadHSKNotes(ctx, apkgPath)
	if err != nil {
		return err
	}
	fmt.Printf("[anki] %d notas canônicas carregadas.\n", len(notes))

	if !*skipAudio {
		fmt.Printf("[anki] Extraindo áudios .mp3 para %s...\n", filepath.Join(mediaDir, "cmn"))
		aStats, err := anki.ExtractAudio(ctx, apkgPath, mediaDir, 0)
		if err != nil {
			return err
		}
		fmt.Printf("[anki] Áudios: total=%d extraídos=%d já_existiam=%d ignorados=%d\n",
			aStats.TotalMP3, aStats.Extracted, aStats.SkippedExisting, aStats.IgnoredAssets)
	}

	// 4. Parse Make Me a Hanzi + CC-CEDICT
	mmahDictPath := envOrDefault("MAKEMEAHANZI_DICTIONARY_PATH", filepath.Join("data/raw", dictionary.MakeMeAHanziDictFilename))
	mmahGraphicsPath := envOrDefault("MAKEMEAHANZI_GRAPHICS_PATH", filepath.Join("data/raw", dictionary.MakeMeAHanziGraphicsFile))
	cedictPath := envOrDefault("CEDICT_PATH", filepath.Join("data/raw", dictionary.CedictFilename))

	mmahDictFile, err := os.Open(mmahDictPath)
	if err != nil {
		return fmt.Errorf("falha ao abrir %s: %w", mmahDictPath, err)
	}
	mmahGraphicsFile, err := os.Open(mmahGraphicsPath)
	if err != nil {
		_ = mmahDictFile.Close()
		return fmt.Errorf("falha ao abrir %s: %w", mmahGraphicsPath, err)
	}
	mmah, err := dictionary.ParseMakeMeAHanzi(mmahDictFile, mmahGraphicsFile)
	_ = mmahDictFile.Close()
	_ = mmahGraphicsFile.Close()
	if err != nil {
		return err
	}
	fmt.Printf("[mmah] %d caracteres carregados do Make Me a Hanzi.\n", len(mmah))

	var cedictEntries []domain.CedictEntry
	cedictFile, err := os.Open(cedictPath)
	if err != nil {
		return fmt.Errorf("falha ao abrir %s: %w", cedictPath, err)
	}
	cedictEntries, err = dictionary.ParseCedict(cedictFile)
	_ = cedictFile.Close()
	if err != nil {
		return err
	}
	fmt.Printf("[cedict] %d entradas únicas carregadas do CC-CEDICT.\n", len(cedictEntries))

	// 5. Fusão Hanzi-First
	bundle := BuildCatalog(mmah, notes, cedictEntries)
	fmt.Printf("[catalog] Consolidado: %d hanzi, %d vocab_items, %d hsk_syllabus_entries.\n",
		len(bundle.Hanzi), len(bundle.Vocab), len(bundle.Syllabus))

	// 6. Persistência em lote no Supabase Cloud
	t0 := time.Now()
	hanziUpserted, err := supabase.UpsertHanzi(ctx, pool, bundle.Hanzi)
	if err != nil {
		return err
	}
	fmt.Printf("[db] hanzi: %d linhas gravadas em %v.\n", hanziUpserted, time.Since(t0).Round(time.Millisecond))

	t1 := time.Now()
	vCnt, mCnt, sCnt, err := supabase.UpsertVocabAndSyllabus(ctx, pool, bundle.Vocab, bundle.Syllabus)
	if err != nil {
		return err
	}
	fmt.Printf("[db] vocab_items=%d, vocab_hanzi_map=%d, hsk_syllabus_entries=%d em %v.\n",
		vCnt, mCnt, sCnt, time.Since(t1).Round(time.Millisecond))

	if !*skipCedict {
		t2 := time.Now()
		cCnt, err := supabase.UpsertCedict(ctx, pool, cedictEntries)
		if err != nil {
			return err
		}
		fmt.Printf("[db] cedict_entries=%d gravadas em %v.\n", cCnt, time.Since(t2).Round(time.Millisecond))
	}

	stats, err := supabase.GetCatalogStats(ctx, pool)
	if err != nil {
		return err
	}
	printStats(stats)
	fmt.Printf("[importer] Concluído com sucesso em %v!\n", time.Since(totalStart).Round(time.Millisecond))
	return nil
}

func resolveAndPersistUser(ctx context.Context, pool *pgxpool.Pool) (string, string, error) {
	currentUID := os.Getenv("LOCAL_USER_ID")
	uid, email, err := supabase.EnsureLocalUser(ctx, pool, currentUID)
	if err != nil {
		return "", "", err
	}
	if uid != "" && uid != currentUID {
		if err := supabase.UpdateEnvKey(".env", "LOCAL_USER_ID", uid); err != nil {
			return "", "", fmt.Errorf("falha ao salvar LOCAL_USER_ID no .env: %w", err)
		}
		fmt.Printf("[env] LOCAL_USER_ID atualizado no .env -> %s\n", uid)
	}
	return uid, email, nil
}

func printStats(s supabase.CatalogStats) {
	fmt.Println("=== Estatísticas do Banco (Supabase PostgreSQL) ===")
	fmt.Printf("  hanzi:                %d (com traços SVG: %d | com HSK: %d)\n",
		s.HanziTotal, s.HanziWithStrokes, s.HanziWithHSK)
	fmt.Printf("  vocab_items:          %d\n", s.VocabItems)
	fmt.Printf("  vocab_hanzi_map:      %d\n", s.VocabHanziMap)
	fmt.Printf("  hsk_syllabus_entries: %d\n", s.HSKSyllabus)
	fmt.Printf("  cedict_entries:       %d\n", s.CedictEntries)
	fmt.Printf("  radicals (Kangxi PT): %d\n", s.Radicals)
	fmt.Printf("  hanzi_confusables:    %d\n", s.Confusables)
	fmt.Printf("  corpus_sentences:     %d (com tradução PT-BR: %d)\n", s.CorpusSentences, s.CorpusWithPT)
	fmt.Printf("  user_settings:        %d\n", s.UserSettings)
	fmt.Printf("  cards:                %d\n", s.Cards)
}

func runEnrich(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("enrich", flag.ContinueOnError)
	forceDownload := fs.Bool("force-download", false, "Forçar novo download dos arquivos Tatoeba")
	maxSentences := fs.Int("max-sentences", 50000, "Máximo de frases Tatoeba a importar")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tStart := time.Now()
	pool, err := supabase.OpenPool(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := supabase.RunMigrations(ctx, pool, "supabase/migrations")
	if err != nil {
		return err
	}
	for _, v := range applied {
		fmt.Printf("[migrate] Aplicada: %s\n", v)
	}

	// 1. Kangxi 214 Radicals (PT-BR)
	rads := dictionary.AllKangxiRadicals()
	rCnt, err := supabase.UpsertRadicals(ctx, pool, rads)
	if err != nil {
		return err
	}
	fmt.Printf("[enrich] radicals: %d radicais de Kangxi em PT-BR gravados.\n", rCnt)

	// 2. Curated Confusable Hanzi
	confPairs := dictionary.CuratedConfusables()
	cCnt, err := supabase.UpsertCuratedConfusables(ctx, pool, confPairs)
	if err != nil {
		return err
	}
	fmt.Printf("[enrich] hanzi_confusables: %d direções sósias/fonéticas processadas.\n", cCnt)

	// 3. Tatoeba Sentences (CMN -> POR / ENG) annotated with Pinyin & HSK level
	tatoebaDir := filepath.Join("data/raw", "tatoeba")
	if err := dictionary.DownloadTatoebaFiles(ctx, tatoebaDir, *forceDownload); err != nil {
		return err
	}

	cedictPath := envOrDefault("CEDICT_PATH", filepath.Join("data/raw", dictionary.CedictFilename))
	fmt.Println("[enrich] Carregando motor lexical para gerar Pinyin e nível HSK das frases Tatoeba...")
	hanziList, vocabList, cedictList, err := supabase.LoadEngineData(ctx, pool, cedictPath)
	if err != nil {
		return err
	}
	engine := dictionary.NewEngine(hanziList, vocabList, cedictList)

	fmt.Println("[enrich] Cruzando e anotando corpus Tatoeba (Mandarim -> Português / Inglês)...")
	sentences, err := dictionary.BuildTatoebaCorpusFromDir(tatoebaDir, engine, *maxSentences)
	if err != nil {
		return err
	}
	fmt.Printf("[enrich] %d frases selecionadas para gravação.\n", len(sentences))

	tUp := time.Now()
	sCnt, err := supabase.UpsertCorpusSentences(ctx, pool, sentences)
	if err != nil {
		return err
	}
	fmt.Printf("[enrich] corpus_sentences: %d frases gravadas em %v.\n", sCnt, time.Since(tUp).Round(time.Millisecond))

	if err := runFreq(ctx, nil); err != nil {
		fmt.Printf("[enrich] aviso ao popular frequency_rank: %v\n", err)
	}

	stats, err := supabase.GetCatalogStats(ctx, pool)
	if err != nil {
		return err
	}
	printStats(stats)
	fmt.Printf("[enrich] Concluído com sucesso em %v!\n", time.Since(tStart).Round(time.Millisecond))
	return nil
}

func runSyncLocal(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("sync-local", flag.ContinueOnError)
	defaultDB := envOrDefault("LOCAL_DB_PATH", filepath.Join("data/local", "mandarim.db"))
	dbPath := fs.String("db", defaultDB, "Caminho do arquivo SQLite offline local")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tStart := time.Now()
	pool, err := supabase.OpenPool(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	uid, email, err := resolveAndPersistUser(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Printf("[sync-local] Usuário ativo: %s (%s)\n", uid, email)

	store, err := localdb.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	fmt.Printf("[sync-local] Espelhando catálogo e cards do Supabase Cloud para %s...\n", *dbPath)
	if err := localdb.PullFullFromPostgres(ctx, store, pool, uid); err != nil {
		return err
	}

	stats, err := store.GetLocalCatalogStats(ctx)
	if err != nil {
		return err
	}
	fmt.Println("=== Estatísticas do SQLite Local (Offline-First) ===")
	fmt.Printf("  hanzi:             %d\n", stats.Hanzi)
	fmt.Printf("  vocab_items:       %d\n", stats.VocabItems)
	fmt.Printf("  radicals:          %d\n", stats.Radicals)
	fmt.Printf("  hanzi_confusables: %d\n", stats.Confusables)
	fmt.Printf("  corpus_sentences:  %d\n", stats.CorpusSentences)
	fmt.Printf("  cards:             %d\n", stats.Cards)
	fmt.Printf("[sync-local] Concluído com sucesso em %v!\n", time.Since(tStart).Round(time.Millisecond))
	return nil
}

func runUploadAudio(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("upload-audio", flag.ContinueOnError)
	hskMax := fs.Int("hsk-max", 0, "Enviar apenas áudios até este nível HSK (1..7; 0 = todos os .mp3)")
	onlyCards := fs.Bool("only-cards", false, "Enviar apenas áudios dos seus cards SRS atuais")
	workers := fs.Int("workers", 6, "Conexões paralelas para upload")
	force := fs.Bool("force", false, "Reenviar mesmo os arquivos já registrados no cache local")
	emailFlag := fs.String("email", os.Getenv("SUPABASE_USER_EMAIL"), "E-mail da conta Supabase Auth")
	passFlag := fs.String("password", os.Getenv("SUPABASE_USER_PASSWORD"), "Senha da conta Supabase Auth")
	if err := fs.Parse(args); err != nil {
		return err
	}

	supabaseURL := os.Getenv("SUPABASE_URL")
	anonKey := os.Getenv("SUPABASE_ANON_KEY")
	serviceKey := os.Getenv("SUPABASE_SERVICE_ROLE_KEY")
	bucket := envOrDefault("SUPABASE_AUDIO_BUCKET", "mandarim-audio")
	mediaDir := envOrDefault("LOCAL_MEDIA_CACHE_DIR", "data/media")

	var apiKey, bearer string
	if serviceKey != "" {
		apiKey = serviceKey
		bearer = serviceKey
	} else {
		apiKey = anonKey
		tok, err := supabase.AuthenticateUserPassword(ctx, supabaseURL, anonKey, *emailFlag, *passFlag)
		if err != nil {
			return fmt.Errorf("%w\nDica: passe -email=\"seu_email\" -password=\"sua_senha\" ou defina SUPABASE_SERVICE_ROLE_KEY no .env", err)
		}
		bearer = tok
	}

	var onlyKeys map[string]struct{}
	if *onlyCards || (*hskMax >= 1 && *hskMax <= 7) {
		pool, err := supabase.OpenPool(ctx, os.Getenv("DATABASE_URL"))
		if err != nil {
			return err
		}
		defer pool.Close()

		if *onlyCards {
			uid, _, err := resolveAndPersistUser(ctx, pool)
			if err != nil {
				return err
			}
			onlyKeys, err = supabase.QueryAudioKeysForUserCards(ctx, pool, uid)
			if err != nil {
				return err
			}
			fmt.Printf("[upload-audio] Filtro -only-cards ativo: %d áudios mapeados.\n", len(onlyKeys))
		} else {
			onlyKeys, err = supabase.QueryAudioKeysByHSKMax(ctx, pool, *hskMax)
			if err != nil {
				return err
			}
			fmt.Printf("[upload-audio] Filtro HSK <= %d ativo: %d áudios mapeados.\n", *hskMax, len(onlyKeys))
		}
	}

	tStart := time.Now()
	fmt.Printf("[upload-audio] Enviando .mp3 para bucket %s (%d workers)...\n", bucket, *workers)
	stats, err := supabase.UploadAudioDirectory(ctx, supabase.UploadAudioConfig{
		SupabaseURL:   supabaseURL,
		Bucket:        bucket,
		APIKey:        apiKey,
		BearerToken:   bearer,
		MediaDir:      mediaDir,
		Workers:       *workers,
		Force:         *force,
		OnlyAudioKeys: onlyKeys,
	})
	fmt.Printf("[upload-audio] Resultado em %v: candidatos=%d enviados=%d já_em_cache=%d falhas=%d\n",
		time.Since(tStart).Round(time.Millisecond), stats.TotalCandidates, stats.Uploaded, stats.SkippedCached, stats.Failed)
	return err
}

func runFreq(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("freq", flag.ContinueOnError)
	defaultDB := envOrDefault("LOCAL_DB_PATH", filepath.Join("data/local", "mandarim.db"))
	dbPath := fs.String("db", defaultDB, "Caminho do arquivo SQLite offline local")
	skipRemote := fs.Bool("local-only", false, "Atualizar apenas o SQLite local, sem conectar no Supabase")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ranks := coverage.Default().AllHanziRanks()
	fmt.Printf("[freq] Carregados %d ranks de frequência de Hanzi.\n", len(ranks))

	if _, err := os.Stat(*dbPath); err == nil {
		lStore, err := localdb.Open(ctx, *dbPath)
		if err != nil {
			return fmt.Errorf("abrir SQLite local (%s): %w", *dbPath, err)
		}
		updated, uErr := lStore.UpdateHanziFrequencyRanks(ctx, ranks)
		_ = lStore.Close()
		if uErr != nil {
			return uErr
		}
		fmt.Printf("[freq] SQLite local (%s): %d Hanzi atualizados com frequency_rank.\n", *dbPath, updated)
	} else {
		fmt.Printf("[freq] SQLite local não encontrado em %s (pulando).\n", *dbPath)
	}

	if *skipRemote || os.Getenv("DATABASE_URL") == "" {
		if !*skipRemote {
			fmt.Println("[freq] DATABASE_URL não definida (pulando Supabase Cloud).")
		}
		return nil
	}

	pool, err := supabase.OpenPool(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("conectar ao Supabase Cloud: %w", err)
	}
	defer pool.Close()

	rows, err := supabase.UpdateHanziFrequencyRanks(ctx, pool, ranks)
	if err != nil {
		return err
	}
	fmt.Printf("[freq] Supabase Cloud: %d Hanzi atualizados com frequency_rank.\n", rows)
	return nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
