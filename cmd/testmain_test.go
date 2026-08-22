package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
)

// Existing command tests exercise transport behavior directly. Give that test
// process an explicit trusted policy while dedicated policy tests cover the
// conservative production default.
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "mailsplice-cmd-tests-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("MAILSPLICE_CONFIG_DIR", filepath.Join(root, "config"))
	_ = os.Setenv("MAILSPLICE_STATE_DIR", filepath.Join(root, "state"))
	cfg := policy.AgentSafe()
	for action := range cfg.Defaults {
		cfg.Defaults[action] = policy.Allow
	}
	if err := policy.Save(filepath.Join(root, "config", "policy.yaml"), cfg); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(root)
	os.Exit(code)
}
