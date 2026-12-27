package config

import (
	"fmt"
	"net/url"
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
	StorageDriver     string
	AuthMode          string
	OpenCloudURL      string
	OpenCloudInsecure bool
	AdminEmails       []string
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

// DSNFromMySQLURL converts mysql://user:pass@host:port/database?params into a go-sql-driver DSN.
func DSNFromMySQLURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid database URL: %w", err)
	}
	if u.Scheme != "mysql" {
		return "", fmt.Errorf("unsupported database URL scheme: %q", u.Scheme)
	}
	if u.User == nil || u.User.Username() == "" {
		return "", fmt.Errorf("database URL must contain a user")
	}
	pass, _ := u.User.Password()
	host := u.Host
	if host == "" {
		return "", fmt.Errorf("database URL must contain a host")
	}
	if !strings.Contains(host, ":") {
		host += ":3306"
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" {
		return "", fmt.Errorf("database URL must contain a database name")
	}
	q := u.Query()
	if q.Get("charset") == "" {
		q.Set("charset", "utf8mb4")
	}
	if q.Get("collation") == "" {
		q.Set("collation", "utf8mb4_unicode_ci")
	}
	if q.Get("multiStatements") == "" {
		q.Set("multiStatements", "true")
	}
	return fmt.Sprintf("%s:%s@tcp(%s)/%s?%s", u.User.Username(), pass, host, name, q.Encode()), nil
}

func Load() (*Config, error) {
	port := envInt("APP_PORT", 22300)
	baseURL := strings.TrimRight(envStr("APP_BASE_URL", fmt.Sprintf("http://localhost:%d", port)), "/")

	dsn := ""
	if dbURL := envStr("JOPLIN_DB", ""); dbURL != "" {
		var err error
		dsn, err = DSNFromMySQLURL(dbURL)
		if err != nil {
			return nil, err
		}
	}
	if dsn == "" {
		dsn = envStr("JOPLIN_DB_DSN", "")
	}
	if dsn == "" {
		host := envStr("MYSQL_HOST", "127.0.0.1")
		mport := envStr("MYSQL_PORT", "3306")
		user := envStr("MYSQL_USER", "joplin")
		pass := envStr("MYSQL_PASSWORD", "joplin")
		name := envStr("MYSQL_DATABASE", "joplin")
		dsn = fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&collation=utf8mb4_unicode_ci&multiStatements=true", user, pass, host, mport, name)
	}

	authMode := strings.ToLower(envStr("JOPLIN_AUTH_MODE", "local"))
	if authMode != "local" && authMode != "opencloud" {
		return nil, fmt.Errorf("invalid JOPLIN_AUTH_MODE: %q (expected local or opencloud)", authMode)
	}
	openCloudURL := strings.TrimRight(envStr("OPENCLOUD_URL", ""), "/")
	if authMode == "opencloud" && openCloudURL == "" {
		return nil, fmt.Errorf("OPENCLOUD_URL is required when JOPLIN_AUTH_MODE=opencloud")
	}

	storageDriver := envStr("STORAGE_DRIVER", "")
	if storageDriver == "" {
		switch strings.ToLower(envStr("JOPLIN_STORAGE_TYPE", "")) {
		case "", "database":
		case "filesystem", "fs":
			path := envStr("JOPLIN_STORAGE_PATH", "")
			if path == "" {
				return nil, fmt.Errorf("JOPLIN_STORAGE_PATH is required when JOPLIN_STORAGE_TYPE=filesystem")
			}
			storageDriver = "Type=Filesystem;Path=" + path
		case "s3":
			bucket := envStr("JOPLIN_S3_BUCKET", "")
			region := envStr("JOPLIN_S3_REGION", "")
			endpoint := envStr("JOPLIN_S3_ENDPOINT", "")
			accessKey := envStr("JOPLIN_S3_ACCESS_KEY", "")
			secretKey := envStr("JOPLIN_S3_SECRET_KEY", "")
			if bucket == "" {
				return nil, fmt.Errorf("JOPLIN_S3_BUCKET is required when JOPLIN_STORAGE_TYPE=s3")
			}
			if region == "" && endpoint == "" {
				return nil, fmt.Errorf("JOPLIN_S3_REGION or JOPLIN_S3_ENDPOINT is required when JOPLIN_STORAGE_TYPE=s3")
			}
			if accessKey == "" || secretKey == "" {
				return nil, fmt.Errorf("JOPLIN_S3_ACCESS_KEY and JOPLIN_S3_SECRET_KEY are required when JOPLIN_STORAGE_TYPE=s3")
			}
			storageDriver = "Type=S3;Bucket=" + bucket
			if region != "" {
				storageDriver += ";Region=" + region
			}
			if endpoint != "" {
				storageDriver += ";Endpoint=" + endpoint
			}
			storageDriver += ";AccessKeyId=" + accessKey + ";SecretAccessKeyId=" + secretKey
		default:
			return nil, fmt.Errorf("invalid JOPLIN_STORAGE_TYPE: %q (expected database, filesystem or s3)", envStr("JOPLIN_STORAGE_TYPE", ""))
		}
	}

	var adminEmails []string
	for _, e := range strings.Split(envStr("JOPLIN_ADMIN_EMAILS", ""), ",") {
		e = strings.ToLower(strings.TrimSpace(e))
		if e != "" {
			adminEmails = append(adminEmails, e)
		}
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
		StorageDriver:     storageDriver,
		AuthMode:          authMode,
		OpenCloudURL:      openCloudURL,
		OpenCloudInsecure: envBool("OPENCLOUD_TLS_INSECURE", false),
		AdminEmails:       adminEmails,
	}, nil
}
