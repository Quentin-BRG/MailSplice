package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/internal/secrets"
	"golang.org/x/term"
)

type accountAddResult struct {
	Status      string   `json:"status"`
	ConfigPath  string   `json:"config_path"`
	Account     string   `json:"account"`
	Provider    string   `json:"provider"`
	AuthMethod  string   `json:"auth_method"`
	Email       string   `json:"email"`
	SecretEnv   string   `json:"secret_env"`
	SecretRef   string   `json:"secret_ref,omitempty"`
	Inbound     bool     `json:"inbound"`
	Outbound    bool     `json:"outbound"`
	NextSteps   []string `json:"next_steps"`
	Warnings    []string `json:"warnings,omitempty"`
	Description string   `json:"description,omitempty"`
}

type accountListItem struct {
	Name       string `json:"name"`
	Provider   string `json:"provider,omitempty"`
	Driver     string `json:"driver"`
	Email      string `json:"email,omitempty"`
	AuthMethod string `json:"auth_method,omitempty"`
	Username   string `json:"username,omitempty"`
	Current    bool   `json:"current"`
	Inbound    bool   `json:"inbound"`
	Outbound   bool   `json:"outbound"`
}

type providerPreset struct {
	Name                string
	Aliases             []string
	DisplayName         string
	Description         string
	AuthMethod          string
	DefaultSecretSuffix string
	IMAPHost            string
	IMAPPort            int
	IMAPTLS             bool
	SMTPHost            string
	SMTPPort            int
	OutboundByDefault   bool
	NextSteps           []string
	Warnings            []string
}

var accountNamePattern = regexp.MustCompile(`[^a-z0-9]+`)

func newAccountCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "account",
		Short: "Add and manage mailbox accounts",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newAccountAddCmd())
	cmd.AddCommand(newAccountListCmd())
	cmd.AddCommand(newAccountUseCmd())
	return cmd
}

