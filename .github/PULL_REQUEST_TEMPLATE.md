## Summary

Describe the change in 2-5 sentences.

## Checklist

- [ ] Scope is focused and intentional
- [ ] Tests were added or updated where behavior changed
- [ ] `go test ./...` passes locally
- [ ] `go build ./cmd/mailsplice` passes locally
- [ ] Go examples and demo artifacts were updated when touched
- [ ] User-facing docs were updated when contracts or workflows changed
- [ ] Security/policy implications were reviewed for new mailbox actions
- [ ] Runtime dependency notices were regenerated when dependencies changed

## Verification

List the commands you ran.

## Contract impact

State whether this changes:

- `StandardMessage`
- `DraftMessage`
- `ReplyDraft`
- `SendResult`
- CLI output shape
- policy actions or approval payloads
- account-qualified identity or trust metadata

If not, say `none`.
