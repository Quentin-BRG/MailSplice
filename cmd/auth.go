package cmd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/internal/secrets"
	"github.com/spf13/cobra"
	"golang.org/x/oauth2"
)

const gmailMailScope = "https://mail.google.com/"

type googleClientFile struct {
	Installed struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		AuthURI      string `json:"auth_uri"`
		TokenURI     string `json:"token_uri"`
	} `json:"installed"`
}

type oauthCallback struct{ code, state, oauthError string }

func newAuthCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "auth", Short: "Connect OAuth mail accounts", RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	cmd.AddCommand(newAuthGoogleCmd())
	return cmd
}

func newAuthGoogleCmd() *cobra.Command {
	var configPath, accountName, clientJSON string
	var noOpen bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use: "google", Short: "Authorize Gmail IMAP and SMTP with OAuth 2.0", Args: cobra.NoArgs,
		Long: "Authorize Gmail with a Desktop OAuth client. MailSplice binds an OS-selected loopback port only for the callback, then closes it immediately.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if configPath == "" {
				configPath = config.DefaultPath()
			}
			cfg, err := config.LoadRaw(configPath)
			if err != nil {
				return err
			}
			index := -1
			if accountName == "" {
				accountName = cfg.CurrentAccount
			}
			for i := range cfg.Accounts {
				if cfg.Accounts[i].Name == accountName {
					index = i
					break
				}
			}
			if index < 0 {
				return fmt.Errorf("account not found: %s", accountName)
			}
			account := cfg.Accounts[index]
			clientID, clientSecret, authURL, tokenURL, err := loadGoogleClient(account, clientJSON)
			if err != nil {
				return err
			}
			if err := requireHTTPS("authorization", authURL); err != nil {
				return err
			}
			if err := requireHTTPS("token", tokenURL); err != nil {
				return err
			}

			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				return fmt.Errorf("open OAuth callback: %w", err)
			}
			defer listener.Close()
			redirectURL := "http://" + listener.Addr().String() + "/callback"
			oauthCfg := oauth2.Config{ClientID: clientID, ClientSecret: clientSecret, Endpoint: oauth2.Endpoint{AuthURL: authURL, TokenURL: tokenURL}, RedirectURL: redirectURL, Scopes: []string{gmailMailScope}}
			state, err := randomToken(24)
			if err != nil {
				return err
			}
			verifier := oauth2.GenerateVerifier()
			authorizeURL := oauthCfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "consent"))

			callbackCh := make(chan oauthCallback, 1)
			mux := http.NewServeMux()
			mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
				result := oauthCallback{code: r.URL.Query().Get("code"), state: r.URL.Query().Get("state"), oauthError: r.URL.Query().Get("error")}
				select {
				case callbackCh <- result:
				default:
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = io.WriteString(w, "<!doctype html><title>MailSplice</title><h1>Authorization received</h1><p>You can close this tab and return to MailSplice.</p>")
			})
			server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 16 * 1024}
			serveErr := make(chan error, 1)
			go func() { serveErr <- server.Serve(listener) }()

			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Open this Google authorization URL:\n%s\n", authorizeURL)
			if !noOpen {
				if err := openBrowser(authorizeURL); err != nil {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Could not open a browser automatically: %v\n", err)
				}
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			var callback oauthCallback
			select {
			case callback = <-callbackCh:
			case err := <-serveErr:
				if err != nil && !errors.Is(err, http.ErrServerClosed) {
					return fmt.Errorf("OAuth callback server: %w", err)
				}
				return errors.New("OAuth callback server stopped before authorization")
			case <-ctx.Done():
				return fmt.Errorf("OAuth authorization timed out: %w", ctx.Err())
			}
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = server.Shutdown(shutdownCtx)
			shutdownCancel()
			if callback.oauthError != "" {
				return fmt.Errorf("Google authorization failed: %s", callback.oauthError)
			}
			if callback.state != state {
				return errors.New("OAuth state mismatch")
			}
			if callback.code == "" {
				return errors.New("Google returned no authorization code")
			}
			token, err := oauthCfg.Exchange(ctx, callback.code, oauth2.VerifierOption(verifier))
			if err != nil {
				return fmt.Errorf("exchange OAuth code: %w", err)
			}
			if strings.TrimSpace(token.RefreshToken) == "" {
				return errors.New("Google returned no refresh token; revoke the previous grant and try again")
			}

			clientSecretRef, err := secrets.AccountRef(account.Name, "oauth-client-secret")
			if err != nil {
				return err
			}
			refreshRef, err := secrets.AccountRef(account.Name, "oauth-refresh-token")
			if err != nil {
				return err
			}
			if clientSecret != "" {
				if err := secrets.Set(clientSecretRef, clientSecret); err != nil {
					return err
				}
			}
			if err := secrets.Set(refreshRef, token.RefreshToken); err != nil {
				return err
			}
			account.AuthMethod = "oauth2"
			account.OAuthClientID = clientID
			if clientSecret != "" {
				account.OAuthClientSecretRef = clientSecretRef
			} else {
				account.OAuthClientSecretRef = ""
			}
			account.OAuthRefreshTokenRef = refreshRef
			account.OAuthAuthURL = authURL
			account.OAuthTokenURL = tokenURL
			account.OAuthScopes = []string{gmailMailScope}
			cfg.Accounts[index] = account
			data, err := config.Marshal(cfg)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(configPath, data, 0o600); err != nil {
				return err
			}
			_ = os.Chmod(configPath, 0o600)
			return writeJSON(cmd.OutOrStdout(), map[string]any{"ok": true, "account": account.Name, "auth_method": "oauth2", "scope": gmailMailScope, "callback": "closed", "config_path": configPath})
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&accountName, "account", "", "account name; defaults to current_account")
	cmd.Flags().StringVar(&clientJSON, "client-json", "", "Google Desktop OAuth client JSON file")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "print the URL without opening a browser")
	cmd.Flags().DurationVar(&timeout, "timeout", 5*time.Minute, "authorization timeout")
	return cmd
}