func newAccountListCmd() *cobra.Command {
	var configPath, format string
	cmd := &cobra.Command{
		Use: "list", Short: "List configured mailbox accounts without resolving secrets", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if configPath == "" {
				configPath = config.DefaultPath()
			}
			cfg, err := config.LoadRaw(configPath)
			if err != nil {
				return err
			}
			items := make([]accountListItem, 0, len(cfg.Accounts))
			for _, account := range cfg.Accounts {
				items = append(items, accountListItem{
					Name: account.Name, Provider: account.Provider, Driver: account.Driver,
					Email: firstNonEmpty(account.Email, account.Username), AuthMethod: account.AuthMethod, Username: account.Username,
					Current: account.Name == cfg.CurrentAccount,
					Inbound: inboundConfigured(account), Outbound: outboundConfigured(account),
				})
			}
			switch strings.ToLower(strings.TrimSpace(format)) {
			case "json":
				return writeJSON(cmd.OutOrStdout(), map[string]any{"current_account": cfg.CurrentAccount, "accounts": items})
			case "", "text":
				for _, item := range items {
					marker := " "
					if item.Current {
						marker = "*"
					}
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s %-20s %-12s %-8s %s\n", marker, item.Name, item.Provider, item.Driver, firstNonEmpty(item.Email, item.Username))
				}
				return nil
			default:
				return fmt.Errorf("unsupported format: %s", format)
			}
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, json")
	return cmd
}

func newAccountUseCmd() *cobra.Command {
	var configPath string
	cmd := &cobra.Command{
		Use: "use [account]", Short: "Set the current mailbox account", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if configPath == "" {
				configPath = config.DefaultPath()
			}
			cfg, err := config.LoadRaw(configPath)
			if err != nil {
				return err
			}
			name := strings.TrimSpace(args[0])
			if !configHasAccount(cfg, name) {
				return fmt.Errorf("account not found: %s", name)
			}
			cfg.CurrentAccount = name
			data, err := config.Marshal(cfg)
			if err != nil {
				return fmt.Errorf("marshal config: %w", err)
			}
			if err := os.WriteFile(configPath, data, 0o600); err != nil {
				return fmt.Errorf("write config: %w", err)
			}
			_ = os.Chmod(configPath, 0o600)
			return writeJSON(cmd.OutOrStdout(), map[string]any{"ok": true, "current_account": name, "config_path": configPath})
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	return cmd
}

func newAccountAddCmd() *cobra.Command {
	var (
		configPath   string
		provider     string
		email        string
		username     string
		account      string
		authMethod   string
		passwordEnv  string
		mailbox      string
		host         string
		port         int
		smtpHost     string
		smtpPort     int
		smtpUsername string
		outbound     bool
		force        bool
		format       string
		secretStdin  bool
	)

	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add an existing mailbox with provider defaults",
		RunE: func(cmd *cobra.Command, args []string) error {
			if configPath == "" {
				configPath = config.DefaultPath()
			}
			if mailbox == "" {
				mailbox = "INBOX"
			}

			reader := bufio.NewReader(cmd.InOrStdin())
			interactive := strings.ToLower(strings.TrimSpace(format)) != "json"
			opts := accountAddOptions{
				configPath:   configPath,
				provider:     provider,
				email:        email,
				username:     username,
				account:      account,
				authMethod:   authMethod,
				passwordEnv:  passwordEnv,
				mailbox:      mailbox,
				host:         host,
				port:         port,
				smtpHost:     smtpHost,
				smtpPort:     smtpPort,
				smtpUsername: smtpUsername,
				outbound:     outbound,
				force:        force,
			}
			if err := fillAccountAddOptions(cmd.OutOrStdout(), reader, &opts, interactive); err != nil {
				return err
			}

			result, err := addAccount(opts)
			if err != nil {
				return err
			}
			if result.SecretRef != "" && (secretStdin || (cmd.InOrStdin() == os.Stdin && term.IsTerminal(int(os.Stdin.Fd())))) {
				value, err := readSecret(cmd, secretStdin, fmt.Sprintf("Mailbox secret for %s: ", result.Account))
				if err != nil {
					return err
				}
				if err := secrets.Set(result.SecretRef, value); err != nil {
					return err
				}
				result.NextSteps = append([]string{"Credential stored in the system keyring."}, result.NextSteps...)
			}

			switch strings.ToLower(strings.TrimSpace(format)) {
			case "", "text":
				writeAccountAddText(cmd.OutOrStdout(), result)
				return nil
			case "json":
				return writeJSON(cmd.OutOrStdout(), result)
			default:
				return fmt.Errorf("unsupported format: %s", format)
			}
		},
	}

	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&provider, "provider", "", "provider preset: gmail, outlook, microsoft365, qq, 163, generic-imap")
	cmd.Flags().StringVar(&email, "email", "", "mailbox email address")
	cmd.Flags().StringVar(&username, "username", "", "IMAP login; defaults to --email")
	cmd.Flags().StringVar(&account, "account", "", "local MailSplice account name; defaults to a sanitized email address")
	cmd.Flags().StringVar(&authMethod, "auth", "", "auth method: oauth2, app_password, authorization_code, password")
	cmd.Flags().StringVar(&passwordEnv, "password-env", "", "legacy environment variable for the credential; keyring is the default")
	cmd.Flags().BoolVar(&secretStdin, "secret-stdin", false, "read the credential from stdin and store it in the system keyring")
	cmd.Flags().StringVar(&mailbox, "mailbox", "INBOX", "default mailbox")
	cmd.Flags().StringVar(&host, "host", "", "IMAP host override; required for generic-imap")
	cmd.Flags().IntVar(&port, "port", 0, "IMAP port override")
	cmd.Flags().StringVar(&smtpHost, "smtp-host", "", "SMTP host override")
	cmd.Flags().IntVar(&smtpPort, "smtp-port", 0, "SMTP port override")
	cmd.Flags().StringVar(&smtpUsername, "smtp-username", "", "SMTP login; defaults to --username")
	cmd.Flags().BoolVar(&outbound, "outbound", true, "configure SMTP when the provider preset supports it")
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing account with the same name")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, json")
	return cmd
}

