// Package paths centralizes MailSplice's per-user filesystem layout.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const appDir = "mailsplice"

func ConfigDir() string {
	if value := strings.TrimSpace(os.Getenv("MAILSPLICE_CONFIG_DIR")); value != "" {
		return value
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, appDir)
	}
	return ".mailsplice"
}

func StateDir() string {
	if value := strings.TrimSpace(os.Getenv("MAILSPLICE_STATE_DIR")); value != "" {
		return value
	}
	if runtime.GOOS != "windows" {
		if value := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); value != "" {
			return filepath.Join(value, appDir)
		}
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".local", "state", appDir)
		}
	}
	if dir, err := os.UserCacheDir(); err == nil {
		return filepath.Join(dir, appDir)
	}
	return filepath.Join(ConfigDir(), "state")
}

func ConfigFile() string     { return filepath.Join(ConfigDir(), "config.yaml") }
func PolicyFile() string     { return filepath.Join(ConfigDir(), "policy.yaml") }
func OperationsFile() string { return filepath.Join(StateDir(), "operations.jsonl") }
func ApprovalsFile() string  { return filepath.Join(StateDir(), "approvals.jsonl") }
func AuditFile() string      { return filepath.Join(StateDir(), "audit.jsonl") }
func IndexFile() string      { return filepath.Join(StateDir(), "index.db") }
