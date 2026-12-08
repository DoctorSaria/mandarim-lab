// Package main provides mandarim-hud, a lightweight MangoHud-style Linux wrapper and standalone
// offline-first overlay runner for Mandarin games ("Language Reactor for Games").
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/gametranslator"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/internal/translator"
)

func main() {
	exitCode, err := run()
	if err != nil {
		log.Printf("[mandarim-hud] ERRO: %v", err)
		if exitCode == 0 {
			exitCode = 1
		}
	}
	os.Exit(exitCode)
}

func run() (int, error) {
	if len(os.Args) > 1 && os.Args[1] == "ctl" {
		return runCTL(os.Args[2:])
	}

	projectRoot := resolveProjectRoot()
	_ = supabase.LoadEnv(filepath.Join(projectRoot, ".env"))

	var (
		flagProfile     string
		flagGame        string
		flagRegion      string
		flagOverlayMode string
		flagToLang      string
		flagXRayMode    string
		flagTranslator  string
		flagModel       string
		flagHUDPort     string
		flagSidecarPort string
		flagDBPath      string
		flagSetDefault  string
		flagInitPreset  string
		flagListProfs   bool
		flagStandalone  bool
		flagNoOverlay   bool
		flagNoSidecar   bool
		flagClipboard   bool
		flagInteractive bool
	)

	fs := flag.NewFlagSet("mandarim-hud", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&flagProfile, "p", "", "Perfil a usar (ex.: -p endfield ou -p second-screen)")
	fs.StringVar(&flagProfile, "profile", "", "Perfil a usar (alias de -p)")
	fs.StringVar(&flagGame, "game", "", "Alias legado de -p/--profile")
	fs.StringVar(&flagRegion, "region", os.Getenv("MLAB_REGION"), "Região inicial da legenda (x,y,w,h ou 'x,y wxh')")
	fs.StringVar(&flagOverlayMode, "mode", os.Getenv("MLAB_OVERLAY_MODE"), "Modo visual do overlay: above | cover")
	fs.StringVar(&flagToLang, "to", os.Getenv("MLAB_TARGET_LANG"), "Idioma alvo padrão: en | pt | zh")
	fs.StringVar(&flagXRayMode, "xray", os.Getenv("MLAB_XRAY_MODE"), "Modo Raio-X: grammar | srs | off")
	fs.StringVar(&flagTranslator, "translator", os.Getenv("MLAB_TRANSLATOR"), "Motor de tradução: local_ct2 | cloud_api | off")
	fs.StringVar(&flagModel, "model", os.Getenv("MLAB_MODEL"), "Perfil de modelo CT2: opus-mt-zh-en | nllb-600m")
	fs.StringVar(&flagHUDPort, "port", envOrDefault("MLAB_HUD_PORT", "18765"), "Porta HTTP local do HUD")
	fs.StringVar(&flagSidecarPort, "sidecar-port", envOrDefault("MLAB_SIDECAR_PORT", "18766"), "Porta HTTP local do sidecar OCR/CT2")
	fs.StringVar(&flagDBPath, "db", os.Getenv("LOCAL_DB_PATH"), "Caminho do SQLite local-first (mandarim.db)")
	fs.StringVar(&flagSetDefault, "set-default", "", "Define o perfil padrão permanente em game_hud_config.json e sai")
	fs.StringVar(&flagInitPreset, "init-preset", "", "Inicializa um perfil com preset pronto (minecraft | safe-online)")
	fs.BoolVar(&flagListProfs, "list-profiles", false, "Lista os perfis salvos e qual é o padrão atual")
	fs.BoolVar(&flagStandalone, "standalone", false, "Executa em modo avulso sem lançar um comando de jogo")
	fs.BoolVar(&flagNoOverlay, "no-overlay", false, "Não inicia a janela gráfica Wayland overlay.py")
	fs.BoolVar(&flagNoSidecar, "no-sidecar", false, "Não inicia automaticamente o sidecar Python OCR/CT2")
	fs.BoolVar(&flagClipboard, "clipboard", false, "Monitora clipboard Wayland (wl-paste) buscando chinês")
	fs.BoolVar(&flagInteractive, "interactive", false, "Inicia em modo clicável com toolbar (desativa click-through padrão)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Uso:\n  mandarim-hud [-p perfil] --standalone [flags]\n  mandarim-hud [-p perfil] [flags] [--] <comando_do_jogo> [args...]\n  mandarim-hud --set-default <perfil>\n  mandarim-hud --list-profiles\n  mandarim-hud ctl [--port 18765] <comando>\n\nFlags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, nil
		}
		return 2, err
	}

	profilesPath := resolveProjectPath(projectRoot, os.Getenv("MLAB_PROFILES_PATH"), filepath.Join("data/local", "game_profiles.json"))
	hudCfgPath := resolveProjectPath(projectRoot, os.Getenv("MLAB_HUD_CONFIG_PATH"), filepath.Join("data/local", "game_hud_config.json"))

	profStore, err := gametranslator.OpenProfileStore(profilesPath)
	if err != nil {
		return 1, err
	}
	cfgStore, err := gametranslator.OpenConfigStore(hudCfgPath)
	if err != nil {
		return 1, err
	}

	if target := strings.TrimSpace(flagSetDefault); target != "" {
		cfg := cfgStore.Get()
		cfg.DefaultProfile = target
		saved, serr := cfgStore.Save(cfg)
		if serr != nil {
			return 1, serr
		}
		if !profStore.Has(target) && target != "default" {
			if _, perr := profStore.Save(gametranslator.DefaultGameProfile(target)); perr != nil {
				return 1, perr
			}
		}
		fmt.Printf("Perfil padrão atualizado para %q (%s)\n", saved.DefaultProfile, hudCfgPath)
		return 0, nil
	}

	if flagListProfs {
		defName := cfgStore.Get().DefaultProfile
		listed := profStore.List()
		fmt.Printf("Perfil padrão: %s\n", defName)
		if len(listed) == 0 {
			fmt.Println("  * default (padrão automático em memória)")
		}
		for _, p := range listed {
			mark := " "
			if p.GameID == defName {
				mark = "*"
			}
			fmt.Printf("  %s %-18s mode=%-5s xray=%-7s %s->%s auto=%v no_overlay=%v\n",
				mark, p.GameID, p.OverlayMode, p.XRayMode, p.FromLang, p.ToLang, p.AutoCapture, p.NoOverlay)
		}
		return 0, nil
	}

	gameCmdArgs := fs.Args()
	if flagStandalone {
		gameCmdArgs = nil
	}

	initialCfg := cfgStore.Get()
	gameID := resolveActiveProfileID(flagProfile, flagGame, gameCmdArgs, profStore, initialCfg.DefaultProfile)

	dbPath := resolveProjectPath(projectRoot, flagDBPath, filepath.Join("data/local", "mandarim.db"))
	cedictPath := resolveProjectPath(projectRoot, os.Getenv("CEDICT_PATH"), filepath.Join("data/raw", dictionary.CedictFilename))
	mediaDir := resolveProjectPath(projectRoot, os.Getenv("LOCAL_MEDIA_CACHE_DIR"), "data/media")

	bootCtx, cancelBoot := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelBoot()

	// Offline-first strictly: open local SQLite only; never connect to Supabase or spawn SyncWorker during gameplay.
	store, err := localdb.Open(bootCtx, dbPath)
	if err != nil {
		return 1, fmt.Errorf("falha ao abrir SQLite local (%s): %w", dbPath, err)
	}
	defer func() { _ = store.Close() }()

	userID := strings.TrimSpace(os.Getenv("LOCAL_USER_ID"))
	if userID == "" {
		userID, _ = store.GetMeta(bootCtx, "active_user_id")
	}

	hanziList, vocabList, cedictList, err := store.LoadEngineData(bootCtx, cedictPath)
	if err != nil {
		return 1, fmt.Errorf("falha ao carregar dicionário RAM offline: %w", err)
	}
	engine := dictionary.NewEngine(hanziList, vocabList, cedictList)
	if confMap, err := store.LoadConfusablesMap(bootCtx, userID); err == nil && len(confMap) > 0 {
		engine.SetConfusables(confMap)
	}

	hasInitialCfg := false
	if flagClipboard {
		initialCfg.WatchClipboard = true
		hasInitialCfg = true
	}
	if flagInteractive {
		initialCfg.ClickThroughDefault = false
		initialCfg.ShowToolbar = true
		hasInitialCfg = true
	}

	initial := profStore.Get(gameID)
	if presetName := strings.TrimSpace(flagInitPreset); presetName != "" {
		preset, ok := gametranslator.PresetProfile(presetName)
		if !ok {
			return 2, fmt.Errorf("preset desconhecido %q (use: minecraft | safe-online)", presetName)
		}
		if strings.TrimSpace(flagProfile) != "" || strings.TrimSpace(flagGame) != "" {
			preset.GameID = gameID
		} else {
			gameID = preset.GameID
		}
		savedPreset, serr := profStore.Save(preset)
		if serr != nil {
			return 1, serr
		}
		initial = savedPreset
		log.Printf("[hud] Preset %q aplicado e salvo no perfil %q", presetName, initial.GameID)
	} else if !profStore.Has(gameID) {
		if preset, ok := gametranslator.PresetProfile(gameID); ok {
			initial = preset
			if savedPreset, serr := profStore.Save(preset); serr == nil {
				initial = savedPreset
			}
			log.Printf("[hud] Preset automático criado para o perfil %q", gameID)
		}
	}
	if strings.TrimSpace(flagRegion) != "" {
		reg, rerr := gametranslator.ParseRegion(flagRegion)
		if rerr != nil {
			return 2, rerr
		}
		initial.Region = reg
	}
	if flagOverlayMode != "" {
		initial.OverlayMode = flagOverlayMode
	}
	if flagToLang != "" {
		initial.ToLang = flagToLang
	}
	if flagXRayMode != "" {
		initial.XRayMode = flagXRayMode
	}
	if flagTranslator != "" {
		initial.TranslatorProvider = flagTranslator
	}
	if flagModel != "" {
		initial.ModelProfile = flagModel
	}

	trCfg := translator.ConfigFromEnv()
	sidecarURL := "http://127.0.0.1:" + flagSidecarPort
	if os.Getenv("TRANSLATOR_LOCAL_URL") == "" {
		trCfg.LocalURL = sidecarURL
	} else {
		sidecarURL = trCfg.LocalURL
	}
	router := translator.NewRouter(trCfg)

	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()

	var (
		hotkeyListener *gametranslator.EvdevHotkeyListener
		clipWatcher    *gametranslator.ClipboardWatcher
	)

	hub, err := gametranslator.NewHub(gametranslator.HubConfig{
		Store:         store,
		UserID:        userID,
		Engine:        engine,
		Translator:    router,
		Capturer:      gametranslator.GrimSlurpCapturer{},
		OCR:           gametranslator.NewHTTPOCRClient(sidecarURL, 20*time.Second),
		ProfileStore:  profStore,
		ConfigStore:   cfgStore,
		Initial:       initial,
		InitialConfig: initialCfg,
		HasInitialCfg: hasInitialCfg,
		MediaDir:      mediaDir,
		OnConfigChange: func(next gametranslator.HUDConfig) {
			if hotkeyListener != nil {
				hotkeyListener.UpdateConfig(next)
			}
			if clipWatcher != nil {
				clipWatcher.SetEnabled(next.WatchClipboard)
			}
		},
		OnQuit: cancelRun,
	})
	if err != nil {
		return 1, err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+flagHUDPort)
	if err != nil {
		return 1, fmt.Errorf("porta do HUD 127.0.0.1:%s ocupada: %w", flagHUDPort, err)
	}
	hudBaseURL := "http://" + ln.Addr().String()
	httpSrv := &http.Server{
		Handler:           hub.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      65 * time.Second,
	}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[mandarim-hud] servidor HTTP encerrado: %v", err)
		}
	}()
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	hub.Start(runCtx)

	activeProf := hub.Profile()
	enableEvdev := hub.Config().EnableEvdevHotkeys
	if activeProf.EnableEvdev != nil {
		enableEvdev = *activeProf.EnableEvdev
	}
	if enableEvdev {
		hotkeyListener = gametranslator.NewEvdevHotkeyListener(hub.Config(), func(action string) {
			go func() {
				if _, aerr := hub.DispatchAction(runCtx, action); aerr != nil {
					log.Printf("[hud-hotkeys] erro ao executar %s: %v", action, aerr)
				}
			}()
		})
		hotkeyListener.Start(runCtx)
	}

	watchClip := hub.Config().WatchClipboard
	if !flagClipboard && activeProf.WatchClipboard != nil {
		watchClip = *activeProf.WatchClipboard
	}
	clipWatcher = gametranslator.NewClipboardWatcher(watchClip, func(ctx context.Context, text string) {
		if _, perr := hub.ProcessSubtitle(ctx, text, "clipboard"); perr != nil {
			log.Printf("[hud-clipboard] aviso: %v", perr)
		}
	})
	clipWatcher.Start(runCtx)

	log.Printf("[mandarim-hud] HUD offline pronto em %s/overlay/ · Controle externo: %s/control (perfil=%s, padrao=%s, passivo=%v, evdev=%v, db=%s)",
		hudBaseURL, hudBaseURL, activeProf.GameID, cfgStore.Get().DefaultProfile, !hub.HUDUI().Interactive, enableEvdev, dbPath)

	// Start isolated Python sidecar (RapidOCR + CTranslate2) if venv exists and not disabled.
	var sidecarCmd *exec.Cmd
	if !flagNoSidecar {
		sidecarCmd = startSidecarIfPresent(projectRoot, flagSidecarPort)
		if sidecarCmd != nil {
			defer stopChild(sidecarCmd, "sidecar")
		}
	}

	// Start GTK3 Layer-Shell WebKit overlay window unless --no-overlay or profile.NoOverlay.
	var overlayCmd *exec.Cmd
	overlayDone := make(chan error, 1)
	if !flagNoOverlay && (!activeProf.NoOverlay || flagInteractive) {
		overlayCmd = startOverlayProcess(projectRoot, hudBaseURL+"/overlay/", gameID)
		if overlayCmd != nil {
			go func() { overlayDone <- overlayCmd.Wait() }()
			defer stopChild(overlayCmd, "overlay")
		}
	}

	sigCtx, stopSig := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stopSig()

	// Wrapper mode (Steam/Lutris/Heroic `%command%`)
	if len(gameCmdArgs) > 0 {
		log.Printf("[mandarim-hud] Iniciando jogo: %s %s", gameCmdArgs[0], strings.Join(gameCmdArgs[1:], " "))
		gameCmd := exec.Command(gameCmdArgs[0], gameCmdArgs[1:]...)
		gameCmd.Stdin = os.Stdin
		gameCmd.Stdout = os.Stdout
		gameCmd.Stderr = os.Stderr
		if err := gameCmd.Start(); err != nil {
			return 1, fmt.Errorf("falha ao iniciar comando do jogo (%s): %w", gameCmdArgs[0], err)
		}
		gameDone := make(chan error, 1)
		go func() { gameDone <- gameCmd.Wait() }()

		select {
		case gerr := <-gameDone:
			cancelRun()
			if gerr == nil {
				return 0, nil
			}
			var exitErr *exec.ExitError
			if errors.As(gerr, &exitErr) {
				return exitErr.ExitCode(), nil
			}
			return 1, gerr
		case <-sigCtx.Done():
			log.Println("[mandarim-hud] Sinal recebido; encerrando...")
			if gameCmd.Process != nil {
				_ = gameCmd.Process.Signal(syscall.SIGTERM)
			}
			select {
			case <-gameDone:
			case <-time.After(3 * time.Second):
			}
			cancelRun()
			return 0, nil
		case <-runCtx.Done():
			// Overlay quit requested; keep game running or let user continue without HUD.
			log.Println("[mandarim-hud] Overlay fechado pelo usuário; aguardando encerramento do jogo...")
			gerr := <-gameDone
			if gerr == nil {
				return 0, nil
			}
			var exitErr *exec.ExitError
			if errors.As(gerr, &exitErr) {
				return exitErr.ExitCode(), nil
			}
			return 1, gerr
		}
	}

	// Standalone mode (wait until Ctrl+C or overlay closes)
	select {
	case <-sigCtx.Done():
		log.Println("[mandarim-hud] Encerrando modo standalone...")
	case <-runCtx.Done():
		log.Println("[mandarim-hud] Encerramento solicitado pelo HUD...")
	case oerr := <-overlayDone:
		if oerr != nil {
			log.Printf("[mandarim-hud] Overlay encerrado: %v", oerr)
		}
	}
	cancelRun()
	return 0, nil
}