type accountAddOptions struct {
	configPath   string
	provider     string
	email        string
	username     string
	account      string
	authMethod   string
	passwordEnv  string
	mailbox      string
	host         string
	port         int
	smtpHost     string
	smtpPort     int
	smtpUsername string
	outbound     bool
	force        bool
}

func fillAccountAddOptions(out io.Writer, reader *bufio.Reader, opts *accountAddOptions, interactive bool) error {
	if !interactive {
		if strings.TrimSpace(opts.provider) == "" {
			return fmt.Errorf("--provider is required when --format json is used")
		}
		if strings.TrimSpace(opts.email) == "" {
			return fmt.Errorf("--email is required when --format json is used")
		}
		return nil
	}

	if strings.TrimSpace(opts.provider) == "" {
		fmt.Fprintln(out, "Choose mailbox provider: gmail, outlook, microsoft365, qq, 163, generic-imap")
		value, err := readPromptValue(out, reader, "Provider")
		if err != nil {
			return err
		}
		opts.provider = value
	}
	if strings.TrimSpace(opts.email) == "" {
		value, err := readPromptValue(out, reader, "Email")
		if err != nil {
			return err
		}
		opts.email = value
	}
	value, err := readPromptValue(out, reader, "Enable outbound SMTP? [Y/n]")
	if err != nil && !errors.Is(err, errPromptEOF) {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(value), "n") || strings.EqualFold(strings.TrimSpace(value), "no") {
		opts.outbound = false
	}
	return nil
}

var errPromptEOF = errors.New("prompt input ended")

func readPromptValue(out io.Writer, reader *bufio.Reader, label string) (string, error) {
	fmt.Fprintf(out, "%s: ", label)
	value, err := reader.ReadString('\n')
	if err != nil {
		if strings.TrimSpace(value) == "" {
			return "", errPromptEOF
		}
	}
	return strings.TrimSpace(value), nil
}

