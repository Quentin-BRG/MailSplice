package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/paths"
	"github.com/Quentin-BRG/MailSplice/internal/secrets"
	"gopkg.in/yaml.v3"
)

var (
	ErrNoAccountSelected = errors.New("no account selected")
	ErrAccountNotFound   = errors.New("account not found")
)

type Config struct {
	CurrentAccount string          `yaml:"current_account"`
	Accounts       []AccountConfig `yaml:"accounts,omitempty"`
	resolveSecrets bool
}

type AccountConfig struct {
	Name                 string   `yaml:"name"`
	Provider             string   `yaml:"provider,omitempty"`
	Driver               string   `yaml:"driver"`
	Email                string   `yaml:"email,omitempty"`
	AuthMethod           string   `yaml:"auth_method,omitempty"`
	OAuthClientID        string   `yaml:"oauth_client_id,omitempty"`
	OAuthClientSecretRef string   `yaml:"oauth_client_secret_ref,omitempty"`
	OAuthRefreshTokenRef string   `yaml:"oauth_refresh_token_ref,omitempty"`
	OAuthAuthURL         string   `yaml:"oauth_auth_url,omitempty"`
	OAuthTokenURL        string   `yaml:"oauth_token_url,omitempty"`
	OAuthScopes          []string `yaml:"oauth_scopes,omitempty"`
	OAuthClientSecret    string   `yaml:"-"`
	OAuthRefreshToken    string   `yaml:"-"`
	Path                 string   `yaml:"path,omitempty"`
	Host                 string   `yaml:"host,omitempty"`
	Port                 int      `yaml:"port,omitempty"`
	Username             string   `yaml:"username,omitempty"`
	Password             string   `yaml:"password,omitempty"`
	SecretRef            string   `yaml:"secret_ref,omitempty"`
	TLS                  bool     `yaml:"tls,omitempty"`
	Mailbox              string   `yaml:"mailbox,omitempty"`
	ArchiveMailbox       string   `yaml:"archive_mailbox,omitempty"`
	TrashMailbox         string   `yaml:"trash_mailbox,omitempty"`
	SentMailbox          string   `yaml:"sent_mailbox,omitempty"`
	DraftsMailbox        string   `yaml:"drafts_mailbox,omitempty"`
	SMTPHost             string   `yaml:"smtp_host,omitempty"`
	SMTPPort             int      `yaml:"smtp_port,omitempty"`
	SMTPUsername         string   `yaml:"smtp_username,omitempty"`
	SMTPPassword         string   `yaml:"smtp_password,omitempty"`
	SMTPSecretRef        string   `yaml:"smtp_secret_ref,omitempty"`
	SMTPTLS              bool     `yaml:"smtp_tls,omitempty"`
}

func DefaultPath() string {
	return paths.ConfigFile()
}

func Marshal(cfg Config) ([]byte, error) {
	return yaml.Marshal(cfg)
}

func UnmarshalRaw(data []byte) (Config, error) {
	var cfg Config
	err := yaml.Unmarshal(data, &cfg)
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func Unmarshal(data []byte) (Config, error) {
	cfg, err := UnmarshalRaw(data)
	if err != nil {
		return Config{}, err
	}
	cfg.resolveSecrets = true
	return cfg, nil
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}

	cfg, err := Unmarshal(data)
	if err != nil {
		return Config{}, err
	}

	baseDir := filepath.Dir(path)
	resolveConfigPaths(baseDir, &cfg)

	return cfg, nil
}

func LoadRaw(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}

	cfg, err := UnmarshalRaw(data)
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) ResolveAccount(name string) (AccountConfig, error) {
	target := name
	if target == "" {
		target = c.CurrentAccount
	}

	for _, account := range c.Accounts {
		if account.Name == target {
			if c.resolveSecrets {
				return resolveAccountSecrets(account)
			}
			return account, nil
		}
	}

	if target == "" {
		return AccountConfig{}, ErrNoAccountSelected
	}

	return AccountConfig{}, fmt.Errorf("%w: %s", ErrAccountNotFound, target)
}

func resolveAccountSecrets(account AccountConfig) (AccountConfig, error) {
	var err error
	if strings.TrimSpace(account.SecretRef) != "" {
		account.Password, err = secrets.Resolve(account.SecretRef)
		if err != nil {
			return AccountConfig{}, fmt.Errorf("resolve account %q inbound secret: %w", account.Name, err)
		}
	} else {
		account.Password = expandSecretEnv(account.Password)
	}
	if strings.TrimSpace(account.SMTPSecretRef) != "" {
		account.SMTPPassword, err = secrets.Resolve(account.SMTPSecretRef)
		if err != nil {
			return AccountConfig{}, fmt.Errorf("resolve account %q outbound secret: %w", account.Name, err)
		}
	} else {
		account.SMTPPassword = expandSecretEnv(account.SMTPPassword)
	}
	if strings.TrimSpace(account.OAuthClientSecretRef) != "" {
		account.OAuthClientSecret, err = secrets.Resolve(account.OAuthClientSecretRef)
		if err != nil {
			return AccountConfig{}, fmt.Errorf("resolve account %q OAuth client secret: %w", account.Name, err)
		}
	}
	if strings.TrimSpace(account.OAuthRefreshTokenRef) != "" {
		account.OAuthRefreshToken, err = secrets.Resolve(account.OAuthRefreshTokenRef)
		if err != nil {
			return AccountConfig{}, fmt.Errorf("resolve account %q OAuth refresh token: %w", account.Name, err)
		}
	}
	return account, nil
}

func expandSecretEnv(value string) string {
	if value == "" {
		return ""
	}
	return os.ExpandEnv(value)
}

func resolveConfigPath(baseDir, value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || filepath.IsAbs(trimmed) {
		return trimmed
	}
	return filepath.Clean(filepath.Join(baseDir, trimmed))
}

func resolveConfigPaths(baseDir string, cfg *Config) {
	for i := range cfg.Accounts {
		cfg.Accounts[i].Path = resolveConfigPath(baseDir, cfg.Accounts[i].Path)
	}
}