func startSidecarIfPresent(projectRoot, port string) *exec.Cmd {
	venvPy := filepath.Join(projectRoot, "apps", "game-translator", ".venv", "bin", "python")
	workerPy := filepath.Join(projectRoot, "apps", "game-translator", "sidecar", "worker.py")
	if _, err := os.Stat(venvPy); err != nil {
		log.Printf("[mandarim-hud] Sidecar venv não instalado (%s); rodando em modo Dicionário+XRay (rode ./apps/game-translator/setup.sh para OCR+CTranslate2).", venvPy)
		return nil
	}
	if _, err := os.Stat(workerPy); err != nil {
		return nil
	}
	modelsDir := resolveProjectPath(projectRoot, os.Getenv("MLAB_MODELS_DIR"), "data/models")
	cmd := exec.Command(venvPy, workerPy, "--port", port, "--models-dir", modelsDir)
	setParentDeathSig(cmd)
	if cudaDir := findCUDA12LibDir(); cudaDir != "" {
		env := os.Environ()
		curLD := os.Getenv("LD_LIBRARY_PATH")
		if curLD != "" {
			env = append(env, "LD_LIBRARY_PATH="+cudaDir+":"+curLD)
		} else {
			env = append(env, "LD_LIBRARY_PATH="+cudaDir)
		}
		cmd.Env = env
	}
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		log.Printf("[mandarim-hud] aviso ao iniciar sidecar Python: %v", err)
		return nil
	}
	return cmd
}

