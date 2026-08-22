package cmd

import (
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/paths"
	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/spf13/cobra"
)

type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Remedy string `json:"remedy,omitempty"`
}

type doctorReport struct {
	Ready      bool          `json:"ready"`
	Version    string        `json:"version"`
	OS         string        `json:"os"`
	Arch       string        `json:"arch"`
	Executable string        `json:"executable,omitempty"`
	ConfigPath string        `json:"config_path"`
	PolicyPath string        `json:"policy_path"`
	StateDir   string        `json:"state_dir"`
	Checks     []doctorCheck `json:"checks"`
}

func newDoctorCmd() *cobra.Command {
	var installOnly, jsonOutput bool
	cmd := &cobra.Command{
		Use: "doctor", Short: "Check the MailSplice installation and local runtime", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			report := buildDoctorReport(installOnly)
			if jsonOutput {
				if err := writeJSON(cmd.OutOrStdout(), report); err != nil {
					return err
				}
			} else {
				status := "ready"
				if !report.Ready {
					status = "not ready"
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "MailSplice %s — %s/%s — %s\n", report.Version, report.OS, report.Arch, status)
				for _, check := range report.Checks {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%-5s %-18s %s\n", strings.ToUpper(check.Status), check.Name, check.Detail)
					if check.Remedy != "" {
						_, _ = fmt.Fprintf(cmd.OutOrStdout(), "      remedy: %s\n", check.Remedy)
					}
				}
			}
			if !report.Ready {
				return fmt.Errorf("MailSplice installation is not ready")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&installOnly, "install", false, "check only the installation; works before mailbox setup")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit a machine-readable report")
	return cmd
}

func buildDoctorReport(installOnly bool) doctorReport {
	report := doctorReport{Ready: true, Version: Version, OS: runtime.GOOS, Arch: runtime.GOARCH, ConfigPath: paths.ConfigFile(), PolicyPath: policy.DefaultPath(), StateDir: paths.StateDir()}
	executable, err := os.Executable()
	if err != nil {
		report.Ready = false
		report.Checks = append(report.Checks, doctorCheck{Name: "executable", Status: "error", Detail: err.Error()})
	} else {
		report.Executable = executable
		info, statErr := os.Stat(executable)
		if statErr != nil || info.IsDir() {
			report.Ready = false
			report.Checks = append(report.Checks, doctorCheck{Name: "executable", Status: "error", Detail: "installed binary is unavailable"})
		} else {
			report.Checks = append(report.Checks, doctorCheck{Name: "executable", Status: "ok", Detail: executable})
		}
	}
	if _, err := x509.SystemCertPool(); err != nil {
		report.Ready = false
		report.Checks = append(report.Checks, doctorCheck{Name: "TLS roots", Status: "error", Detail: err.Error(), Remedy: "install the operating-system CA certificate bundle"})
	} else {
		report.Checks = append(report.Checks, doctorCheck{Name: "TLS roots", Status: "ok", Detail: "system certificate pool available"})
	}
	switch runtime.GOOS {
	case "windows":
		report.Checks = append(report.Checks, doctorCheck{Name: "keyring", Status: "ok", Detail: "Windows Credential Manager backend"})
	case "darwin":
		report.Checks = append(report.Checks, doctorCheck{Name: "keyring", Status: "ok", Detail: "macOS Keychain backend"})
	case "linux":
		check := doctorCheck{Name: "keyring", Status: "ok", Detail: "Secret Service backend"}
		if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
			check.Status = "warn"
			check.Detail = "Secret Service needs a desktop session or DBUS_SESSION_BUS_ADDRESS"
			check.Remedy = "run MailSplice in a desktop keyring session (GNOME Keyring, KWallet, or another Secret Service provider)"
		}
		report.Checks = append(report.Checks, check)
	default:
		report.Ready = false
		report.Checks = append(report.Checks, doctorCheck{Name: "keyring", Status: "error", Detail: "unsupported operating system"})
	}
	for _, entry := range []struct{ name, path string }{{"config directory", filepath.Dir(report.ConfigPath)}, {"state directory", report.StateDir}} {
		name, path := entry.name, entry.path
		parent := path
		for {
			if _, err := os.Stat(parent); err == nil {
				report.Checks = append(report.Checks, doctorCheck{Name: name, Status: "ok", Detail: path})
				break
			}
			next := filepath.Dir(parent)
			if next == parent {
				report.Ready = false
				report.Checks = append(report.Checks, doctorCheck{Name: name, Status: "error", Detail: path})
				break
			}
			parent = next
		}
	}
	if !installOnly {
		if _, err := os.Stat(report.ConfigPath); err == nil {
			report.Checks = append(report.Checks, doctorCheck{Name: "mail accounts", Status: "ok", Detail: report.ConfigPath})
		} else {
			report.Checks = append(report.Checks, doctorCheck{Name: "mail accounts", Status: "warn", Detail: "no account configuration yet", Remedy: "run mailsplice account add"})
		}
		if _, err := policy.Load(report.PolicyPath); err != nil {
			report.Ready = false
			report.Checks = append(report.Checks, doctorCheck{Name: "policy", Status: "error", Detail: err.Error(), Remedy: "run mailsplice policy init --force after reviewing the invalid file"})
		} else {
			report.Checks = append(report.Checks, doctorCheck{Name: "policy", Status: "ok", Detail: "agent-safe policy is valid"})
		}
	}
	return report
}
