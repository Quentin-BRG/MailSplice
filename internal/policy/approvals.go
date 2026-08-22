package policy

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Quentin-BRG/MailSplice/internal/paths"
)

var (
	ErrDenied               = errors.New("operation denied by policy")
	ErrConfirmationRequired = errors.New("operation requires human confirmation")
	ErrApprovalNotFound     = errors.New("approval not found")
	ErrApprovalInvalid      = errors.New("approval is invalid")
)

type Request struct {
	Action  Action `json:"action"`
	Account string `json:"account,omitempty"`
	Payload any    `json:"payload,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type Approval struct {
	ID          string          `json:"id"`
	Action      Action          `json:"action"`
	Account     string          `json:"account,omitempty"`
	PayloadHash string          `json:"payload_hash"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	Summary     string          `json:"summary,omitempty"`
	State       string          `json:"state"`
	CreatedAt   time.Time       `json:"created_at"`
	ExpiresAt   time.Time       `json:"expires_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type AuditEntry struct {
	ID          string    `json:"id"`
	Time        time.Time `json:"time"`
	Action      Action    `json:"action"`
	Account     string    `json:"account,omitempty"`
	Decision    Decision  `json:"decision"`
	Outcome     string    `json:"outcome"`
	ApprovalID  string    `json:"approval_id,omitempty"`
	PayloadHash string    `json:"payload_hash,omitempty"`
	Error       string    `json:"error,omitempty"`
}

type ConfirmationError struct{ Approval Approval }

func (e *ConfirmationError) Error() string {
	return fmt.Sprintf("%s: %s", ErrConfirmationRequired, e.Approval.ID)
}
func (e *ConfirmationError) Unwrap() error { return ErrConfirmationRequired }

type DeniedError struct {
	Action  Action
	Account string
}

func (e *DeniedError) Error() string {
	return fmt.Sprintf("%s: %s on account %s", ErrDenied, e.Action, e.Account)
}
func (e *DeniedError) Unwrap() error { return ErrDenied }

type Store struct {
	ApprovalsPath string
	AuditPath     string
	TTL           time.Duration
}

func NewStore(approvalsPath, auditPath string) *Store {
	if strings.TrimSpace(approvalsPath) == "" {
		approvalsPath = paths.ApprovalsFile()
	}
	if strings.TrimSpace(auditPath) == "" {
		auditPath = paths.AuditFile()
	}
	return &Store{ApprovalsPath: approvalsPath, AuditPath: auditPath, TTL: 15 * time.Minute}
}

func CanonicalPayload(request Request) ([]byte, string, error) {
	envelope := struct {
		Action  Action `json:"action"`
		Account string `json:"account,omitempty"`
		Payload any    `json:"payload,omitempty"`
	}{request.Action, strings.TrimSpace(request.Account), request.Payload}
	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, "", fmt.Errorf("canonicalize approval payload: %w", err)
	}
	hash := sha256.Sum256(data)
	return data, hex.EncodeToString(hash[:]), nil
}

func (s *Store) Create(request Request) (Approval, error) {
	payload, hash, err := CanonicalPayload(request)
	if err != nil {
		return Approval{}, err
	}
	now := time.Now().UTC()
	record := Approval{
		ID: newID("approval"), Action: request.Action, Account: strings.TrimSpace(request.Account),
		PayloadHash: hash, Payload: payload, Summary: strings.TrimSpace(request.Summary), State: "pending",
		CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(s.TTL),
	}
	if err := s.appendApproval(record); err != nil {
		return Approval{}, err
	}
	return record, nil
}

func (s *Store) List() ([]Approval, error) {
	records, err := readJSONL[Approval](s.ApprovalsPath)
	if err != nil {
		return nil, err
	}
	latest := map[string]Approval{}
	for _, record := range records {
		latest[record.ID] = record
	}
	result := make([]Approval, 0, len(latest))
	for _, record := range latest {
		if record.State == "pending" && time.Now().UTC().After(record.ExpiresAt) {
			record.State = "expired"
		}
		result = append(result, record)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	return result, nil
}

func (s *Store) Find(id string) (Approval, error) {
	records, err := s.List()
	if err != nil {
		return Approval{}, err
	}
	for _, record := range records {
		if record.ID == strings.TrimSpace(id) {
			return record, nil
		}
	}
	return Approval{}, fmt.Errorf("%w: %s", ErrApprovalNotFound, id)
}

func (s *Store) Approve(id string) (Approval, error) { return s.transition(id, "approved") }
func (s *Store) Deny(id string) (Approval, error)    { return s.transition(id, "denied") }

func (s *Store) transition(id, state string) (Approval, error) {
	var result Approval
	err := s.withLock(func() error {
		current, err := s.Find(id)
		if err != nil {
			return err
		}
		if current.State != "pending" {
			return fmt.Errorf("%w: %s is %s", ErrApprovalInvalid, id, current.State)
		}
		if time.Now().UTC().After(current.ExpiresAt) {
			return fmt.Errorf("%w: %s expired", ErrApprovalInvalid, id)
		}
		current.State = state
		current.UpdatedAt = time.Now().UTC()
		if err := s.appendApprovalUnlocked(current); err != nil {
			return err
		}
		result = current
		return nil
	})
	return result, err
}

// Consume atomically validates an approval against the exact request payload and
// marks it used before the network mutation begins.
func (s *Store) Consume(id string, request Request) (Approval, error) {
	_, hash, err := CanonicalPayload(request)
	if err != nil {
		return Approval{}, err
	}
	var result Approval
	err = s.withLock(func() error {
		current, err := s.Find(id)
		if err != nil {
			return err
		}
		if current.State != "approved" {
			return fmt.Errorf("%w: %s is %s", ErrApprovalInvalid, id, current.State)
		}
		if time.Now().UTC().After(current.ExpiresAt) {
			return fmt.Errorf("%w: %s expired", ErrApprovalInvalid, id)
		}
		if current.Action != request.Action || current.Account != strings.TrimSpace(request.Account) || current.PayloadHash != hash {
			return fmt.Errorf("%w: payload hash does not match %s", ErrApprovalInvalid, id)
		}
		current.State = "consumed"
		current.UpdatedAt = time.Now().UTC()
		if err := s.appendApprovalUnlocked(current); err != nil {
			return err
		}
		result = current
		return nil
	})
	return result, err
}

func (s *Store) AppendAudit(entry AuditEntry) error {
	if entry.ID == "" {
		entry.ID = newID("audit")
	}
	if entry.Time.IsZero() {
		entry.Time = time.Now().UTC()
	}
	return appendJSONL(s.AuditPath, entry)
}

func (s *Store) appendApproval(record Approval) error {
	return s.withLock(func() error { return s.appendApprovalUnlocked(record) })
}

func (s *Store) appendApprovalUnlocked(record Approval) error {
	return appendJSONL(s.ApprovalsPath, record)
}

func (s *Store) withLock(fn func() error) error {
	lockPath := s.ApprovalsPath + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return err
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = file.Close()
			defer os.Remove(lockPath)
			return fn()
		}
		if !os.IsExist(err) || time.Now().After(deadline) {
			return fmt.Errorf("lock approvals store: %w", err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func appendJSONL(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := json.NewEncoder(file).Encode(value); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

func readJSONL[T any](path string) ([]T, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []T{}, nil
		}
		return nil, err
	}
	defer file.Close()
	var result []T
	scanner := bufio.NewScanner(file)
	buffer := make([]byte, 64*1024)
	scanner.Buffer(buffer, 16*1024*1024)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var value T
		if err := json.Unmarshal(scanner.Bytes(), &value); err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, scanner.Err()
}

func newID(prefix string) string {
	var value [12]byte
	if _, err := rand.Read(value[:]); err == nil {
		return prefix + "_" + hex.EncodeToString(value[:])
	}
	return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
}
