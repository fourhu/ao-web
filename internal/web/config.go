package web

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"time"
)

type Config struct {
	ListenAddr    string
	AOBaseURL     *url.URL
	PublicURL     *url.URL
	LoginToken    string
	SessionSecret []byte
	SessionTTL    time.Duration
	CookieSecure  bool
	CookieName    string
}

func LoadConfigFromEnv() (Config, error) {
	listen := getenvDefault("AO_WEB_LISTEN", "127.0.0.1:8080")
	aoURLRaw := getenvDefault("AO_WEB_AO_URL", "http://127.0.0.1:3001")
	aoURL, err := url.Parse(aoURLRaw)
	if err != nil {
		return Config{}, fmt.Errorf("parse AO_WEB_AO_URL: %w", err)
	}
	if aoURL.Scheme != "http" {
		return Config{}, fmt.Errorf("AO_WEB_AO_URL must be http, got %q", aoURL.Scheme)
	}

	var publicURL *url.URL
	if raw := os.Getenv("AO_WEB_PUBLIC_URL"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse AO_WEB_PUBLIC_URL: %w", err)
		}
		publicURL = u
	}

	loginToken := os.Getenv("AO_WEB_LOGIN_TOKEN")
	if loginToken == "" {
		return Config{}, fmt.Errorf("AO_WEB_LOGIN_TOKEN is required")
	}

	secretRaw := os.Getenv("AO_WEB_SESSION_SECRET")
	var secret []byte
	if secretRaw == "" {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return Config{}, fmt.Errorf("generate session secret: %w", err)
		}
	} else {
		decoded, err := base64.StdEncoding.DecodeString(secretRaw)
		if err != nil {
			return Config{}, fmt.Errorf("decode AO_WEB_SESSION_SECRET(base64): %w", err)
		}
		if len(decoded) < 32 {
			return Config{}, fmt.Errorf("AO_WEB_SESSION_SECRET must decode to >=32 bytes")
		}
		secret = decoded
	}

	cookieSecure := os.Getenv("AO_WEB_COOKIE_SECURE") == "1"
	ttl := 12 * time.Hour
	if raw := os.Getenv("AO_WEB_SESSION_TTL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse AO_WEB_SESSION_TTL: %w", err)
		}
		ttl = d
	}

	return Config{
		ListenAddr:    listen,
		AOBaseURL:     aoURL,
		PublicURL:     publicURL,
		LoginToken:    loginToken,
		SessionSecret: secret,
		SessionTTL:    ttl,
		CookieSecure:  cookieSecure,
		CookieName:    "ao_web_session",
	}, nil
}

func getenvDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
