package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port              int
	BaseURL           string
	AppName           string
	Version           string
	Env               string
	EmailLoginEnabled bool
	LocalAuthEnabled  bool
	ItemSizeHardLimit int64
	DSN               string
	MailerEnabled     bool
	AdminPassword     string
}

func envStr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func envInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func Load() *Config {
	port := envInt("APP_PORT", 22300)
	baseURL := strings.TrimRight(envStr("APP_BASE_URL", fmt.Sprintf("http://localhost:%d", port)), "/")

	dsn := envStr("JOPLIN_DB_DSN", "")
	if dsn == "" {
		host := envStr("MYSQL_HOST", "127.0.0.1")
		mport := envStr("MYSQL_PORT", "3306")
		user := envStr("MYSQL_USER", "joplin")
		pass := envStr("MYSQL_PASSWORD", "joplin")
		name := envStr("MYSQL_DATABASE", "joplin")
		dsn = fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&collation=utf8mb4_unicode_ci&multiStatements=true", user, pass, host, mport, name)
	}

	return &Config{
		Port:              port,
		BaseURL:           baseURL,
		AppName:           envStr("APP_NAME", "Joplin Server"),
		Version:           "3.8.1",
		Env:               envStr("APP_ENV", "prod"),
		EmailLoginEnabled: envBool("API_EMAIL_LOGIN_ENABLED", true),
		LocalAuthEnabled:  envBool("LOCAL_AUTH_ENABLED", true),
		ItemSizeHardLimit: 250000000,
		DSN:               dsn,
		MailerEnabled:     false,
		AdminPassword:     envStr("DEFAULT_ADMIN_PASSWORD", ""),
	}
}