func addAccount(opts accountAddOptions) (accountAddResult, error) {
	preset, err := resolveProviderPreset(opts.provider)
	if err != nil {
		return accountAddResult{}, err
	}
	email := strings.TrimSpace(opts.email)
	if email == "" {
		return accountAddResult{}, fmt.Errorf("email is required")
	}
	secretEnv := strings.TrimSpace(opts.passwordEnv)
	if secretEnv != "" && !validEnvName(secretEnv) {
		return accountAddResult{}, fmt.Errorf("--password-env must be a valid environment variable name")
	}
	accountName := strings.TrimSpace(opts.account)
	if accountName == "" {
		accountName = accountNameFromEmail(email)
	}
	authMethod := strings.TrimSpace(opts.authMethod)
	if authMethod == "" {
		authMethod = preset.AuthMethod
	}
	username := firstNonEmpty(opts.username, email)
	smtpUsername := firstNonEmpty(opts.smtpUsername, username)
	imapHost := firstNonEmpty(opts.host, preset.IMAPHost)
	imapPort := opts.port
	if imapPort == 0 {
		imapPort = preset.IMAPPort
	}
	smtpHost := firstNonEmpty(opts.smtpHost, preset.SMTPHost)
	smtpPort := opts.smtpPort
	if smtpPort == 0 {
		smtpPort = preset.SMTPPort
	}
	if imapHost == "" {
		return accountAddResult{}, fmt.Errorf("--host is required for provider %s", preset.Name)
	}
	if imapPort <= 0 {
		return accountAddResult{}, fmt.Errorf("--port must be greater than 0")
	}

	cfg, err := loadRawConfigForAccountAdd(opts.configPath)
	if err != nil {
		return accountAddResult{}, err
	}
	secretRef := ""
	if secretEnv == "" && authMethod != "oauth2" {
		secretRef, err = secrets.AccountRef(accountName, "imap-password")
		if err != nil {
			return accountAddResult{}, err
		}
	}
	account := config.AccountConfig{
		Name:       accountName,
		Provider:   preset.Name,
		Driver:     "imap",
		Email:      email,
		AuthMethod: authMethod,
		Host:       imapHost,
		Port:       imapPort,
		Username:   username,
		SecretRef:  secretRef,
		TLS:        preset.IMAPTLS,
		Mailbox:    firstNonEmpty(opts.mailbox, "INBOX"),
	}
	if authMethod == "oauth2" && preset.Name == "gmail" {
		account.OAuthAuthURL = "https://accounts.google.com/o/oauth2/v2/auth"
		account.OAuthTokenURL = "https://oauth2.googleapis.com/token"
		account.OAuthScopes = []string{gmailMailScope}
	}
	if secretEnv != "" {
		account.Password = envReference(secretEnv)
	}
	outbound := opts.outbound && (preset.OutboundByDefault || opts.smtpHost != "") && smtpHost != ""
	if !outbound && (opts.smtpPort != 0 || strings.TrimSpace(opts.smtpUsername) != "") && smtpHost == "" {
		return accountAddResult{}, fmt.Errorf("--smtp-host is required when SMTP options are provided")
	}
	if outbound && smtpPort <= 0 {
		return accountAddResult{}, fmt.Errorf("--smtp-port must be greater than 0 when SMTP is configured")
	}
	if outbound {
		account.SMTPHost = smtpHost
		account.SMTPPort = smtpPort
		account.SMTPUsername = smtpUsername
		if secretEnv != "" {
			account.SMTPPassword = envReference(secretEnv)
		} else if secretRef != "" {
			account.SMTPSecretRef = secretRef
		}
		// MailSplice refuses authenticated SMTP without TLS. Port 465 uses
		// implicit TLS; every other configured port must negotiate STARTTLS.
		account.SMTPTLS = true
	}

	replaced := false
	for i, existing := range cfg.Accounts {
		if existing.Name == accountName {
			if !opts.force {
				return accountAddResult{}, fmt.Errorf("account %q already exists; pass --force to replace it", accountName)
			}
			cfg.Accounts[i] = account
			replaced = true
			break
		}
	}
	if !replaced {
		cfg.Accounts = append(cfg.Accounts, account)
	}
	cfg.CurrentAccount = accountName

	data, err := config.Marshal(cfg)
	if err != nil {
		return accountAddResult{}, fmt.Errorf("marshal config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(opts.configPath), 0o755); err != nil {
		return accountAddResult{}, fmt.Errorf("create config directory: %w", err)
	}
	if err := os.WriteFile(opts.configPath, data, 0o600); err != nil {
		return accountAddResult{}, fmt.Errorf("write config: %w", err)
	}
	if err := os.Chmod(opts.configPath, 0o600); err != nil {
		return accountAddResult{}, fmt.Errorf("set config permissions: %w", err)
	}

	warnings := append([]string(nil), preset.Warnings...)
	nextSteps := []string{
		fmt.Sprintf("Run mailsplice config doctor --config %s", opts.configPath),
		fmt.Sprintf("Run mailsplice config test --config %s --account %s", opts.configPath, accountName),
	}
	if authMethod == "oauth2" {
		if preset.Name == "gmail" {
			nextSteps = append([]string{fmt.Sprintf("Run mailsplice auth google --account %s --client-json <desktop-client.json>.", accountName)}, nextSteps...)
		} else {
			nextSteps = append([]string{"Populate the provider OAuth endpoints, client ID, scopes and keyring refresh-token reference before config test."}, nextSteps...)
			warnings = append(warnings, "Automatic OAuth onboarding is currently available only for Gmail; generic XOAUTH2 runtime remains provider-neutral.")
		}
	} else if secretEnv != "" {
		nextSteps = append([]string{fmt.Sprintf("Set %s in your shell or secret manager before running config test.", secretEnv)}, nextSteps...)
	} else {
		nextSteps = append([]string{fmt.Sprintf("Run mailsplice secrets set --account %s --kind imap-password if the credential was not entered now.", accountName)}, nextSteps...)
	}
	nextSteps = append(nextSteps, preset.NextSteps...)
	if outbound {
		nextSteps = append(nextSteps, "Use mailsplice config capabilities to confirm send/reply support before enabling outbound automation.")
	}

	status := "configured"
	if replaced {
		status = "replaced"
	}
	return accountAddResult{
		Status:      status,
		ConfigPath:  opts.configPath,
		Account:     accountName,
		Provider:    preset.Name,
		AuthMethod:  authMethod,
		Email:       email,
		SecretEnv:   secretEnv,
		SecretRef:   secretRef,
		Inbound:     true,
		Outbound:    outbound,
		NextSteps:   nextSteps,
		Warnings:    warnings,
		Description: preset.Description,
	}, nil
}

func loadRawConfigForAccountAdd(path string) (config.Config, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		if strings.TrimSpace(string(data)) == "" {
			return config.Config{}, nil
		}
		return config.UnmarshalRaw(data)
	}
	if os.IsNotExist(err) {
		return config.Config{}, nil
	}
	return config.Config{}, fmt.Errorf("read config: %w", err)
}

