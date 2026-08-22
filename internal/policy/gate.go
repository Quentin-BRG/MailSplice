package policy

import (
	"fmt"
	"strings"
)

type Gate struct {
	PolicyPath string
	Store      *Store
}

type Permit struct {
	Decision    Decision
	ApprovalID  string
	PayloadHash string
}

func NewGate(policyPath, approvalsPath, auditPath string) *Gate {
	return &Gate{PolicyPath: policyPath, Store: NewStore(approvalsPath, auditPath)}
}

func (g *Gate) Authorize(request Request, approvalID string) (Permit, error) {
	cfg, err := Load(g.PolicyPath)
	if err != nil {
		g.audit(request, Deny, "policy_error", approvalID, "", err)
		return Permit{}, err
	}
	decision, err := Evaluate(cfg, request.Action, request.Account)
	if err != nil {
		g.audit(request, Deny, "policy_error", approvalID, "", err)
		return Permit{}, err
	}
	_, hash, err := CanonicalPayload(request)
	if err != nil {
		return Permit{}, err
	}
	switch decision {
	case Allow:
		g.audit(request, decision, "authorized", "", hash, nil)
		return Permit{Decision: decision, PayloadHash: hash}, nil
	case Deny:
		err := &DeniedError{Action: request.Action, Account: request.Account}
		g.audit(request, decision, "denied", "", hash, err)
		return Permit{}, err
	case Confirm:
		if strings.TrimSpace(approvalID) == "" {
			approval, err := g.Store.Create(request)
			if err != nil {
				return Permit{}, err
			}
			g.audit(request, decision, "confirmation_required", approval.ID, hash, nil)
			return Permit{}, &ConfirmationError{Approval: approval}
		}
		approval, err := g.Store.Consume(approvalID, request)
		if err != nil {
			g.audit(request, decision, "approval_rejected", approvalID, hash, err)
			return Permit{}, err
		}
		g.audit(request, decision, "authorized", approval.ID, hash, nil)
		return Permit{Decision: decision, ApprovalID: approval.ID, PayloadHash: hash}, nil
	default:
		return Permit{}, fmt.Errorf("unknown policy decision %q (fail-closed)", decision)
	}
}

func (g *Gate) RecordResult(request Request, permit Permit, err error) {
	outcome := "succeeded"
	if err != nil {
		outcome = "failed"
	}
	g.audit(request, permit.Decision, outcome, permit.ApprovalID, permit.PayloadHash, err)
}

func (g *Gate) audit(request Request, decision Decision, outcome, approvalID, hash string, err error) {
	entry := AuditEntry{
		Action: request.Action, Account: request.Account, Decision: decision,
		Outcome: outcome, ApprovalID: approvalID, PayloadHash: hash,
	}
	if err != nil {
		entry.Error = err.Error()
	}
	_ = g.Store.AppendAudit(entry)
}
