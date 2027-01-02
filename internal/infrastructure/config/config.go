package config

import (
	"codebase-app/pkg/config"
	"fmt"
	"strings"
	"sync"

	"github.com/rs/zerolog/log"
)

var (
	Envs *Config // Envs is global vars Config.
	once sync.Once
)

type Config struct {
	App struct {
		Name                    string `env:"APP_NAME"`
		Version                 string `env:"APP_VERSION"`
		Environtment            string `env:"APP_ENV" env-default:"production"`
		BaseURL                 string `env:"APP_BASE_URL" env-default:"http://localhost:3000"`
		Port                    string `env:"APP_PORT" env-default:"3000"`
		WSPort                  string `env:"WS_PORT"`
		LogLevel                string `env:"APP_LOG_LEVEL" env-default:"debug"`
		LogFile                 string `env:"APP_LOG_FILE" env-default:"./logs/app.log"`
		LogFileWs               string `env:"APP_LOG_FILE_WS" env-default:"./logs/ws.log"`
		LogFileAccess           string `env:"APP_LOG_FILE_ACCESS" env-default:"./logs/access.log"`
		LocalStoragePublicPath  string `env:"LOCAL_STORAGE_PUBLIC_PATH" env-default:"./storage/public"`
		LocalStoragePrivatePath string `env:"LOCAL_STORAGE_PRIVATE_PATH" env-default:"./storage/private"`
	}
	DB struct {
		ConnectionTimeout int `env:"DB_CONN_TIMEOUT" env-default:"30" env-description:"database timeout in seconds"`
		MaxOpenCons       int `env:"DB_MAX_OPEN_CONS" env-default:"20" env-description:"database max open conn in seconds"`
		MaxIdleCons       int `env:"DB_MAX_IdLE_CONS" env-default:"20" env-description:"database max idle conn in seconds"`
		ConnMaxLifetime   int `env:"DB_CONN_MAX_LIFETIME" env-default:"0" env-description:"database conn max lifetime in seconds"`
	}
	Guard struct {
		JwtPrivateKey   string `env:"JWT_PRIVATE_KEY"`
		JwtPrivateKeyWs string `env:"JWT_PRIVATE_KEY_WS"`
		JwtWsExp        int    `env:"JWT_WS_EXP" env-default:"10"`     // 1 hour in  seconds
		SharedLinkExp   int    `env:"SHARED_LINK_EXP" env-default:"5"` // in minutes

	}
	FrontendURL struct {
		ClientBaseURL     string `env:"FRONTEND_CLIENT_BASE_URL" env-default:"http://localhost:5000"`
		AdminBaseURL      string `env:"FRONTEND_ADMIN_BASE_URL" env-default:"http://localhost:6000"`
		EmailVerification string `env:"FRONTEND_EMAIL_VERIFICATION_URL" env-default:"/auth/email-verification"`
		PasswordReset     string `env:"FRONTEND_PASSWORD_RESET_URL" env-default:"/auth/reset-password"`
	}
	Postgres struct {
		Env      string `env:"POSTGRES_ENV" env-default:"production"`
		Host     string `env:"POSTGRES_HOST" env-default:"localhost"`
		Port     string `env:"POSTGRES_PORT" env-default:"5432"`
		Username string `env:"POSTGRES_USER" env-default:"postgres"`
		Password string `env:"POSTGRES_PASSWORD" env-default:"postgres"`
		Database string `env:"POSTGRES_DB" env-default:"venatronics"`
		SslMode  string `env:"POSTGRES_SSL_MODE" env-default:"disable"`
	}
	Mail struct {
		Host     string `env:"MAIL_SMTP_HOST" env-default:"smtp.gmail.com"`
		Port     int    `env:"MAIL_SMTP_PORT" env-default:"587"`
		Username string `env:"MAIL_SMTP_USERNAME"`
		Password string `env:"MAIL_SMTP_PASSWORD"`
	}
	AdminEmail struct {
		Address string `env:"ADMIN_EMAIL_ADDRESS" env-default:"irham.sahbana@venatronics.com"`
	}
	EmailVerificationQueueNats struct {
		NatsURL string `env:"NATS_URL" env-default:"nats://localhost:4222"`
	}
	Storage struct {
		Key      string `env:"STORAGE_KEY"`
		Secret   string `env:"STORAGE_SECRET"`
		Endpoint string `env:"STORAGE_ENDPOINT"`
		Region   string `env:"STORAGE_REGION"`
		Bucket   string `env:"STORAGE_BUCKET"`
	}
	Oauth struct {
		Google struct {
			ClientId     string `env:"GOOGLE_CLIENT_ID"`
			ClientSecret string `env:"GOOGLE_CLIENT_SECRET"`
			RedirectURL  string `env:"GOOGLE_REDIRECT_URL"`
		}
	}
	Dropbox struct {
		AccessToken  string `env:"DROPBOX_ACCESS_TOKEN"`
		RefreshToken string `env:"DROPBOX_REFRESH_TOKEN"`
		AppKey       string `env:"DROPBOX_APP_KEY"`
		AppSecret    string `env:"DROPBOX_APP_SECRET"`
		RedirectURL  string `env:"DROPBOX_REDIRECT_URL" env-default:"http://localhost:8080/auth/dropbox/callback"`
	}
	VenamonGolog struct {
		Token    string `env:"VENAMON_GOLOG_TOKEN" env-default:"6418397550:AAEUTeuJUwBcR1j0fUNRGwzztfSyuuzmLKI"`
		ChatId   int64  `env:"VENAMON_GOLOG_CHAT_ID" env-default:"-1002247847967"`
		ThreadId int    `env:"VENAMON_GOLOG_THREAD_ID" env-default:"274"`
	}
	Instrumentation struct {
		OtlpEndpoint         string `env:"INSTRUMENTATION_OTLP_ENDPOINT"`
		OtlpHeaders          string `env:"INSTRUMENTATION_OTLP_HEADERS"`
		OtlpInsecure         bool   `env:"INSTRUMENTATION_OTLP_INSECURE" env-default:"true"`
		MetricsBasicAuthUser string `env:"INSTRUMENTATION_METRICS_BASIC_AUTH_USER"`
		MetricsBasicAuthPass string `env:"INSTRUMENTATION_METRICS_BASIC_AUTH_PASS"`
		Debug                bool   `env:"INSTRUMENTATION_DEBUG" env-default:"false"`
		Enabled              bool   `env:"INSTRUMENTATION_ENABLED" env-default:"true"`
	}
}