func writeAccountAddText(out io.Writer, result accountAddResult) {
	fmt.Fprintf(out, "Configured account %q for %s.\n", result.Account, result.Provider)
	fmt.Fprintf(out, "Config: %s\n", result.ConfigPath)
	fmt.Fprintf(out, "Email: %s\n", result.Email)
	if result.SecretRef != "" {
		fmt.Fprintf(out, "Auth: %s via system keyring (%s)\n", result.AuthMethod, result.SecretRef)
	} else if result.AuthMethod == "oauth2" {
		fmt.Fprintln(out, "Auth: OAuth 2.0; tokens are stored in the system keyring after authorization")
	} else {
		fmt.Fprintf(out, "Auth: %s via ${%s}\n", result.AuthMethod, result.SecretEnv)
	}
	if result.Outbound {
		fmt.Fprintln(out, "Outbound SMTP: enabled")
	} else {
		fmt.Fprintln(out, "Outbound SMTP: not configured")
	}
	if len(result.Warnings) > 0 {
		fmt.Fprintln(out, "Warnings:")
		for _, warning := range result.Warnings {
			fmt.Fprintf(out, "- %s\n", warning)
		}
	}
	fmt.Fprintln(out, "Next steps:")
	for _, step := range result.NextSteps {
		fmt.Fprintf(out, "- %s\n", step)
	}
}

func resolveProviderPreset(name string) (providerPreset, error) {
	target := strings.ToLower(strings.TrimSpace(name))
	for _, preset := range providerPresets() {
		if target == preset.Name {
			return preset, nil
		}
		for _, alias := range preset.Aliases {
			if target == alias {
				return preset, nil
			}
		}
	}
	return providerPreset{}, fmt.Errorf("unsupported provider %q; use gmail, outlook, microsoft365, qq, 163, or generic-imap", name)
}

