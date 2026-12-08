package config

import (
	"os"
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
	return Config{
		Address:           address,
		DataFile:          strings.TrimRight(dataDir, "/") + "/state.json",
		APIToken:          apiToken,
		TushareToken:      tushareToken,
		SecureCookie:      secure,
		AllowRegistration: allowRegistration,
		SessionTTL:        sessionTTL,
		Version:           "2.4.1",
		Timeout:           timeout,
		MarketStaleAfter:  marketStaleAfter,
	}
}
