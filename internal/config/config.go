package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Address           string
	DataFile          string
	APIToken          string
	TushareToken      string
	SecureCookie      bool
	AllowRegistration bool
	SessionTTL        time.Duration
	Version           string
	Timeout           time.Duration
	MarketStaleAfter  time.Duration
	MonitorEnabled    bool
	MonitorSymbol     string
	MonitorInterval   time.Duration
	NotifyURL         string
	NotifyAppID       string
	NotifyToken       string
}

func Load() Config {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "19377"
	}
	address := strings.TrimSpace(os.Getenv("MT6_ADDRESS"))
	if address == "" {
		address = "0.0.0.0:" + port
	}
	dataDir := strings.TrimSpace(os.Getenv("MT6_DATA_DIR"))
	if dataDir == "" {
		dataDir = "data/go"
	}
	apiToken := strings.TrimSpace(os.Getenv("API_TOKEN"))
	if strings.HasPrefix(apiToken, "your-") {
		apiToken = ""
	}
	tushareToken := strings.TrimSpace(os.Getenv("TUSHARE_TOKEN"))
	if strings.HasPrefix(tushareToken, "your-") {
		tushareToken = ""
	}
	secure := false
	if raw, err := strconv.ParseBool(strings.TrimSpace(os.Getenv("MT6_HTTPS"))); err == nil {
		secure = raw
	}
	timeout := 12 * time.Second
	if raw := strings.TrimSpace(os.Getenv("MT6_REQUEST_TIMEOUT")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			timeout = parsed
		}
	}
	allowRegistration := true
	if raw := strings.TrimSpace(os.Getenv("ALLOW_REGISTRATION")); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			allowRegistration = parsed
		}
	}
	sessionTTL := 7 * 24 * time.Hour
	if raw := strings.TrimSpace(os.Getenv("SESSION_TTL")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed >= time.Hour {
			sessionTTL = parsed
		}
	}
	marketStaleAfter := 3 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("MT6_MARKET_STALE_AFTER")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed >= time.Second {
			marketStaleAfter = parsed
		}
	}
	monitorEnabled := false
	if raw := strings.TrimSpace(os.Getenv("MT6_MONITOR_ENABLED")); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			monitorEnabled = parsed
		}
	}
	monitorSymbol := strings.TrimSpace(os.Getenv("MT6_MONITOR_SYMBOL"))
	if monitorSymbol == "" {
		monitorSymbol = "600590"
	}
	monitorInterval := 30 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("MT6_MONITOR_INTERVAL")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed >= 5*time.Minute {
			monitorInterval = parsed
		}
	}
	notifyURL := strings.TrimSpace(os.Getenv("MT6_NOTIFY_URL"))
	notifyAppID := strings.TrimSpace(os.Getenv("MT6_NOTIFY_APP_ID"))
	notifyToken := strings.TrimSpace(os.Getenv("MT6_NOTIFY_TOKEN"))
	if strings.HasPrefix(notifyToken, "your-") {
		notifyToken = ""
	}
	return Config{
		Address:           address,
		DataFile:          strings.TrimRight(dataDir, "/") + "/state.json",
		APIToken:          apiToken,
		TushareToken:      tushareToken,
		SecureCookie:      secure,
		AllowRegistration: allowRegistration,
		SessionTTL:        sessionTTL,
		Version:           "2.6.0",
		Timeout:           timeout,
		MarketStaleAfter:  marketStaleAfter,
		MonitorEnabled:    monitorEnabled,
		MonitorSymbol:     monitorSymbol,
		MonitorInterval:   monitorInterval,
		NotifyURL:         notifyURL,
		NotifyAppID:       notifyAppID,
		NotifyToken:       notifyToken,
	}
}

func ResolveTushareToken() string {
	if token := strings.TrimSpace(os.Getenv("TUSHARE_TOKEN")); token != "" && !strings.HasPrefix(token, "your-") {
		return token
	}
	path := strings.TrimSpace(os.Getenv("MT6_TUSHARE_CREDENTIAL_FILE"))
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		path = filepath.Join(home, ".workbuddy", "credentials", "tushare.json")
	}
	token, err := LoadTushareTokenFromFile(path)
	if err != nil {
		return ""
	}
	return token
}

func LoadTushareTokenFromFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", os.ErrPermission
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", err
	}
	token := strings.TrimSpace(payload.Token)
	if token == "" {
		return "", os.ErrInvalid
	}
	return token, nil
}
