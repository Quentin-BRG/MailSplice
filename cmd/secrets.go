package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/internal/secrets"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var secretKinds = map[string]bool{
	"imap-password": true, "smtp-password": true, "oauth-client-secret": true,
	"oauth-refresh-token": true, "oauth-access-token": true,
}

type secretResult struct {
	OK      bool   `json:"ok"`
	Account string `json:"account"`
	Kind    string `json:"kind"`
	Ref     string `json:"ref"`
	Present bool   `json:"present,omitempty"`
}

func newSecretsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "secrets", Short: "Manage credentials in the system keyring", RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	cmd.AddCommand(newSecretsSetCmd(), newSecretsDeleteCmd(), newSecretsStatusCmd())
	return cmd
}

func newSecretsSetCmd() *cobra.Command {
	var account, kind string
	var fromStdin bool
	cmd := &cobra.Command{
		Use: "set", Short: "Store one account credential in the system keyring", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ref, err := secretRef(account, kind)
			if err != nil {
				return err
			}
			value, err := readSecret(cmd, fromStdin, fmt.Sprintf("Secret for %s/%s: ", account, kind))
			if err != nil {
				return err
			}
			if err := secrets.Set(ref, value); err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), secretResult{OK: true, Account: account, Kind: kind, Ref: ref, Present: true})
		},
	}
	cmd.Flags().StringVar(&account, "account", "", "account name")
	cmd.Flags().StringVar(&kind, "kind", "", "secret kind")
	cmd.Flags().BoolVar(&fromStdin, "stdin", false, "read the secret from standard input")
	_ = cmd.MarkFlagRequired("account")
	_ = cmd.MarkFlagRequired("kind")
	return cmd
}

func newSecretsDeleteCmd() *cobra.Command {
	var account, kind string
	cmd := &cobra.Command{
		Use: "delete", Short: "Remove one account credential from the system keyring", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ref, err := secretRef(account, kind)
			if err != nil {
				return err
			}
			if err := secrets.Delete(ref); err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), secretResult{OK: true, Account: account, Kind: kind, Ref: ref})
		},
	}
	cmd.Flags().StringVar(&account, "account", "", "account name")
	cmd.Flags().StringVar(&kind, "kind", "", "secret kind")
	_ = cmd.MarkFlagRequired("account")
	_ = cmd.MarkFlagRequired("kind")
	return cmd
}

func newSecretsStatusCmd() *cobra.Command {
	var configPath string
	cmd := &cobra.Command{
		Use: "status", Short: "Check referenced credentials without revealing them", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if configPath == "" {
				configPath = config.DefaultPath()
			}
			cfg, err := config.LoadRaw(configPath)
			if err != nil {
				return err
			}
			results := []secretResult{}
			for _, account := range cfg.Accounts {
				for kind, ref := range map[string]string{
					"imap-password": account.SecretRef, "smtp-password": account.SMTPSecretRef,
					"oauth-client-secret": account.OAuthClientSecretRef, "oauth-refresh-token": account.OAuthRefreshTokenRef,
				} {
					if strings.TrimSpace(ref) == "" {
						continue
					}
					_, err := secrets.Get(ref)
					results = append(results, secretResult{OK: err == nil, Account: account.Name, Kind: kind, Ref: ref, Present: err == nil})
				}
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"secrets": results})
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	return cmd
}

func secretRef(account, kind string) (string, error) {
	kind = strings.TrimSpace(kind)
	if !secretKinds[kind] {
		return "", fmt.Errorf("unsupported secret kind %q", kind)
	}
	return secrets.AccountRef(account, kind)
}

func readSecret(cmd *cobra.Command, fromStdin bool, prompt string) (string, error) {
	reader := cmd.InOrStdin()
	if fromStdin || reader != os.Stdin {
		data, err := io.ReadAll(io.LimitReader(reader, 1024*1024))
		if err != nil {
			return "", err
		}
		value := strings.TrimRight(string(data), "\r\n")
		if value == "" {
			return "", errors.New("secret is empty")
		}
		return value, nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New("standard input is not a terminal; pass --stdin explicitly")
	}
	_, _ = fmt.Fprint(cmd.ErrOrStderr(), prompt)
	data, err := term.ReadPassword(int(os.Stdin.Fd()))
	_, _ = fmt.Fprintln(cmd.ErrOrStderr())
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", errors.New("secret is empty")
	}
	return value, nil
}

func readLine(reader io.Reader) (string, error) {
	value, err := bufio.NewReader(reader).ReadString('\n')
	return strings.TrimSpace(value), err
}