// PostgresDSN quotes each lib/pq keyword value so credentials can contain whitespace and quotes.
func (c *Config) PostgresDSN() string {
	escaper := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	pg := c.Postgres
	return fmt.Sprintf("user='%s' password='%s' host='%s' port='%s' dbname='%s' sslmode='%s' TimeZone=UTC",
		escaper.Replace(pg.Username), escaper.Replace(pg.Password), escaper.Replace(pg.Host),
		escaper.Replace(pg.Port), escaper.Replace(pg.Database), escaper.Replace(pg.SslMode))
}

// Option is Configure type return func.
type Option = func(c *Configure) error

// Configure is the data struct.
type Configure struct {
	path     string
	filename string
}

// Configuration create instance.
func Configuration(opts ...Option) *Configure {
	c := &Configure{}

	for _, opt := range opts {
		err := opt(c)
		if err != nil {
			panic(err)
		}
	}
	return c
}

// Initialize will create instance of Configure.
func (c *Configure) Initialize() {
	once.Do(func() {
		Envs = &Config{}
		if err := config.Load(config.Opts{
			Config:    Envs,
			Paths:     []string{c.path},
			Filenames: []string{c.filename},
		}); err != nil {
			log.Fatal().Err(err).Msg("get config error")
		}
	})
}

// WithPath will assign to field path Configure.
func WithPath(path string) Option {
	return func(c *Configure) error {
		c.path = path
		return nil
	}
}

// WithFilename will assign to field name Configure.
func WithFilename(name string) Option {
	return func(c *Configure) error {
		c.filename = name
		return nil
	}
}
