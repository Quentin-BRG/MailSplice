// Package policy implements MailSplice's fail-closed policy and approval gate.
package policy

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/paths"
	"gopkg.in/yaml.v3"
)

type Action string
type Decision string

const (
	Allow   Decision = "allow"
	Confirm Decision = "confirm"
	Deny    Decision = "deny"
)

const (
	ActionList            Action = "list"
	ActionGet             Action = "get"
	ActionSync            Action = "sync"
	ActionSearch          Action = "search"
	ActionThreads         Action = "threads"
	ActionWatch           Action = "watch"
	ActionExport          Action = "export"
	ActionDraft           Action = "draft"
	ActionMarkRead        Action = "mark_read"
	ActionMarkUnread      Action = "mark_unread"
	ActionMove            Action = "move"
	ActionArchive         Action = "archive"
	ActionTrash           Action = "trash"
	ActionDeletePermanent Action = "delete_permanent"
	ActionSend            Action = "send"
	ActionReply           Action = "reply"
	ActionForward         Action = "forward"
)

var actions = []Action{
	ActionList, ActionGet, ActionSync, ActionSearch, ActionThreads, ActionWatch,
	ActionExport, ActionDraft, ActionMarkRead, ActionMarkUnread, ActionMove,
	ActionArchive, ActionTrash, ActionDeletePermanent, ActionSend, ActionReply,
	ActionForward,
}

var actionSet = func() map[Action]bool {
	result := make(map[Action]bool, len(actions))
	for _, action := range actions {
		result[action] = true
	}
	return result
}()

type Config struct {
	Version  int                            `yaml:"version" json:"version"`
	Profile  string                         `yaml:"profile,omitempty" json:"profile,omitempty"`
	Defaults map[Action]Decision            `yaml:"defaults" json:"defaults"`
	Accounts map[string]map[Action]Decision `yaml:"accounts,omitempty" json:"accounts,omitempty"`
}

func DefaultPath() string { return paths.PolicyFile() }

func AgentSafe() Config {
	defaults := make(map[Action]Decision, len(actions))
	for _, action := range actions {
		defaults[action] = Confirm
	}
	for _, action := range []Action{ActionList, ActionGet, ActionSync, ActionSearch, ActionThreads, ActionWatch, ActionExport, ActionDraft} {
		defaults[action] = Allow
	}
	defaults[ActionDeletePermanent] = Deny
	return Config{Version: 1, Profile: "agent-safe", Defaults: defaults, Accounts: map[string]map[Action]Decision{}}
}

func Actions() []Action { return append([]Action(nil), actions...) }

func Decisions() []Decision { return []Decision{Allow, Confirm, Deny} }

func Load(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return AgentSafe(), nil
		}
		return Config{}, fmt.Errorf("read policy: %w", err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var cfg Config
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode policy (fail-closed): %w", err)
	}
	if err := Validate(cfg); err != nil {
		return Config{}, fmt.Errorf("invalid policy (fail-closed): %w", err)
	}
	return cfg, nil
}

func Save(path string, cfg Config) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	if err := Validate(cfg); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal policy: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create policy directory: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write policy: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

func Validate(cfg Config) error {
	if cfg.Version != 1 {
		return fmt.Errorf("unsupported version %d", cfg.Version)
	}
	if len(cfg.Defaults) == 0 {
		return errors.New("defaults are required")
	}
	for _, action := range actions {
		if _, ok := cfg.Defaults[action]; !ok {
			return fmt.Errorf("defaults.%s is required", action)
		}
	}
	if err := validateRules("defaults", cfg.Defaults); err != nil {
		return err
	}
	for account, rules := range cfg.Accounts {
		if strings.TrimSpace(account) == "" {
			return errors.New("account policy name cannot be empty")
		}
		if err := validateRules("accounts."+account, rules); err != nil {
			return err
		}
	}
	return nil
}

func validateRules(prefix string, rules map[Action]Decision) error {
	for action, decision := range rules {
		if !actionSet[action] {
			return fmt.Errorf("%s contains unknown action %q", prefix, action)
		}
		if decision != Allow && decision != Confirm && decision != Deny {
			return fmt.Errorf("%s.%s has invalid decision %q", prefix, action, decision)
		}
	}
	return nil
}

func Evaluate(cfg Config, action Action, account string) (Decision, error) {
	if !actionSet[action] {
		return Deny, fmt.Errorf("unknown action %q (fail-closed)", action)
	}
	if rules, ok := cfg.Accounts[strings.TrimSpace(account)]; ok {
		if decision, ok := rules[action]; ok {
			return decision, nil
		}
	}
	decision, ok := cfg.Defaults[action]
	if !ok {
		return Deny, fmt.Errorf("missing rule for %q (fail-closed)", action)
	}
	return decision, nil
}

func SortedAccounts(cfg Config) []string {
	result := make([]string, 0, len(cfg.Accounts))
	for account := range cfg.Accounts {
		result = append(result, account)
	}
	sort.Strings(result)
	return result
}
