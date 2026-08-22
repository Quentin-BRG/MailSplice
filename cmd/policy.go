package cmd

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"gopkg.in/yaml.v3"
)

func newPolicyCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "policy", Short: "Inspect and edit the mailbox action policy", RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	cmd.AddCommand(newPolicyShowCmd(), newPolicyEditCmd(), newPolicyValidateCmd(), newPolicyInitCmd())
	return cmd
}

func newPolicyShowCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use: "show", Short: "Print the effective policy", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := policy.Load(PolicyPath)
			if err != nil {
				return err
			}
			switch strings.ToLower(format) {
			case "yaml":
				data, err := yaml.Marshal(cfg)
				if err != nil {
					return err
				}
				_, err = cmd.OutOrStdout().Write(data)
				return err
			case "json":
				return writeJSON(cmd.OutOrStdout(), cfg)
			default:
				return fmt.Errorf("unsupported format %q", format)
			}
		},
	}
	cmd.Flags().StringVar(&format, "format", "yaml", "output format: yaml or json")
	return cmd
}

func newPolicyValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use: "validate", Short: "Validate the policy and fail closed on unknown rules", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := policy.Load(PolicyPath)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"ok": true, "version": cfg.Version, "profile": cfg.Profile, "path": effectivePolicyPath()})
		},
	}
}

func newPolicyInitCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use: "init", Short: "Write the conservative agent-safe policy", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := effectivePolicyPath()
			if !force {
				if _, err := os.Stat(path); err == nil {
					return fmt.Errorf("policy already exists at %s; pass --force to replace it", path)
				}
			}
			if err := policy.Save(path, policy.AgentSafe()); err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"ok": true, "path": path, "profile": "agent-safe"})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing policy")
	return cmd
}

func newPolicyEditCmd() *cobra.Command {
	var action, decision, account string
	cmd := &cobra.Command{
		Use: "edit", Short: "Open the terminal policy editor or set one rule", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := policy.Load(PolicyPath)
			if err != nil {
				return err
			}
			if strings.TrimSpace(action) != "" || strings.TrimSpace(decision) != "" {
				if strings.TrimSpace(action) == "" || strings.TrimSpace(decision) == "" {
					return errors.New("--action and --decision must be used together")
				}
				if err := setPolicyRule(&cfg, account, policy.Action(action), policy.Decision(decision)); err != nil {
					return err
				}
				if err := policy.Save(effectivePolicyPath(), cfg); err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), map[string]any{"ok": true, "account": account, "action": action, "decision": decision, "path": effectivePolicyPath()})
			}
			return runPolicyTUI(cmd, &cfg)
		},
	}
	cmd.Flags().StringVar(&action, "action", "", "action to change")
	cmd.Flags().StringVar(&decision, "decision", "", "allow, confirm, or deny")
	cmd.Flags().StringVar(&account, "account", "", "optional account override")
	return cmd
}

func setPolicyRule(cfg *policy.Config, account string, action policy.Action, decision policy.Decision) error {
	known := false
	for _, value := range policy.Actions() {
		if value == action {
			known = true
			break
		}
	}
	if !known {
		return fmt.Errorf("unknown action %q", action)
	}
	if decision != policy.Allow && decision != policy.Confirm && decision != policy.Deny {
		return fmt.Errorf("invalid decision %q", decision)
	}
	account = strings.TrimSpace(account)
	if account == "" {
		cfg.Defaults[action] = decision
		return nil
	}
	if cfg.Accounts == nil {
		cfg.Accounts = map[string]map[policy.Action]policy.Decision{}
	}
	if cfg.Accounts[account] == nil {
		cfg.Accounts[account] = map[policy.Action]policy.Decision{}
	}
	cfg.Accounts[account][action] = decision
	return nil
}

func runPolicyTUI(cmd *cobra.Command, cfg *policy.Config) error {
	if cmd.InOrStdin() == os.Stdin && !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("policy editor requires an interactive terminal; use --action/--decision for non-interactive edits")
	}
	reader := bufio.NewReader(cmd.InOrStdin())
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintln(out, "MailSplice policy editor")
	_, _ = fmt.Fprintln(out, "Scope: defaults. Type an account name to edit an override, or press Enter.")
	_, _ = fmt.Fprint(out, "Account: ")
	accountLine, err := reader.ReadString('\n')
	if err != nil && strings.TrimSpace(accountLine) == "" {
		return err
	}
	account := strings.TrimSpace(accountLine)
	for {
		_, _ = fmt.Fprintln(out, "\n  #  Action                 Current")
		for i, action := range policy.Actions() {
			current, _ := policy.Evaluate(*cfg, action, account)
			_, _ = fmt.Fprintf(out, "%3d  %-22s %s\n", i+1, action, current)
		}
		_, _ = fmt.Fprint(out, "\nSelect a rule number, or q to save and quit: ")
		line, readErr := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "q" || line == "Q" || (readErr != nil && line == "") {
			break
		}
		index, err := strconv.Atoi(line)
		if err != nil || index < 1 || index > len(policy.Actions()) {
			_, _ = fmt.Fprintln(out, "Invalid selection.")
			continue
		}
		action := policy.Actions()[index-1]
		_, _ = fmt.Fprintf(out, "Decision for %s [a]llow/[c]onfirm/[d]eny: ", action)
		choice, err := reader.ReadString('\n')
		if err != nil && strings.TrimSpace(choice) == "" {
			return err
		}
		var decision policy.Decision
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "a", "allow":
			decision = policy.Allow
		case "c", "confirm":
			decision = policy.Confirm
		case "d", "deny":
			decision = policy.Deny
		default:
			_, _ = fmt.Fprintln(out, "Invalid decision.")
			continue
		}
		if err := setPolicyRule(cfg, account, action, decision); err != nil {
			return err
		}
	}
	if err := policy.Save(effectivePolicyPath(), *cfg); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Saved %s\n", effectivePolicyPath())
	return nil
}

func effectivePolicyPath() string {
	if strings.TrimSpace(PolicyPath) != "" {
		return PolicyPath
	}
	return policy.DefaultPath()
}

func marshalApprovalPayload(raw json.RawMessage) string {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return string(raw)
	}
	data, _ := json.MarshalIndent(value, "", "  ")
	return string(data)
}