func providerPresets() []providerPreset {
	return []providerPreset{
		{
			Name:                "gmail",
			Aliases:             []string{"google"},
			DisplayName:         "Gmail",
			Description:         "Gmail IMAP/SMTP with OAuth 2.0 or an app password.",
			AuthMethod:          "app_password",
			DefaultSecretSuffix: "GMAIL_APP_PASSWORD",
			IMAPHost:            "imap.gmail.com",
			IMAPPort:            993,
			IMAPTLS:             true,
			SMTPHost:            "smtp.gmail.com",
			SMTPPort:            465,
			OutboundByDefault:   true,
			NextSteps: []string{
				"Prefer --auth oauth2 and then run mailsplice auth google.",
				"An app password remains available for personal accounts with 2-Step Verification; never use the normal Google password.",
			},
		},
		{
			Name:                "outlook",
			Aliases:             []string{"hotmail", "live"},
			DisplayName:         "Outlook.com",
			Description:         "Outlook IMAP preset. Some accounts require OAuth or tenant-level SMTP AUTH settings.",
			AuthMethod:          "password",
			DefaultSecretSuffix: "OUTLOOK_PASSWORD",
			IMAPHost:            "outlook.office365.com",
			IMAPPort:            993,
			IMAPTLS:             true,
			OutboundByDefault:   false,
			NextSteps: []string{
				"Run config test. If authentication fails, the account likely requires OAuth or an admin-enabled SMTP/IMAP policy.",
			},
			Warnings: []string{
				"Automatic Microsoft OAuth onboarding is not included; password login works only where the account policy still permits it.",
			},
		},
		{
			Name:                "microsoft365",
			Aliases:             []string{"office365", "m365"},
			DisplayName:         "Microsoft 365",
			Description:         "Microsoft 365 IMAP preset. Tenant policy may disable basic IMAP/SMTP authentication.",
			AuthMethod:          "password",
			DefaultSecretSuffix: "M365_PASSWORD",
			IMAPHost:            "outlook.office365.com",
			IMAPPort:            993,
			IMAPTLS:             true,
			OutboundByDefault:   false,
			NextSteps: []string{
				"Ask your Microsoft 365 admin whether IMAP and SMTP AUTH are enabled for this mailbox.",
			},
			Warnings: []string{
				"Automatic Microsoft OAuth onboarding is not included; this preset may not work on tenants that block password-style IMAP.",
			},
		},
		{
			Name:                "qq",
			Aliases:             []string{"qqmail"},
			DisplayName:         "QQ Mail",
			Description:         "QQ Mail IMAP/SMTP with mailbox authorization code.",
			AuthMethod:          "authorization_code",
			DefaultSecretSuffix: "QQ_AUTH_CODE",
			IMAPHost:            "imap.qq.com",
			IMAPPort:            993,
			IMAPTLS:             true,
			SMTPHost:            "smtp.qq.com",
			SMTPPort:            465,
			OutboundByDefault:   true,
			NextSteps: []string{
				"Enable IMAP/SMTP in QQ Mail settings and generate an authorization code.",
			},
		},
		{
			Name:                "163",
			Aliases:             []string{"netease", "netease163"},
			DisplayName:         "163 Mail",
			Description:         "NetEase 163 IMAP/SMTP with authorization code.",
			AuthMethod:          "authorization_code",
			DefaultSecretSuffix: "163_AUTH_CODE",
			IMAPHost:            "imap.163.com",
			IMAPPort:            993,
			IMAPTLS:             true,
			SMTPHost:            "smtp.163.com",
			SMTPPort:            465,
			OutboundByDefault:   true,
			NextSteps: []string{
				"Enable IMAP/SMTP in 163 Mail settings and generate an authorization code.",
			},
		},
		{
			Name:                "generic-imap",
			Aliases:             []string{"generic", "imap"},
			DisplayName:         "Generic IMAP",
			Description:         "Generic IMAP account with explicit server settings.",
			AuthMethod:          "password",
			DefaultSecretSuffix: "IMAP_PASSWORD",
			IMAPPort:            993,
			IMAPTLS:             true,
			OutboundByDefault:   false,
			Warnings: []string{
				"generic-imap does not guess host names; pass --host and optional SMTP settings explicitly.",
			},
		},
	}
}

func accountNameFromEmail(email string) string {
	name := strings.ToLower(strings.TrimSpace(email))
	name = accountNamePattern.ReplaceAllString(name, "_")
	name = strings.Trim(name, "_")
	if name == "" {
		return "mailbox"
	}
	return name
}

func defaultSecretEnv(provider string) string {
	preset, err := resolveProviderPreset(provider)
	if err == nil && preset.DefaultSecretSuffix != "" {
		return "MAILSPLICE_" + preset.DefaultSecretSuffix
	}
	name := strings.ToUpper(accountNamePattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(provider)), "_"))
	name = strings.Trim(name, "_")
	if name == "" {
		name = "MAILBOX"
	}
	return "MAILSPLICE_" + name + "_PASSWORD"
}
