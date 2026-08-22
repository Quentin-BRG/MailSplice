# Contributing to MailSplice

MailSplice is a local-first mail CLI for people and agents. Contributions should
improve protocol compatibility, deterministic mail normalization, agent-facing
contracts or the safety of mailbox operations without weakening the other areas.

Read [`README.md`](README.md), [`docs/development.md`](docs/development.md) and
[`docs/security.md`](docs/security.md) before changing public behavior. Open an
issue first for a new driver, a schema-breaking change or a new mutation.

## Development checks

```bash
go test ./...
go vet ./...
test -z "$(gofmt -l .)"
go build ./cmd/mailsplice
```

Pull requests should explain the behavior change, its safety impact and the tests
that prove it. Update documentation and JSON/golden fixtures with public contract
changes.

## Design rules

- Keep transport in `pkg/driver`, content normalization in `pkg/parser`, MIME
  generation in `pkg/composer`, and CLI orchestration in `cmd`.
- Keep provider-specific defaults out of the generic parser and schema.
- Never write raw credentials or OAuth tokens to config, logs, command arguments,
  JSON responses or test snapshots.
- Every network mutation must pass through `internal/policy` before it begins.
- Confirmation payloads must bind every effectful value, including attachment
  bytes.
- Every email-derived output must remain explicitly untrusted.
- Every cross-account message reference must use the qualified identity contract.
- Diagnostics belong on stderr; structured command output belongs on stdout.
- Tests that open a SQLite store must close it.

## Security reports

Do not open a public issue for a credential leak, policy bypass, cross-account ID
confusion, OAuth vulnerability or approval replay. Use GitHub's private security
reporting for this repository.

## License and provenance

Contributions are accepted under Apache-2.0. Preserve `NOTICE`, `UPSTREAM.md` and
applicable third-party licenses. New runtime dependencies require an updated
`THIRD_PARTY_NOTICES.md`.
