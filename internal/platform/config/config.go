package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Database DatabaseConfig
	Redis    RedisConfig
	App      AppConfig
}

type DatabaseConfig struct {
	Host     string
	Port     string
	User     string
	Password string
	DBName   string
	SSLMode  string
}

func (c DatabaseConfig) DSN() string {
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(c.User, c.Password),
		Host:     net.JoinHostPort(c.Host, c.Port),
		Path:     "/" + c.DBName,
		RawQuery: "sslmode=" + url.QueryEscape(c.SSLMode),
	}
	return u.String()
}

type RedisConfig struct {
	Host     string
	Port     string
	User     string
	Password string
	DB       int
}

func (c RedisConfig) Addr() string {
	return net.JoinHostPort(c.Host, c.Port)
}

type AppConfig struct {
	Env                 string
	Port                string
	URL                 string
	Version             string
	TelegramBotToken    string
	TelegramBotUsername string
	SupportUsername     string
	JWTSecret           string
	YooKassaShopID      string
	YooKassaSecretKey   string
	MiniAppURL          string
	MiniAppName         string
	AuthMaxAge          time.Duration
	RateLimitPerMin     int
	CORSOrigins         []string
	OTLPEndpoint        string
	WorkerPoll          time.Duration
	WorkerBatch         int
	AdminToken          string
	ReportHideThreshold int
	PointsReviewPublish int
	// PointsReviewsPerDay caps the reviews paid per user in 24 hours; 0 means no limit.
	PointsReviewsPerDay int
	PointsLikeGiven     int
	PointsLikeReceived  int
	PointsFollower      int
	SMTPHost            string
	SMTPPort            int
	SMTPUser            string
	SMTPPassword        string
	SMTPFrom            string
	MediaStorageDir     string
	MediaPublicPrefix   string
	MediaUploadsPerHour int
	ListsTemplateQuota  int
	ListsResultQuota    int
	ListsReportsPerHour int
}

