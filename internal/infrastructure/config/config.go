package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	ServerPort          string `mapstructure:"SERVER_ADDR"`
	DatabaseURL         string `mapstructure:"DATABASE_URL"`
	IdentityDatabaseURL string `mapstructure:"IDENTITY_DATABASE_URL"`
	DataEnvironment     string `mapstructure:"DATA_ENVIRONMENT"`
	JWTSecret           string `mapstructure:"JWT_SECRET"`
	Env                 string `mapstructure:"ENV"`
	LogLevel            string `mapstructure:"LOG_LEVEL"`

	// SMTP — e-mail alerts (optional; leave blank to disable)
	SMTPHost     string `mapstructure:"SMTP_HOST"`
	SMTPPort     string `mapstructure:"SMTP_PORT"`
	SMTPUser     string `mapstructure:"SMTP_USER"`
	SMTPPassword string `mapstructure:"SMTP_PASSWORD"`
	SMTPFrom     string `mapstructure:"SMTP_FROM"`

	// HTTP hardening (server-side cross-cutting concerns)
	CORSAllowedOrigins string `mapstructure:"CORS_ALLOWED_ORIGINS"`  // comma-separated; empty in development reflects any origin
	RateLimitRPS       int    `mapstructure:"RATE_LIMIT_RPS"`        // sustained requests/sec per IP (<=0 disables)
	RateLimitBurst     int    `mapstructure:"RATE_LIMIT_BURST"`      // burst capacity per IP
	AuthRateLimitRPM   int    `mapstructure:"AUTH_RATE_LIMIT_RPM"`   // login/register attempts per minute per IP
	AuthRateLimitBurst int    `mapstructure:"AUTH_RATE_LIMIT_BURST"` // burst capacity for auth endpoints
	TrustedProxyCIDRs  string `mapstructure:"TRUSTED_PROXY_CIDRS"`   // comma-separated proxy networks allowed to supply client IP headers
	MaxBodyBytes       int64  `mapstructure:"MAX_BODY_BYTES"`        // request body cap in bytes (0 disables)
	MetricsEnabled     bool   `mapstructure:"METRICS_ENABLED"`       // expose /metrics
	MetricsToken       string `mapstructure:"METRICS_TOKEN"`         // optional bearer token guarding /metrics
	ShutdownTimeoutSec int    `mapstructure:"SHUTDOWN_TIMEOUT_SEC"`  // graceful drain budget in seconds
	OTELServiceName    string `mapstructure:"OTEL_SERVICE_NAME"`
	OTELNamespace      string `mapstructure:"OTEL_SERVICE_NAMESPACE"`
	SystemUpdateDir    string `mapstructure:"SYSTEM_UPDATE_DIR"`
	// SimulationDir: a fila do pedido de cópia para o treino (modo simulação),
	// uma por empresa e gravável pela API. Vazio desliga o recurso.
	SimulationDir string `mapstructure:"SIMULATION_DIR"`
	// ArquivosDir: onde ficam os arquivos enviados (desenhos, modelos 3D,
	// instruções). Vazio desliga o envio de arquivos.
	ArquivosDir string `mapstructure:"ARQUIVOS_DIR"`
	// Integrações externas (docs/dev/integracoes-provedores.md). Vazio = desligada.
	InterClientID        string `mapstructure:"INTER_CLIENT_ID"`
	InterClientSecret    string `mapstructure:"INTER_CLIENT_SECRET"`
	InterCertFile        string `mapstructure:"INTER_CERT_FILE"`
	InterKeyFile         string `mapstructure:"INTER_KEY_FILE"`
	InterContaCorrente   string `mapstructure:"INTER_CONTA_CORRENTE"`
	InterSandbox         bool   `mapstructure:"INTER_SANDBOX"`
	InterContaBancariaID int64  `mapstructure:"INTER_CONTA_BANCARIA_ID"`
	InterWebhookToken    string `mapstructure:"INTER_WEBHOOK_TOKEN"`
	InterEmpresaID       int64  `mapstructure:"INTER_EMPRESA_ID"`
	WhatsAppToken        string `mapstructure:"WHATSAPP_TOKEN"`
	WhatsAppPhoneID      string `mapstructure:"WHATSAPP_PHONE_NUMBER_ID"`
	WhatsAppTemplate     string `mapstructure:"WHATSAPP_TEMPLATE"`
	WhatsAppTemplateLang string `mapstructure:"WHATSAPP_TEMPLATE_LANG"`
	FreteRapidoToken     string `mapstructure:"FRETERAPIDO_TOKEN"`
	FreteRapidoPlatform  string `mapstructure:"FRETERAPIDO_PLATFORM_CODE"`
	// PortalBaseURL: endereço do portal do cliente (o link sai como <base>/#/portal/<token>).
	PortalBaseURL string `mapstructure:"PORTAL_BASE_URL"`
	// PortalEmpresa: id desta empresa no catálogo tenants.json (ex.: "usimac").
	// Vai no link para a página do portal saber qual API chamar.
	PortalEmpresa     string `mapstructure:"PORTAL_EMPRESA"`
	BackendReleaseURL string `mapstructure:"BACKEND_RELEASE_URL"`

	// Pool de conexões com o banco. Existe porque o padrão do pgxpool é
	// max(4, NumCPU): numa VPS de 3 vCPU isso dá QUATRO conexões para a empresa
	// inteira, enquanto o PostgreSQL oferece 100. Contagem de CPU é má medida aqui
	// — o trabalho de um ERP é de espera de I/O, não de processador, e um relatório
	// longo segurando uma das quatro conexões enfileira as telas de todo mundo.
	//
	// Com mais de uma empresa no mesmo PostgreSQL, o teto de cada API precisa ser
	// explícito para caber no max_connections compartilhado.
	DBMaxConns        int `mapstructure:"DB_MAX_CONNS"`             // teto de conexões desta API
	DBMinConns        int `mapstructure:"DB_MIN_CONNS"`             // conexões mantidas quentes
	DBMaxConnLifetime int `mapstructure:"DB_MAX_CONN_LIFETIME_MIN"` // recicla conexão velha
	DBMaxConnIdleTime int `mapstructure:"DB_MAX_CONN_IDLE_MIN"`     // devolve memória de conexão ociosa
}

