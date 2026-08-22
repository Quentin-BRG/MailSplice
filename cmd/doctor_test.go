package cmd

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestDoctorInstallJSONIsReady(t *testing.T) {
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"doctor", "--install", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("doctor --install: %v\n%s", err, out.String())
	}
	var report doctorReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v\n%s", err, out.String())
	}
	if !report.Ready || report.Executable == "" || report.ConfigPath == "" || report.StateDir == "" {
		t.Fatalf("incomplete doctor report: %+v", report)
	}
}
