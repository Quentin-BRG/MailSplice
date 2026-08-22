# Development

MailSplice is a Go module. The supported toolchain version is declared in
`go.mod`.

```bash
go test ./...
go vet ./...
test -z "$(gofmt -l .)"
go build ./cmd/mailsplice
```

The test suite runs on Windows and Linux in CI. Tests must close SQLite stores;
Windows correctly refuses to delete an open database file. Platform permission
assertions should account for Windows ACL semantics rather than assuming POSIX
mode bits.

## Package boundaries

- `cmd` owns CLI orchestration, policy invocation and output formatting.
- `pkg/driver` owns protocol I/O and provider-neutral capabilities.
- `pkg/parser` owns deterministic inbound normalization.
- `pkg/composer` owns outbound MIME creation.
- `internal/index` owns SQLite/FTS persistence.
- `internal/policy` owns strict evaluation, approvals and audit records.
- `internal/secrets` owns keyring references and access.
- `pkg/schema` owns public JSON/YAML structures.

New mailbox mutations must define a policy action and call the central gate before
network I/O. Confirmation-gated payloads must include every value that changes the
effect of the action. New email-derived outputs must carry the trust boundary and
account-qualified identity.

## Contract fixtures

Parser goldens live in `testdata/golden`; command snapshots live in
`cmd/testdata/snapshots`. Intentional schema changes can refresh them with:

```bash
MAILSPLICE_UPDATE_GOLDEN=1 go test ./pkg/parser ./cmd -run 'Snapshot|Parse'
```

Review the diff rather than accepting generated files blindly.

## Releases

Tags matching `v*` run formatting, vet, the full test suite and cross-platform
builds before publication. Six archives are required: Windows, macOS and Linux,
each for AMD64 and ARM64. Publication creates `SHA256SUMS` only after every asset
exists. Linux and Windows packages run `doctor --install` in CI.

Release binaries currently have no code signature. Do not add signing claims to
the README until the workflow actually signs and verifies the artifacts.

## Provenance

Read `UPSTREAM.md` before rebasing or importing upstream work. Preserve Apache-2.0
attribution and regenerate `THIRD_PARTY_NOTICES.md` whenever runtime module
dependencies change.
