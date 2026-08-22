package secrets

import (
	"errors"
	"testing"
)

type memoryBackend struct{ values map[string]string }

func (m *memoryBackend) Get(_, key string) (string, error) {
	value, ok := m.values[key]
	if !ok {
		return "", errors.New("not found")
	}
	return value, nil
}
func (m *memoryBackend) Set(_, key, value string) error { m.values[key] = value; return nil }
func (m *memoryBackend) Delete(_, key string) error     { delete(m.values, key); return nil }

func TestAccountRefRoundTrip(t *testing.T) {
	backend := &memoryBackend{values: map[string]string{}}
	restore := SetBackend(backend)
	defer restore()

	ref, err := AccountRef("work", "imap-password")
	if err != nil {
		t.Fatal(err)
	}
	if ref != "keyring:accounts/work/imap-password" {
		t.Fatalf("unexpected ref: %s", ref)
	}
	if err := Set(ref, "secret"); err != nil {
		t.Fatal(err)
	}
	got, err := Get(ref)
	if err != nil || got != "secret" {
		t.Fatalf("Get() = %q, %v", got, err)
	}
}

func TestKeyRejectsMalformedReferences(t *testing.T) {
	for _, ref := range []string{"password", "keyring:work/password", "keyring:accounts/../password"} {
		if _, err := Key(ref); err == nil {
			t.Fatalf("expected %q to fail", ref)
		}
	}
}
