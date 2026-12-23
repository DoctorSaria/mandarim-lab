package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type secretsFilePayload struct {
	Profiles map[ProfileName]ProfileConfig `json:"profiles"`
}

// SecretStore persists isolated LLM profile credentials in a local-only JSON file (mode 0600).
// It never shares or falls back between profiles.
type SecretStore struct {
	path string
	mu   sync.RWMutex
	data secretsFilePayload
}

// OpenSecretStore loads (or prepares) the local secrets JSON file at path.
func OpenSecretStore(path string) (*SecretStore, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		p = filepath.Join("data", "local", "llm_secrets.json")
	}
	s := &SecretStore{
		path: p,
		data: secretsFilePayload{
			Profiles: make(map[ProfileName]ProfileConfig),
		},
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("falha ao ler arquivo de credenciais LLM %s: %w", p, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return s, nil
	}
	var parsed secretsFilePayload
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("falha ao interpretar credenciais LLM %s: %w", p, err)
	}
	if parsed.Profiles == nil {
		parsed.Profiles = make(map[ProfileName]ProfileConfig)
	}
	s.data = parsed
	return s, nil
}

// Path returns the filesystem path backing this SecretStore.
func (s *SecretStore) Path() string {
	return s.path
}

// GetProfile returns the exact credentials for profile without falling back to any other profile.
func (s *SecretStore) GetProfile(profile ProfileName) (ProfileConfig, error) {
	if !IsValidProfile(profile) {
		return ProfileConfig{}, fmt.Errorf("%w: %q", ErrUnknownProfile, profile)
	}
	s.mu.RLock()
	cfg, ok := s.data.Profiles[profile]
	s.mu.RUnlock()

	if !ok {
		return ProfileConfig{}, fmt.Errorf("%w: %s", ErrProfileNotConfigured, profile)
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.DefaultPromptMode = NormalizePromptMode(string(cfg.DefaultPromptMode))
	if cfg.BaseURL == "" || cfg.Model == "" || cfg.APIKey == "" {
		return ProfileConfig{}, fmt.Errorf("%w: %s", ErrProfileNotConfigured, profile)
	}
	return cfg, nil
}

// GetMaskedStatus returns safe, masked metadata for profile without ever exposing the API key.
func (s *SecretStore) GetMaskedStatus(profile ProfileName) MaskedProfileStatus {
	if !IsValidProfile(profile) {
		return MaskedProfileStatus{Profile: profile, DefaultPromptMode: PromptModePTPref}
	}
	s.mu.RLock()
	cfg, ok := s.data.Profiles[profile]
	s.mu.RUnlock()

	def := defaultProfileConfig(profile)
	if !ok {
		return def.ToMaskedStatus(profile)
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = def.BaseURL
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = def.Model
	}
	cfg.DefaultPromptMode = NormalizePromptMode(string(cfg.DefaultPromptMode))
	return cfg.ToMaskedStatus(profile)
}

// SaveProfile updates only the named profile. If update.APIKey is blank, the existing key is preserved.
func (s *SecretStore) SaveProfile(profile ProfileName, update ProfileConfig) (MaskedProfileStatus, error) {
	if !IsValidProfile(profile) {
		return MaskedProfileStatus{}, fmt.Errorf("%w: %q", ErrUnknownProfile, profile)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.data.Profiles == nil {
		s.data.Profiles = make(map[ProfileName]ProfileConfig)
	}
	cur := s.data.Profiles[profile]
	def := defaultProfileConfig(profile)

	nextBase := strings.TrimRight(strings.TrimSpace(update.BaseURL), "/")
	if nextBase == "" {
		nextBase = strings.TrimRight(strings.TrimSpace(cur.BaseURL), "/")
	}
	if nextBase == "" {
		nextBase = def.BaseURL
	}

	nextModel := strings.TrimSpace(update.Model)
	if nextModel == "" {
		nextModel = strings.TrimSpace(cur.Model)
	}
	if nextModel == "" {
		nextModel = def.Model
	}

	nextKey := strings.TrimSpace(update.APIKey)
	if nextKey == "" {
		nextKey = strings.TrimSpace(cur.APIKey)
	}

	nextMode := cur.DefaultPromptMode
	if strings.TrimSpace(string(update.DefaultPromptMode)) != "" {
		nextMode = NormalizePromptMode(string(update.DefaultPromptMode))
	} else {
		nextMode = NormalizePromptMode(string(nextMode))
	}

	nextLevel := def.DefaultMandarinLevel
	if update.DefaultMandarinLevel != nil {
		lvl := ClampMandarinLevel(*update.DefaultMandarinLevel)
		nextLevel = &lvl
		if lvl == 4 {
			nextMode = PromptModeZHPref
		} else {
			nextMode = PromptModePTPref
		}
	} else if strings.TrimSpace(string(update.DefaultPromptMode)) != "" {
		lvl := DefaultMandarinLevel
		if nextMode == PromptModeZHPref {
			lvl = 4
		}
		nextLevel = &lvl
	} else if cur.DefaultMandarinLevel != nil {
		lvl := ClampMandarinLevel(*cur.DefaultMandarinLevel)
		nextLevel = &lvl
	} else if nextMode == PromptModeZHPref {
		lvl := 4
		nextLevel = &lvl
	}

	nextMem := cur.DefaultMemoryLimit
	if update.DefaultMemoryLimit > 0 {
		nextMem = ClampMemoryLimit(update.DefaultMemoryLimit)
	}
	nextMem = ClampMemoryLimit(nextMem)

	nextRespMode := cur.ResponseMode
	nextPinyinMode := cur.PinyinMode
	nextUseSRS := cur.UseSRSContext
	nextAllowEx := cur.AllowExampleSuggestions
	if profile == ProfileTutor {
		if strings.TrimSpace(update.ResponseMode) != "" {
			nextRespMode = NormalizeTutorResponseMode(update.ResponseMode)
		} else if strings.TrimSpace(nextRespMode) == "" {
			nextRespMode = def.ResponseMode
		} else {
			nextRespMode = NormalizeTutorResponseMode(nextRespMode)
		}
		if strings.TrimSpace(update.PinyinMode) != "" {
			nextPinyinMode = NormalizeTutorPinyinMode(update.PinyinMode)
		} else if strings.TrimSpace(nextPinyinMode) == "" {
			nextPinyinMode = def.PinyinMode
		} else {
			nextPinyinMode = NormalizeTutorPinyinMode(nextPinyinMode)
		}
		if update.UseSRSContext != nil {
			v := *update.UseSRSContext
			nextUseSRS = &v
		} else if nextUseSRS == nil && def.UseSRSContext != nil {
			v := *def.UseSRSContext
			nextUseSRS = &v
		}
		if update.AllowExampleSuggestions != nil {
			v := *update.AllowExampleSuggestions
			nextAllowEx = &v
		} else if nextAllowEx == nil && def.AllowExampleSuggestions != nil {
			v := *def.AllowExampleSuggestions
			nextAllowEx = &v
		}
	}

	next := ProfileConfig{
		BaseURL:                 nextBase,
		APIKey:                  nextKey,
		Model:                   nextModel,
		DefaultPromptMode:       nextMode,
		DefaultMandarinLevel:    nextLevel,
		DefaultMemoryLimit:      nextMem,
		ResponseMode:            nextRespMode,
		PinyinMode:              nextPinyinMode,
		UseSRSContext:           nextUseSRS,
		AllowExampleSuggestions: nextAllowEx,
	}
	s.data.Profiles[profile] = next
	if err := s.persistLocked(); err != nil {
		s.data.Profiles[profile] = cur
		return MaskedProfileStatus{}, err
	}
	return next.ToMaskedStatus(profile), nil
}

// ClearAPIKey removes the stored API key for profile while preserving its non-secret settings.
func (s *SecretStore) ClearAPIKey(profile ProfileName) (MaskedProfileStatus, error) {
	if !IsValidProfile(profile) {
		return MaskedProfileStatus{}, fmt.Errorf("%w: %q", ErrUnknownProfile, profile)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cur := s.data.Profiles[profile]
	prevKey := cur.APIKey
	cur.APIKey = ""
	if s.data.Profiles == nil {
		s.data.Profiles = make(map[ProfileName]ProfileConfig)
	}
	s.data.Profiles[profile] = cur
	if err := s.persistLocked(); err != nil {
		cur.APIKey = prevKey
		s.data.Profiles[profile] = cur
		return MaskedProfileStatus{}, err
	}

	def := defaultProfileConfig(profile)
	if strings.TrimSpace(cur.BaseURL) == "" {
		cur.BaseURL = def.BaseURL
	}
	if strings.TrimSpace(cur.Model) == "" {
		cur.Model = def.Model
	}
	cur.DefaultPromptMode = NormalizePromptMode(string(cur.DefaultPromptMode))
	return cur.ToMaskedStatus(profile), nil
}

func (s *SecretStore) persistLocked() error {
	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("falha ao criar diretório %s: %w", dir, err)
		}
	}
	payload, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return fmt.Errorf("falha ao serializar credenciais LLM: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".llm_secrets-*.tmp")
	if err != nil {
		return fmt.Errorf("falha ao criar arquivo temporário de credenciais LLM: %w", err)
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("falha ao definir permissão 0600 em %s: %w", tmpPath, err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("falha ao gravar credenciais LLM: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("falha ao sincronizar arquivo de credenciais LLM: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("falha ao fechar arquivo temporário de credenciais LLM: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return fmt.Errorf("falha ao substituir %s: %w", s.path, err)
	}
	if err := os.Chmod(s.path, 0o600); err != nil {
		return fmt.Errorf("falha ao garantir permissão 0600 em %s: %w", s.path, err)
	}
	success = true
	return nil
}