func startOverlayProcess(projectRoot, url, gameID string) *exec.Cmd {
	overlayPy := filepath.Join(projectRoot, "apps", "game-translator", "overlay", "overlay.py")
	if _, err := os.Stat(overlayPy); err != nil {
		log.Printf("[mandarim-hud] aviso: overlay.py não encontrado em %s", overlayPy)
		return nil
	}
	// System python3 owns GI bindings (Gtk 3.0, GtkLayerShell 0.1, WebKit2 4.1).
	pyBin := "/usr/bin/python3"
	if _, err := os.Stat(pyBin); err != nil {
		pyBin = "python3"
	}
	cmd := exec.Command(pyBin, overlayPy, "--url", url, "--game", gameID)
	setParentDeathSig(cmd)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		log.Printf("[mandarim-hud] aviso ao iniciar overlay Wayland: %v", err)
		return nil
	}
	return cmd
}

func stopChild(cmd *exec.Cmd, name string) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		log.Printf("[mandarim-hud] %s finalizado com SIGKILL após timeout", name)
	}
}

func resolveProjectRoot() string {
	candidates := []string{}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, wd)
	}
	if exe, err := os.Executable(); err == nil {
		if realExe, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = realExe
		}
		exeDir := filepath.Dir(exe)
		candidates = append(candidates, exeDir, filepath.Join(exeDir, ".."))
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "go.mod")); err == nil {
			if abs, aerr := filepath.Abs(c); aerr == nil {
				return abs
			}
			return c
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func resolveProjectPath(root, override, relDefault string) string {
	target := strings.TrimSpace(override)
	if target == "" {
		target = relDefault
	}
	if filepath.IsAbs(target) {
		return target
	}
	return filepath.Join(root, target)
}

func resolveActiveProfileID(flagProfile, flagGame string, gameArgs []string, profStore *gametranslator.ProfileStore, cfgDefault string) string {
	for _, raw := range []string{flagProfile, flagGame, os.Getenv("MLAB_PROFILE"), os.Getenv("MLAB_GAME")} {
		if v := strings.TrimSpace(raw); v != "" {
			return v
		}
	}
	if len(gameArgs) > 0 {
		inferred := inferGameID(gameArgs[0])
		if inferred != "" && profStore != nil && profStore.Has(inferred) {
			return inferred
		}
	}
	if v := strings.TrimSpace(cfgDefault); v != "" {
		return v
	}
	return "default"
}

func inferGameID(cmdPath string) string {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(cmdPath), filepath.Ext(cmdPath)))
	base = strings.NewReplacer(" ", "-", "_", "-").Replace(base)
	switch base {
	case "", "sh", "bash", "env", "wine", "proton", "gamemoderun", "mangohud":
		return "game"
	default:
		return base
	}
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func findCUDA12LibDir() string {
	for _, dir := range []string{"/usr/local/lib/ollama/cuda_v12", "/usr/local/cuda-12/lib64", "/usr/local/cuda/lib64"} {
		if _, err := os.Stat(filepath.Join(dir, "libcublas.so.12")); err == nil {
			return dir
		}
	}
	return ""
}