func Load() (*Config, error) {
	if _, err := os.Stat(filepath.Join(".", ".env")); err == nil {
		_ = godotenv.Load()
	}

	redisDB, err := atoiDefault("REDIS_DB", 0)
	if err != nil {
		return nil, err
	}
	rateLimit, err := atoiDefault("RATE_LIMIT_PER_MIN", 60)
	if err != nil {
		return nil, err
	}
	workerBatch, err := atoiDefault("WORKER_BATCH_SIZE", 50)
	if err != nil {
		return nil, err
	}
	authMaxAge, err := durationDefault("AUTH_MAX_AGE", 24*time.Hour)
	if err != nil {
		return nil, err
	}
	workerPoll, err := durationDefault("WORKER_POLL_INTERVAL", 2*time.Second)
	if err != nil {
		return nil, err
	}
	reportHideThreshold, err := atoiDefault("REPORT_HIDE_THRESHOLD", 10)
	if err != nil {
		return nil, err
	}
	pointsReviewPublish, err := atoiDefault("POINTS_REVIEW_PUBLISH", 5)
	if err != nil {
		return nil, err
	}
	pointsReviewsPerDay, err := atoiDefault("POINTS_REVIEW_DAILY_LIMIT", 3)
	if err != nil {
		return nil, err
	}
	pointsLikeGiven, err := atoiDefault("POINTS_LIKE_GIVEN", 0)
	if err != nil {
		return nil, err
	}
	pointsLikeReceived, err := atoiDefault("POINTS_LIKE_RECEIVED", 1)
	if err != nil {
		return nil, err
	}
	pointsFollower, err := atoiDefault("POINTS_FOLLOWER", 2)
	if err != nil {
		return nil, err
	}
	smtpPort, err := atoiDefault("SMTP_PORT", 587)
	if err != nil {
		return nil, err
	}
	mediaUploadsPerHour, err := atoiDefault("MEDIA_UPLOADS_PER_HOUR", 120)
	if err != nil {
		return nil, err
	}
	listsTemplateQuota, err := atoiDefault("LISTS_TEMPLATE_QUOTA", 50)
	if err != nil {
		return nil, err
	}
	listsResultQuota, err := atoiDefault("LISTS_RESULT_QUOTA", 200)
	if err != nil {
		return nil, err
	}
	listsReportsPerHour, err := atoiDefault("LISTS_REPORTS_PER_HOUR", 20)
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		Database: DatabaseConfig{
			Host:     getEnv("DB_HOST", "localhost"),
			Port:     getEnv("DB_PORT", "5432"),
			User:     getEnv("DB_USER", "postgres"),
			Password: os.Getenv("DB_PASSWORD"),
			DBName:   getEnv("DB_NAME", "review"),
			SSLMode:  getEnv("DB_SSLMODE", "disable"),
		},
		Redis: RedisConfig{
			Host:     getEnv("REDIS_HOST", "localhost"),
			Port:     getEnv("REDIS_PORT", "6379"),
			User:     os.Getenv("REDIS_USER"),
			Password: os.Getenv("REDIS_PASSWORD"),
			DB:       redisDB,
		},
		App: AppConfig{
			Env:                 getEnv("APP_ENV", "development"),
			Port:                getEnv("APP_PORT", "8080"),
			URL:                 getEnv("APP_URL", "http://localhost:8080"),
			Version:             getEnv("APP_VERSION", "dev"),
			TelegramBotToken:    os.Getenv("TELEGRAM_BOT_TOKEN"),
			TelegramBotUsername: os.Getenv("TELEGRAM_BOT_USERNAME"),
			SupportUsername:     os.Getenv("SUPPORT_USERNAME"),
			JWTSecret:           os.Getenv("JWT_SECRET"),
			YooKassaShopID:      os.Getenv("YOOKASSA_SHOP_ID"),
			YooKassaSecretKey:   os.Getenv("YOOKASSA_SECRET_KEY"),
			MiniAppURL:          os.Getenv("MINI_APP_URL"),
			MiniAppName:         getEnv("MINI_APP_NAME", "Review Hub"),
			AuthMaxAge:          authMaxAge,
			RateLimitPerMin:     rateLimit,
			CORSOrigins:         parseCommaSeparatedList(os.Getenv("APP_CORS_ORIGINS")),
			OTLPEndpoint:        os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
			WorkerPoll:          workerPoll,
			WorkerBatch:         workerBatch,
			AdminToken:          os.Getenv("ADMIN_TOKEN"),
			ReportHideThreshold: reportHideThreshold,
			PointsReviewPublish: pointsReviewPublish,
			PointsReviewsPerDay: pointsReviewsPerDay,
			PointsLikeGiven:     pointsLikeGiven,
			PointsLikeReceived:  pointsLikeReceived,
			PointsFollower:      pointsFollower,
			SMTPHost:            os.Getenv("SMTP_HOST"),
			SMTPPort:            smtpPort,
			SMTPUser:            os.Getenv("SMTP_USER"),
			SMTPPassword:        os.Getenv("SMTP_PASSWORD"),
			SMTPFrom:            os.Getenv("SMTP_FROM"),
			MediaStorageDir:     getEnv("MEDIA_STORAGE_DIR", "storage"),
			MediaPublicPrefix:   getEnv("MEDIA_PUBLIC_PREFIX", "/storage"),
			MediaUploadsPerHour: mediaUploadsPerHour,
			ListsTemplateQuota:  listsTemplateQuota,
			ListsResultQuota:    listsResultQuota,
			ListsReportsPerHour: listsReportsPerHour,
		},
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	if c.Database.Password == "" {
		return fmt.Errorf("DB_PASSWORD is required")
	}
	if c.Database.Host == "" || c.Database.Port == "" || c.Database.DBName == "" {
		return fmt.Errorf("DB_HOST, DB_PORT and DB_NAME are required")
	}
	if c.Redis.Host == "" || c.Redis.Port == "" {
		return fmt.Errorf("REDIS_HOST and REDIS_PORT are required")
	}
	if c.App.TelegramBotToken == "" {
		return fmt.Errorf("TELEGRAM_BOT_TOKEN is required")
	}
	if !validBotUsername(c.App.TelegramBotUsername) {
		return fmt.Errorf("TELEGRAM_BOT_USERNAME is invalid")
	}
	if !validBotUsername(c.App.SupportUsername) {
		return fmt.Errorf("SUPPORT_USERNAME must be a Telegram username without @")
	}
	if len(c.App.JWTSecret) < 32 || c.App.JWTSecret == c.App.TelegramBotToken {
		return fmt.Errorf("JWT_SECRET must be at least 32 characters and differ from TELEGRAM_BOT_TOKEN")
	}
	if len(c.App.AdminToken) < 32 || c.App.AdminToken == c.App.JWTSecret || c.App.AdminToken == c.App.TelegramBotToken {
		return fmt.Errorf("ADMIN_TOKEN must be at least 32 characters and differ from JWT_SECRET and TELEGRAM_BOT_TOKEN")
	}
	if (c.App.YooKassaShopID == "") != (c.App.YooKassaSecretKey == "") {
		return fmt.Errorf("YOOKASSA_SHOP_ID and YOOKASSA_SECRET_KEY must be set together")
	}
	if c.App.YooKassaShopID != "" {
		u, err := url.Parse(strings.TrimSpace(c.App.MiniAppURL))
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("MINI_APP_URL must be an https URL when YOOKASSA_SHOP_ID is set")
		}
	}
	if c.App.RateLimitPerMin < 1 {
		return fmt.Errorf("RATE_LIMIT_PER_MIN must be >= 1")
	}
	if c.App.WorkerBatch < 1 {
		return fmt.Errorf("WORKER_BATCH_SIZE must be >= 1")
	}
	if c.App.ReportHideThreshold < 1 {
		return fmt.Errorf("REPORT_HIDE_THRESHOLD must be >= 1")
	}
	if c.App.SMTPHost != "" && (c.App.SMTPPort < 1 || c.App.SMTPPort > 65535 || c.App.SMTPFrom == "") {
		return fmt.Errorf("SMTP_PORT and SMTP_FROM are required when SMTP_HOST is set")
	}
	if c.App.MediaStorageDir == "" {
		return fmt.Errorf("MEDIA_STORAGE_DIR is required")
	}
	if !strings.HasPrefix(c.App.MediaPublicPrefix, "/") && !strings.HasPrefix(c.App.MediaPublicPrefix, "https://") {
		return fmt.Errorf("MEDIA_PUBLIC_PREFIX must be a path starting with / or an https:// URL")
	}
	if c.App.MediaUploadsPerHour < 1 {
		return fmt.Errorf("MEDIA_UPLOADS_PER_HOUR must be >= 1")
	}
	if c.App.ListsTemplateQuota < 1 || c.App.ListsResultQuota < 1 || c.App.ListsReportsPerHour < 1 {
		return fmt.Errorf("LISTS_TEMPLATE_QUOTA, LISTS_RESULT_QUOTA and LISTS_REPORTS_PER_HOUR must be >= 1")
	}
	switch c.App.Env {
	case "development", "staging", "production":
	default:
		return fmt.Errorf("APP_ENV must be one of: development, staging, production")
	}
	return nil
}

func validBotUsername(name string) bool {
	if len(name) < 5 || len(name) > 32 {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case i > 0 && ((r >= '0' && r <= '9') || r == '_'):
		default:
			return false
		}
	}
	return true
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func atoiDefault(key string, fallback int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", key)
	}
	return n, nil
}

func durationDefault(key string, fallback time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

func parseCommaSeparatedList(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
