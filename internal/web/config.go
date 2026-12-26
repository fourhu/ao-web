package web

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ListenAddr               string
	AOBaseURL                *url.URL
	PublicURL                *url.URL
	LoginToken               string
	NoPassword               bool
	SessionSecret            []byte
	SessionTTL               time.Duration
	CookieSecure             bool
	CookieName               string
	DefaultAgent             string
	CodexApprovalMode        string
	DefaultWorker            RoleDefaults
	DefaultOrchestrator      RoleDefaults
	DefaultOrchestratorRules string
	DefaultReviewer          RoleDefaults
	EnableAccountManagement  bool
	EnableSCMNetwork         bool
}

func LoadConfigFromEnv() (Config, error) {
	defaultAgent, err := normalizeDefaultAgent(getenvDefault("AO_WEB_DEFAULT_AGENT", getenvDefault("AO_AGENT", AllowedAgentPi)))
	if err != nil {
		return Config{}, err
	}
	codexApprovalMode := os.Getenv("AO_WEB_CODEX_APPROVAL_MODE")
	if err := validateCodexApprovalMode(codexApprovalMode); err != nil {
		return Config{}, err
	}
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
		u.Scheme = strings.ToLower(u.Scheme)
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || portFromAuthority(u.Host) == "invalid" {
			return Config{}, fmt.Errorf("AO_WEB_PUBLIC_URL must be an exact http(s) origin")
		}
		port := effectivePort(u.Scheme, u.Port())
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return Config{}, fmt.Errorf("AO_WEB_PUBLIC_URL has invalid port")
		}
		publicURL = u
	}

	noPassword := os.Getenv("AO_WEB_NO_PASSWORD") == "1"
	loginToken := os.Getenv("AO_WEB_LOGIN_TOKEN")
	if noPassword {
		// Pin localhost to a literal loopback address before binding the listener.
		if host, port, err := net.SplitHostPort(listen); err == nil && host == "localhost" {
			listen = net.JoinHostPort("127.0.0.1", port)
		}
		loginToken = ""
	} else if loginToken == "" {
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

	cfg := Config{
		ListenAddr:               listen,
		AOBaseURL:                aoURL,
		PublicURL:                publicURL,
		LoginToken:               loginToken,
		NoPassword:               noPassword,
		SessionSecret:            secret,
		SessionTTL:               ttl,
		CookieSecure:             cookieSecure,
		CookieName:               "ao_web_session",
		DefaultAgent:             defaultAgent,
		CodexApprovalMode:        codexApprovalMode,
		DefaultWorker:            readRoleDefaults("WORKER"),
		DefaultOrchestrator:      readRoleDefaults("ORCHESTRATOR"),
		DefaultOrchestratorRules: strings.TrimSpace(os.Getenv("AO_WEB_ORCHESTRATOR_RULES")),
		DefaultReviewer:          readRoleDefaults("REVIEWER"),
		EnableAccountManagement:  os.Getenv("AO_WEB_ENABLE_ACCOUNT_MANAGEMENT") == "1",
		EnableSCMNetwork:         os.Getenv("AO_WEB_ENABLE_SCM_NETWORK") == "1",
	}
	if err := cfg.validateNoPassword(); err != nil {
		return Config{}, err
	}
	if err := cfg.normalizeRoleDefaults(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (cfg Config) validateNoPassword() error {
	if !cfg.NoPassword {
		return nil
	}
	if cfg.PublicURL != nil {
		return fmt.Errorf("AO_WEB_NO_PASSWORD cannot be combined with AO_WEB_PUBLIC_URL")
	}
	host, port, err := net.SplitHostPort(cfg.ListenAddr)
	if err != nil || !validPort(port) || (host != "127.0.0.1" && host != "::1") {
		return fmt.Errorf("AO_WEB_NO_PASSWORD requires a loopback listener on 127.0.0.1, localhost or [::1]")
	}
	return nil
}

func readRoleDefaults(role string) RoleDefaults {
	prefix := "AO_WEB_" + role + "_"
	return RoleDefaults{
		Agent:  os.Getenv(prefix + "AGENT"),
		Model:  os.Getenv(prefix + "MODEL"),
		Effort: os.Getenv(prefix + "EFFORT"),
	}
}

func (cfg *Config) normalizeRoleDefaults() error {
	for _, item := range []struct {
		name     string
		defaults *RoleDefaults
	}{
		{"worker", &cfg.DefaultWorker},
		{"orchestrator", &cfg.DefaultOrchestrator},
		{"reviewer", &cfg.DefaultReviewer},
	} {
		normalized, err := normalizeRoleDefaults(cfg.DefaultAgent, item.name, *item.defaults)
		if err != nil {
			return err
		}
		*item.defaults = normalized
	}
	return nil
}

func validateCodexApprovalMode(mode string) error {
	switch mode {
	case "", "auto", "accept-edits", "default":
		return nil
	default:
		return fmt.Errorf("invalid AO_WEB_CODEX_APPROVAL_MODE %q (expected auto, accept-edits or default)", mode)
	}
}

func normalizeDefaultAgent(agent string) (string, error) {
	agent = strings.ToLower(strings.TrimSpace(agent))
	if agent == "" {
		agent = AllowedAgentPi
	}
	if !IsAllowedWebAgent(agent) {
		return "", fmt.Errorf("invalid default agent %q (expected pi, codex or opencode)", agent)
	}
	return agent, nil
}

func getenvDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