func runCTL(args []string) (int, error) {
	port := envOrDefault("MLAB_HUD_PORT", "18765")
	var customTimeout time.Duration
	var posArgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Fprintln(os.Stderr, "Comandos disponíveis para `mandarim-hud ctl [--port 18765] [--timeout 25s] <comando>`:")
			for _, sp := range gametranslator.OrderedActionSpecs() {
				fmt.Fprintf(os.Stderr, "  %-20s %s\n", sp.CTLCommand, sp.LabelPT)
			}
			return 0, nil
		case strings.HasPrefix(a, "--port="):
			port = strings.TrimPrefix(a, "--port=")
		case strings.HasPrefix(a, "-port="):
			port = strings.TrimPrefix(a, "-port=")
		case (a == "--port" || a == "-port") && i+1 < len(args):
			i++
			port = args[i]
		case strings.HasPrefix(a, "--timeout="):
			d, perr := time.ParseDuration(strings.TrimPrefix(a, "--timeout="))
			if perr != nil || d <= 0 {
				return 2, fmt.Errorf("timeout inválido %q", strings.TrimPrefix(a, "--timeout="))
			}
			customTimeout = d
		case (a == "--timeout" || a == "-timeout") && i+1 < len(args):
			i++
			d, perr := time.ParseDuration(args[i])
			if perr != nil || d <= 0 {
				return 2, fmt.Errorf("timeout inválido %q", args[i])
			}
			customTimeout = d
		default:
			posArgs = append(posArgs, a)
		}
	}

	if len(posArgs) == 0 {
		return 2, errors.New("informe um comando: ex. mandarim-hud ctl capture (use --help para listar)")
	}
	act := gametranslator.NormalizeAction(posArgs[0])
	if act == "" {
		return 2, fmt.Errorf("comando desconhecido %q (use mandarim-hud ctl --help)", posArgs[0])
	}

	timeout := ctlTimeoutForAction(act, customTimeout)
	payload, err := json.Marshal(map[string]string{"action": act})
	if err != nil {
		return 1, err
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Post("http://127.0.0.1:"+port+"/api/action", "application/json", bytes.NewReader(payload))
	if err != nil {
		return 1, formatCTLError(port, act, timeout, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return 1, err
	}
	fmt.Println(strings.TrimSpace(string(body)))
	if resp.StatusCode >= 400 {
		return 1, nil
	}
	return 0, nil
}

func ctlTimeoutForAction(action string, override time.Duration) time.Duration {
	if override > 0 {
		return override
	}
	switch action {
	case "select_region":
		return 60 * time.Second
	case "capture", "capture_full":
		return 25 * time.Second
	default:
		return 8 * time.Second
	}
}

func formatCTLError(port, action string, timeout time.Duration, err error) error {
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return fmt.Errorf("tempo esgotado (%s) aguardando o HUD em 127.0.0.1:%s concluir %q: %w", timeout, port, action, err)
	}
	return fmt.Errorf("HUD não encontrado em 127.0.0.1:%s (inicie `mandarim-hud` antes de usar `ctl`): %w", port, err)
}