// IsDevelopment reports whether the process is NOT running in production. Used
// to relax defaults (e.g. permissive CORS) outside production.
func (c *Config) IsDevelopment() bool {
	return c.Env != "production" && c.Env != "prod"
}

func Load() (*Config, error) {
	viper.SetConfigFile(".env")
	viper.SetConfigType("env")
	viper.AutomaticEnv()
	for _, key := range []string{
		"SERVER_ADDR", "DATABASE_URL", "IDENTITY_DATABASE_URL", "DATA_ENVIRONMENT", "JWT_SECRET", "ENV", "LOG_LEVEL",
		"SMTP_HOST", "SMTP_PORT", "SMTP_USER", "SMTP_PASSWORD", "SMTP_FROM",
		"CORS_ALLOWED_ORIGINS", "RATE_LIMIT_RPS", "RATE_LIMIT_BURST",
		"AUTH_RATE_LIMIT_RPM", "AUTH_RATE_LIMIT_BURST", "MAX_BODY_BYTES",
		"TRUSTED_PROXY_CIDRS",
		"METRICS_ENABLED", "METRICS_TOKEN", "SHUTDOWN_TIMEOUT_SEC",
		"OTEL_SERVICE_NAME", "OTEL_SERVICE_NAMESPACE",
		"SYSTEM_UPDATE_DIR", "BACKEND_RELEASE_URL", "SIMULATION_DIR", "ARQUIVOS_DIR",
		"INTER_CLIENT_ID", "INTER_CLIENT_SECRET", "INTER_CERT_FILE", "INTER_KEY_FILE", "INTER_CONTA_CORRENTE", "INTER_SANDBOX",
		"INTER_CONTA_BANCARIA_ID", "INTER_WEBHOOK_TOKEN", "INTER_EMPRESA_ID",
		"WHATSAPP_TOKEN", "WHATSAPP_PHONE_NUMBER_ID", "WHATSAPP_TEMPLATE", "WHATSAPP_TEMPLATE_LANG",
		"FRETERAPIDO_TOKEN", "FRETERAPIDO_PLATFORM_CODE", "PORTAL_BASE_URL", "PORTAL_EMPRESA",
		"DB_MAX_CONNS", "DB_MIN_CONNS", "DB_MAX_CONN_LIFETIME_MIN", "DB_MAX_CONN_IDLE_MIN",
	} {
		if err := viper.BindEnv(key); err != nil {
			return nil, fmt.Errorf("bind environment variable %s: %w", key, err)
		}
	}

	// Defaults (fallback)
	viper.SetDefault("SERVER_ADDR", "5070")
	viper.SetDefault(
		"DATABASE_URL",
		"postgres://panossoerp:panossoerp_10203040@localhost:5432/panossoerpdatabase?sslmode=disable",
	)
	viper.SetDefault("ENV", "development")
	viper.SetDefault("DATA_ENVIRONMENT", "production")
	viper.SetDefault("LOG_LEVEL", "info")
	viper.SetDefault("SMTP_HOST", "")
	viper.SetDefault("SMTP_PORT", "587")
	viper.SetDefault("SMTP_USER", "")
	viper.SetDefault("SMTP_PASSWORD", "")
	viper.SetDefault("SMTP_FROM", "")
	viper.SetDefault("CORS_ALLOWED_ORIGINS", "")
	viper.SetDefault("RATE_LIMIT_RPS", 50)
	viper.SetDefault("RATE_LIMIT_BURST", 100)
	viper.SetDefault("AUTH_RATE_LIMIT_RPM", 20)
	viper.SetDefault("AUTH_RATE_LIMIT_BURST", 10)
	viper.SetDefault("TRUSTED_PROXY_CIDRS", "")
	viper.SetDefault("MAX_BODY_BYTES", 10485760) // 10 MiB (large enough for NF-e XML import)
	viper.SetDefault("METRICS_ENABLED", true)
	viper.SetDefault("METRICS_TOKEN", "")
	viper.SetDefault("SHUTDOWN_TIMEOUT_SEC", 15)
	viper.SetDefault("OTEL_SERVICE_NAME", "venturerp-api")
	viper.SetDefault("OTEL_SERVICE_NAMESPACE", "venturerp")
	viper.SetDefault("SYSTEM_UPDATE_DIR", "/tmp/venturerp-update")
	viper.SetDefault("INTER_EMPRESA_ID", 1)
	viper.SetDefault("WHATSAPP_TEMPLATE_LANG", "pt_BR")
	viper.SetDefault("BACKEND_RELEASE_URL", "https://api.github.com/repos/FelipePn10/venturerp/releases/latest")
	// 20 cabe com folga em duas empresas mais o treinamento sobre max_connections=100,
	// e é cinco vezes o que o padrão do pgxpool daria na VPS atual.
	viper.SetDefault("DB_MAX_CONNS", 20)
	// Duas conexões quentes: a primeira tela após um período ocioso não paga o
	// custo de abrir conexão e autenticar.
	viper.SetDefault("DB_MIN_CONNS", 2)
	viper.SetDefault("DB_MAX_CONN_LIFETIME_MIN", 60)
	// Menor que os 30 min do pgxpool: numa máquina pequena, devolver memória de
	// conexão ociosa mais cedo importa mais que economizar reconexões.
	viper.SetDefault("DB_MAX_CONN_IDLE_MIN", 15)
	if err := viper.ReadInConfig(); err != nil {
		var configNotFound viper.ConfigFileNotFoundError
		if !errors.As(err, &configNotFound) && !os.IsNotExist(err) {
			return nil, fmt.Errorf("error: %w", err)
		}
	}
	var cfg Config
	if err := viper.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("erro parse config: %w", err)
	}
	// Um teto inválido derrubaria a API na abertura do pool, com erro do driver em
	// vez de mensagem que diga qual variável está errada.
	if cfg.DBMaxConns < 1 {
		return nil, fmt.Errorf("DB_MAX_CONNS deve ser no mínimo 1, recebi %d", cfg.DBMaxConns)
	}
	if cfg.DBMinConns < 0 {
		return nil, fmt.Errorf("DB_MIN_CONNS não pode ser negativo, recebi %d", cfg.DBMinConns)
	}
	if cfg.DBMinConns > cfg.DBMaxConns {
		return nil, fmt.Errorf("DB_MIN_CONNS (%d) não pode passar de DB_MAX_CONNS (%d)", cfg.DBMinConns, cfg.DBMaxConns)
	}
	if cfg.DBMaxConnLifetime < 1 {
		return nil, fmt.Errorf("DB_MAX_CONN_LIFETIME_MIN deve ser no mínimo 1, recebi %d", cfg.DBMaxConnLifetime)
	}
	if cfg.DBMaxConnIdleTime < 1 {
		return nil, fmt.Errorf("DB_MAX_CONN_IDLE_MIN deve ser no mínimo 1, recebi %d", cfg.DBMaxConnIdleTime)
	}

	cfg.DataEnvironment = strings.ToLower(strings.TrimSpace(cfg.DataEnvironment))
	if cfg.DataEnvironment != "production" && cfg.DataEnvironment != "training" {
		return nil, errors.New("DATA_ENVIRONMENT must be production or training")
	}
	if cfg.DataEnvironment == "training" {
		if strings.TrimSpace(cfg.IdentityDatabaseURL) == "" {
			return nil, errors.New("IDENTITY_DATABASE_URL is required in training")
		}
		same, err := samePostgresDatabase(cfg.DatabaseURL, cfg.IdentityDatabaseURL)
		if err != nil {
			return nil, err
		}
		if same {
			return nil, errors.New("training DATABASE_URL must differ from IDENTITY_DATABASE_URL")
		}
	}
	if !cfg.IsDevelopment() && len(strings.TrimSpace(cfg.JWTSecret)) < 32 {
		return nil, errors.New("JWT_SECRET must contain at least 32 characters in production")
	}
	if _, err := cfg.TrustedProxyPrefixes(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) IsTraining() bool { return c.DataEnvironment == "training" }

func samePostgresDatabase(first, second string) (bool, error) {
	parse := func(raw, name string) (host, port, database string, err error) {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" || strings.TrimPrefix(u.Path, "/") == "" {
			return "", "", "", fmt.Errorf("%s must be a PostgreSQL URL with host and database", name)
		}
		port = u.Port()
		if port == "" {
			port = "5432"
		}
		return strings.ToLower(u.Hostname()), port, strings.TrimPrefix(u.Path, "/"), nil
	}
	firstHost, firstPort, firstDatabase, err := parse(first, "DATABASE_URL")
	if err != nil {
		return false, err
	}
	secondHost, secondPort, secondDatabase, err := parse(second, "IDENTITY_DATABASE_URL")
	if err != nil {
		return false, err
	}
	return firstHost == secondHost && firstPort == secondPort && firstDatabase == secondDatabase, nil
}

func (c *Config) TrustedProxyPrefixes() ([]netip.Prefix, error) {
	parts := strings.Split(c.TrustedProxyCIDRs, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS entry %q: %w", part, err)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}
