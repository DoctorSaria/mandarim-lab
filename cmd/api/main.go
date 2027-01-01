// Package main is the entrypoint for the Mandarim Lab HTTP server (Offline-First SQLite + Sync + Web SRS + Mobile PWA).
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/gametranslator"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/internal/translator"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("ERRO fatal cmd/api: %v", err)
	}
}

func run() error {
	_ = supabase.LoadEnv(".env")

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	bootCtx, cancelBoot := context.WithTimeout(sigCtx, 2*time.Minute)
	defer cancelBoot()

	tStart := time.Now()
	storageMode := strings.ToLower(envOrDefault("STORAGE_MODE", "local_first"))
	cedictPath := envOrDefault("CEDICT_PATH", filepath.Join("data/raw", dictionary.CedictFilename))
	dbURL := os.Getenv("DATABASE_URL")
	currentUID := os.Getenv("LOCAL_USER_ID")

	var (
		store    APIStore
		syncCtrl SyncController
		charAI    CharAIStore
		tutor     TutorStore
		grammarSt GrammarStore
		mediaSt   MediaStore
		engine    *dictionary.Engine
		uid      string
		cleanups []func()
	)
	defer func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}()

	if storageMode == "postgres" {
		pool, err := supabase.OpenPool(bootCtx, dbURL)
		if err != nil {
			return err
		}
		cleanups = append(cleanups, pool.Close)

		var email string
		uid, email, err = supabase.EnsureLocalUser(bootCtx, pool, currentUID)
		if err != nil {
			return err
		}
		persistLocalUserEnv(uid, currentUID)
		log.Printf("[api] Modo PostgreSQL direto · Usuário ativo: %s (%s)", uid, email)

		hanziList, vocabList, cedictList, err := supabase.LoadEngineData(bootCtx, pool, cedictPath)
		if err != nil {
			return err
		}
		engine = dictionary.NewEngine(hanziList, vocabList, cedictList)
		pg := &pgStore{pool: pool}
		store = pg
		syncCtrl = postgresSyncStatusOnly{}
		if confMap, err := pg.LoadConfusablesMap(bootCtx, uid); err == nil && len(confMap) > 0 {
			engine.SetConfusables(confMap)
		}
	} else {
		localDBPath := envOrDefault("LOCAL_DB_PATH", filepath.Join("data/local", "mandarim.db"))
		lStore, err := localdb.Open(bootCtx, localDBPath)
		if err != nil {
			return err
		}
		cleanups = append(cleanups, func() { _ = lStore.Close() })

		hasCat, err := lStore.HasCatalog(bootCtx)
		if err != nil {
			return err
		}

		var initialPool *pgxpool.Pool
		if !hasCat {
			if dbURL == "" {
				return fmt.Errorf("banco SQLite local %s está vazio e DATABASE_URL não está configurada; rode './bin/importer sync-local'", localDBPath)
			}
			pool, err := supabase.OpenPool(bootCtx, dbURL)
			if err != nil {
				return fmt.Errorf("banco SQLite local vazio e Supabase inacessível para carga inicial: %w", err)
			}
			initialPool = pool
			cleanups = append(cleanups, pool.Close)
			var email string
			uid, email, err = supabase.EnsureLocalUser(bootCtx, pool, currentUID)
			if err != nil {
				return err
			}
			persistLocalUserEnv(uid, currentUID)
			log.Printf("[api] Primeira inicialização offline: espelhando catálogo do Supabase (%s) -> %s...", email, localDBPath)
			if err := localdb.PullFullFromPostgres(bootCtx, lStore, pool, uid); err != nil {
				return err
			}
		} else {
			uid = currentUID
			if uid == "" {
				uid, _ = lStore.GetMeta(bootCtx, "active_user_id")
			}
		}

		tLoad := time.Now()
		hanziList, vocabList, cedictList, err := lStore.LoadEngineData(bootCtx, cedictPath)
		if err != nil {
			return err
		}
		engine = dictionary.NewEngine(hanziList, vocabList, cedictList)
		log.Printf("[api] Motor Offline-First carregado em %v (SQLite %s): hanzi=%d vocab=%d cedict=%d",
			time.Since(tLoad).Round(time.Millisecond), localDBPath, len(hanziList), len(vocabList), len(cedictList))

		if confMap, err := lStore.LoadConfusablesMap(bootCtx, uid); err == nil && len(confMap) > 0 {
			engine.SetConfusables(confMap)
		}

		worker := localdb.NewSyncWorker(sigCtx, lStore, dbURL, uid, initialPool)
		cleanups = append(cleanups, worker.Close)
		worker.Start()

		store = lStore
		syncCtrl = worker
		charAI = lStore
		tutor = lStore
		grammarSt = lStore
		mediaSt = lStore
		log.Printf("[api] Modo Offline-First ativo · Usuário: %s", uid)
	}

	stats := engine.Stats()
	log.Printf("[api] Índice RAM pronto: hanzi=%d vocab=%d cedict=%d indexed_terms=%d",
		stats.HanziCount, stats.VocabCount, stats.CedictCount, stats.IndexedTerms)

	authMode := envOrDefault("AUTH_MODE", "local_single_user")
	mediaDir := envOrDefault("LOCAL_MEDIA_CACHE_DIR", "data/media")
	supabaseURL := os.Getenv("SUPABASE_URL")
	audioBucket := envOrDefault("SUPABASE_AUDIO_BUCKET", "mandarim-audio")

	srv := NewServer(engine, store, authMode, mediaDir, supabaseURL, audioBucket)
	srv.SetSyncController(syncCtrl)
	trCfg := translator.ConfigFromEnv()
	srv.SetTranslator(translator.NewRouter(trCfg))
	sidecarURL := envOrDefault("TRANSLATOR_LOCAL_URL", "http://127.0.0.1:"+envOrDefault("MLAB_SIDECAR_PORT", "18766"))
	srv.SetOCR(gametranslator.NewHTTPOCRClient(sidecarURL, 20*time.Second))
	llmSecretsPath := envOrDefault("MLAB_LLM_SECRETS_PATH", filepath.Join("data/local", "llm_secrets.json"))
	llmSecrets, err := llm.OpenSecretStore(llmSecretsPath)
	if err != nil {
		log.Printf("[api] aviso: falha ao abrir credenciais LLM locais (%s): %v", llmSecretsPath, err)
	} else {
		srv.SetCharAI(charAI, llmSecrets, llm.NewClient(nil))
		srv.SetTutor(tutor)
	}
	srv.SetGrammar(grammarSt)
	srv.SetMedia(mediaSt)
	if _, err := srv.getUserKnown(bootCtx, uid); err != nil {
		return fmt.Errorf("falha ao pré-aquecer knownCache: %w", err)
	}

	port := envOrDefault("PORT", "18760")
	httpSrv := &http.Server{
		Addr:              ":" + port,
		Handler:           withLocalAuth(uid, srv.Routes()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("[api] Servidor Mandarim Lab pronto em http://localhost:%s (boot total %v)",
			port, time.Since(tStart).Round(time.Millisecond))
		for _, ip := range localLANIPs() {
			log.Printf("[api] Acesso Android (Wi-Fi/LAN): http://%s:%s/pwa/", ip, port)
		}
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-sigCtx.Done():
		log.Println("[api] Encerrando servidor...")
		shutCtx, cancelShut := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelShut()
		err := httpSrv.Shutdown(shutCtx)
		if err != nil {
			err = errors.Join(err, httpSrv.Close())
		}
		return errors.Join(err, <-errCh)
	}
}

func persistLocalUserEnv(uid, currentUID string) {
	if uid != "" && uid != currentUID {
		_ = supabase.UpdateEnvKey(".env", "LOCAL_USER_ID", uid)
	}
}

func localLANIPs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var ips []string
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil || ip4.IsLinkLocalUnicast() {
			continue
		}
		ips = append(ips, ip4.String())
	}
	return ips
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
