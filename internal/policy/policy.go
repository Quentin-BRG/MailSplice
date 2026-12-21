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
	CurrentVersion = 3

	ActionList            Action = "list"
	ActionGet             Action = "get"
	ActionSync            Action = "sync"
	ActionSearch          Action = "search"
	ActionThreads         Action = "threads"
	ActionWatch           Action = "watch"
	ActionExport          Action = "export"
	ActionDraft           Action = "draft"
	ActionDraftSave       Action = "draft_save"
	ActionDraftSend       Action = "draft_send"
	ActionMarkRead        Action = "mark_read"
	ActionMarkUnread      Action = "mark_unread"
	ActionMove            Action = "move"
	ActionArchive         Action = "archive"
	ActionTrash           Action = "trash"
	ActionDeletePermanent Action = "delete_permanent"
	ActionSend            Action = "send"
	ActionReply           Action = "reply"
	ActionForward         Action = "forward"
	ActionAttachmentList  Action = "attachment_list"
	ActionAttachmentSave  Action = "attachment_save"
	ActionAttachmentWrite Action = "attachment_overwrite"
	ActionMessageSave     Action = "message_save"
	ActionMessageWrite    Action = "message_overwrite"
)

var legacyActions = []Action{
	ActionList, ActionGet, ActionSync, ActionSearch, ActionThreads, ActionWatch,
	ActionExport, ActionDraft, ActionMarkRead, ActionMarkUnread, ActionMove,
	ActionArchive, ActionTrash, ActionDeletePermanent, ActionSend, ActionReply,
	ActionForward,
}

var v2Actions = append(append([]Action(nil), legacyActions...),
	ActionAttachmentList, ActionAttachmentSave, ActionAttachmentWrite,
	ActionMessageSave, ActionMessageWrite,
)

var actions = append(append([]Action(nil), v2Actions...), ActionDraftSave, ActionDraftSend)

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
	defaults[ActionAttachmentList] = Allow
	defaults[ActionAttachmentSave] = Allow
	defaults[ActionAttachmentWrite] = Confirm
	defaults[ActionMessageSave] = Allow
	defaults[ActionMessageWrite] = Confirm
	return Config{Version: CurrentVersion, Profile: "agent-safe", Defaults: defaults, Accounts: map[string]map[Action]Decision{}}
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
	switch cfg.Version {
	case 1:
		if err := validateForActions(cfg, 1, legacyActions); err != nil {
			return Config{}, fmt.Errorf("invalid policy (fail-closed): %w", err)
		}
		cfg = migrateV2(migrateV1(cfg))
	case 2:
		if err := validateForActions(cfg, 2, v2Actions); err != nil {
			return Config{}, fmt.Errorf("invalid policy (fail-closed): %w", err)
		}
		cfg = migrateV2(cfg)
	case CurrentVersion:
		if err := Validate(cfg); err != nil {
			return Config{}, fmt.Errorf("invalid policy (fail-closed): %w", err)
		}
	default:
		return Config{}, fmt.Errorf("invalid policy (fail-closed): unsupported version %d", cfg.Version)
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
	return validateForActions(cfg, CurrentVersion, actions)
}

func validateForActions(cfg Config, version int, required []Action) error {
	if cfg.Version != version {
		return fmt.Errorf("unsupported version %d", cfg.Version)
	}
	if len(cfg.Defaults) == 0 {
		return errors.New("defaults are required")
	}
	for _, action := range required {
		if _, ok := cfg.Defaults[action]; !ok {
			return fmt.Errorf("defaults.%s is required", action)
		}
	}
	allowed := make(map[Action]bool, len(required))
	for _, action := range required {
		allowed[action] = true
	}
	if err := validateRules("defaults", cfg.Defaults, allowed); err != nil {
		return err
	}
	for account, rules := range cfg.Accounts {
		if strings.TrimSpace(account) == "" {
			return errors.New("account policy name cannot be empty")
		}
		if err := validateRules("accounts."+account, rules, allowed); err != nil {
			return err
		}
	}
	return nil
}

func validateRules(prefix string, rules map[Action]Decision, allowed map[Action]bool) error {
	for action, decision := range rules {
		if !allowed[action] {
			return fmt.Errorf("%s contains unknown action %q", prefix, action)
		}
		if decision != Allow && decision != Confirm && decision != Deny {
			return fmt.Errorf("%s.%s has invalid decision %q", prefix, action, decision)
		}
	}
	return nil
}

func migrateV1(cfg Config) Config {
	legacy := cfg
	cfg.Version = 2
	cfg.Defaults = cloneRules(cfg.Defaults)
	addFileReadDefaults(cfg.Defaults,
		legacy.Defaults[ActionGet], legacy.Defaults[ActionExport],
	)

	migratedAccounts := make(map[string]map[Action]Decision, len(cfg.Accounts))
	for account, rules := range cfg.Accounts {
		migrated := cloneRules(rules)
		getDecision := legacyEffective(legacy, ActionGet, account)
		exportDecision := legacyEffective(legacy, ActionExport, account)
		addFileReadDefaults(migrated, getDecision, exportDecision)
		migratedAccounts[account] = migrated
	}
	cfg.Accounts = migratedAccounts
	return cfg
}

// Preview permissions never grant writes. Carry forward stricter account rules.
func migrateV2(cfg Config) Config {
	cfg.Version = CurrentVersion
	add := func(rules map[Action]Decision, account string) {
		rules[ActionDraftSave] = stricterDecision(Confirm, legacyEffective(cfg, ActionDraft, account))
		rules[ActionDraftSend] = stricterDecision(Confirm, legacyEffective(cfg, ActionSend, account), legacyEffective(cfg, ActionGet, account))
	}
	add(cfg.Defaults, "")
	for name, rules := range cfg.Accounts {
		add(rules, name)
	}
	return cfg
}

func addFileReadDefaults(rules map[Action]Decision, getDecision, exportDecision Decision) {
	saveDecision := stricterDecision(getDecision, exportDecision)
	rules[ActionAttachmentList] = getDecision
	rules[ActionAttachmentSave] = saveDecision
	rules[ActionAttachmentWrite] = stricterDecision(Confirm, saveDecision)
	rules[ActionMessageSave] = saveDecision
	rules[ActionMessageWrite] = stricterDecision(Confirm, saveDecision)
}

func legacyEffective(cfg Config, action Action, account string) Decision {
	if rules, ok := cfg.Accounts[account]; ok {
		if decision, ok := rules[action]; ok {
			return decision
		}
	}
	return cfg.Defaults[action]
}

func stricterDecision(values ...Decision) Decision {
	result := Allow
	for _, value := range values {
		switch value {
		case Deny:
			return Deny
		case Confirm:
			result = Confirm
		}
	}
	return result
}

func cloneRules(input map[Action]Decision) map[Action]Decision {
	result := make(map[Action]Decision, len(input)+5)
	for action, decision := range input {
		result[action] = decision
	}
	return result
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
