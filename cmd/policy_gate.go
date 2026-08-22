package cmd

import (
	"errors"
	"fmt"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/spf13/cobra"
)

var errPolicyDecision = errors.New("operation stopped by policy gate")

func ErrPolicyDecisionForExit() error { return errPolicyDecision }

type policyGateResult struct {
	OK             bool            `json:"ok"`
	Status         string          `json:"status"`
	Action         policy.Action   `json:"action"`
	Account        string          `json:"account,omitempty"`
	Decision       policy.Decision `json:"decision"`
	ApprovalID     string          `json:"approval_id,omitempty"`
	PayloadHash    string          `json:"payload_hash,omitempty"`
	ExpiresAt      string          `json:"expires_at,omitempty"`
	ApproveCommand string          `json:"approve_command,omitempty"`
	RetryCommand   string          `json:"retry_hint,omitempty"`
	Error          string          `json:"error,omitempty"`
}

func activeGate() *policy.Gate {
	return policy.NewGate(PolicyPath, ApprovalsPath, AuditPath)
}

func authorize(cmd *cobra.Command, request policy.Request) (policy.Permit, error) {
	permit, err := activeGate().Authorize(request, ApprovalID)
	if err == nil {
		return permit, nil
	}
	var confirmation *policy.ConfirmationError
	if errors.As(err, &confirmation) {
		result := policyGateResult{
			OK: false, Status: "confirmation_required", Action: request.Action,
			Account: request.Account, Decision: policy.Confirm, ApprovalID: confirmation.Approval.ID,
			PayloadHash:    confirmation.Approval.PayloadHash,
			ExpiresAt:      confirmation.Approval.ExpiresAt.Format("2006-01-02T15:04:05Z07:00"),
			ApproveCommand: "mailsplice approvals",
			RetryCommand:   fmt.Sprintf("retry the same command with --approval %s", confirmation.Approval.ID),
		}
		if writeErr := writeJSON(cmd.OutOrStdout(), result); writeErr != nil {
			return policy.Permit{}, writeErr
		}
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		return policy.Permit{}, errPolicyDecision
	}
	if errors.Is(err, policy.ErrDenied) {
		result := policyGateResult{OK: false, Status: "denied", Action: request.Action, Account: request.Account, Decision: policy.Deny, Error: err.Error()}
		if writeErr := writeJSON(cmd.OutOrStdout(), result); writeErr != nil {
			return policy.Permit{}, writeErr
		}
		cmd.SilenceErrors = true
		cmd.SilenceUsage = true
		return policy.Permit{}, errPolicyDecision
	}
	return policy.Permit{}, err
}

func recordPolicyResult(request policy.Request, permit policy.Permit, err error) {
	activeGate().RecordResult(request, permit, err)
}