func loadGoogleClient(account config.AccountConfig, path string) (clientID, clientSecret, authURL, tokenURL string, err error) {
	if strings.TrimSpace(path) == "" {
		if strings.TrimSpace(account.OAuthClientID) == "" {
			return "", "", "", "", errors.New("--client-json is required for the first Google OAuth connection")
		}
		clientID = account.OAuthClientID
		authURL = firstNonEmpty(account.OAuthAuthURL, "https://accounts.google.com/o/oauth2/v2/auth")
		tokenURL = firstNonEmpty(account.OAuthTokenURL, "https://oauth2.googleapis.com/token")
		if account.OAuthClientSecretRef != "" {
			clientSecret, err = secrets.Get(account.OAuthClientSecretRef)
		}
		return
	}
	file, err := os.Open(path)
	if err != nil {
		return "", "", "", "", err
	}
	defer file.Close()
	var parsed googleClientFile
	decoder := json.NewDecoder(io.LimitReader(file, 1024*1024))
	if err := decoder.Decode(&parsed); err != nil {
		return "", "", "", "", fmt.Errorf("decode client JSON: %w", err)
	}
	clientID = strings.TrimSpace(parsed.Installed.ClientID)
	clientSecret = strings.TrimSpace(parsed.Installed.ClientSecret)
	authURL = firstNonEmpty(parsed.Installed.AuthURI, "https://accounts.google.com/o/oauth2/v2/auth")
	tokenURL = firstNonEmpty(parsed.Installed.TokenURI, "https://oauth2.googleapis.com/token")
	if clientID == "" {
		return "", "", "", "", errors.New("client JSON contains no installed.client_id")
	}
	return
}

func requireHTTPS(label, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("%s URL must be HTTPS", label)
	}
	return nil
}

func randomToken(size int) (string, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

func openBrowser(rawURL string) error {
	var command string
	var args []string
	switch runtime.GOOS {
	case "windows":
		command, args = "rundll32.exe", []string{"url.dll,FileProtocolHandler", rawURL}
	case "darwin":
		command, args = "open", []string{rawURL}
	default:
		command, args = "xdg-open", []string{rawURL}
	}
	return exec.Command(command, args...).Start()
}
