// Package secrets stores MailSplice credentials in the operating-system keyring.
// Configuration files only contain opaque keyring references.
package secrets

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	keyring "github.com/zalando/go-keyring"
)

const (
	Service = "MailSplice"
	Prefix  = "keyring:"
)

var (
	ErrNotFound       = errors.New("secret not found")
	ErrInvalidRef     = errors.New("invalid secret reference")
	validComponent    = regexp.MustCompile(`^[A-Za-z0-9._@+-]+$`)
	defaultBackend IO = osBackend{}
)

// IO is the small keyring surface used by MailSplice. It is injectable in tests.
type IO interface {
	Get(service, key string) (string, error)
	Set(service, key, value string) error
	Delete(service, key string) error
}

type osBackend struct{}

func (osBackend) Get(service, key string) (string, error) { return keyring.Get(service, key) }
func (osBackend) Set(service, key, value string) error    { return keyring.Set(service, key, value) }
func (osBackend) Delete(service, key string) error        { return keyring.Delete(service, key) }

// SetBackend replaces the backend for the duration of a test and returns a restore function.
func SetBackend(backend IO) func() {
	previous := defaultBackend
	defaultBackend = backend
	return func() { defaultBackend = previous }
}

// AccountRef builds a stable keyring reference for one account credential.
func AccountRef(account, kind string) (string, error) {
	account = strings.TrimSpace(account)
	kind = strings.TrimSpace(kind)
	if !validPart(account) || !validPart(kind) {
		return "", fmt.Errorf("%w: account and kind must use letters, digits, '.', '_', '@', '+', or '-'", ErrInvalidRef)
	}
	return Prefix + "accounts/" + account + "/" + kind, nil
}

// Key validates a keyring reference and returns its opaque keyring key.
func Key(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if !strings.HasPrefix(ref, Prefix) {
		return "", fmt.Errorf("%w: expected %q prefix", ErrInvalidRef, Prefix)
	}
	key := strings.TrimPrefix(ref, Prefix)
	parts := strings.Split(key, "/")
	if len(parts) != 3 || parts[0] != "accounts" || !validPart(parts[1]) || !validPart(parts[2]) {
		return "", fmt.Errorf("%w: expected keyring:accounts/<account>/<kind>", ErrInvalidRef)
	}
	return key, nil
}

func validPart(value string) bool {
	return value != "." && value != ".." && validComponent.MatchString(value)
}

func Get(ref string) (string, error) {
	key, err := Key(ref)
	if err != nil {
		return "", err
	}
	value, err := defaultBackend.Get(Service, key)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return "", fmt.Errorf("%w: %s", ErrNotFound, ref)
		}
		return "", fmt.Errorf("read %s from system keyring: %w", ref, err)
	}
	return value, nil
}

func Set(ref, value string) error {
	key, err := Key(ref)
	if err != nil {
		return err
	}
	if value == "" {
		return errors.New("secret value is empty")
	}
	if err := defaultBackend.Set(Service, key, value); err != nil {
		return fmt.Errorf("write %s to system keyring: %w", ref, err)
	}
	return nil
}

func Delete(ref string) error {
	key, err := Key(ref)
	if err != nil {
		return err
	}
	if err := defaultBackend.Delete(Service, key); err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return fmt.Errorf("%w: %s", ErrNotFound, ref)
		}
		return fmt.Errorf("delete %s from system keyring: %w", ref, err)
	}
	return nil
}

// Resolve supports keyring references and legacy environment references. Raw
// values are returned for backwards compatibility but should not be written by
// current MailSplice commands.
func Resolve(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	switch {
	case ref == "":
		return "", nil
	case strings.HasPrefix(ref, Prefix):
		return Get(ref)
	case strings.HasPrefix(ref, "env:"):
		name := strings.TrimSpace(strings.TrimPrefix(ref, "env:"))
		if name == "" {
			return "", fmt.Errorf("%w: empty environment variable", ErrInvalidRef)
		}
		value, ok := os.LookupEnv(name)
		if !ok || value == "" {
			return "", fmt.Errorf("environment variable %s is empty", name)
		}
		return value, nil
	case strings.HasPrefix(ref, "${") && strings.HasSuffix(ref, "}"):
		name := strings.TrimSuffix(strings.TrimPrefix(ref, "${"), "}")
		value, ok := os.LookupEnv(name)
		if !ok || value == "" {
			return "", fmt.Errorf("environment variable %s is empty", name)
		}
		return value, nil
	default:
		return os.ExpandEnv(ref), nil
	}
}
