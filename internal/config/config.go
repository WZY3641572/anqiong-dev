package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr           string
	DataDir        string
	DBPath         string
	ReportsDir     string
	LabDir         string
	SetupToken     string
	Version        string
	BuildTime      string
	TrustedProxies []string
}

var MaxConcurrentTasks = 3

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func Load(version, buildTime string) (*Config, error) {
	dataDir := env("ANQIONG_DATA_DIR", "data")
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, err
	}
	cfg := &Config{
		Addr:       env("ANQIONG_BIND", "127.0.0.1:8787"),
		DataDir:    abs,
		DBPath:     filepath.Join(abs, "anqiong.db"),
		ReportsDir: filepath.Join(abs, "reports"),
		LabDir:     filepath.Join(abs, "lab"),
		Version:    version,
		BuildTime:  buildTime,
	}
	if err := os.MkdirAll(cfg.ReportsDir, 0o750); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.LabDir, 0o750); err != nil {
		return nil, err
	}
	cfg.SetupToken = env("ANQIONG_SETUP_TOKEN", "")
	if cfg.SetupToken == "" {
		cfg.SetupToken = loadOrCreateToken(filepath.Join(abs, "setup-token"))
	}
	if n, err := strconv.Atoi(env("ANQIONG_MAX_CONCURRENT_TASKS", "3")); err == nil && n > 0 {
		MaxConcurrentTasks = n
	}
	if raw := strings.TrimSpace(os.Getenv("ANQIONG_TRUSTED_PROXIES")); raw != "" {
		for _, item := range strings.Split(raw, ",") {
			if item = strings.TrimSpace(item); item != "" {
				cfg.TrustedProxies = append(cfg.TrustedProxies, item)
			}
		}
	}
	return cfg, nil
}

func loadOrCreateToken(path string) string {
	if b, err := os.ReadFile(path); err == nil {
		if s := strings.TrimSpace(string(b)); len(s) >= 16 {
			return s
		}
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "setup-" + strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	token := hex.EncodeToString(buf)
	_ = os.WriteFile(path, []byte(token+"\n"), 0o600)
	return token
}
