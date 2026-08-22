# Upstream and fork history

MailSplice began as a fork of
[`nonozone/MailCli`](https://github.com/nonozone/MailCli), an Apache-2.0
project. The fork point used for the MailSplice redesign is upstream commit
`7a37d4f0820c18164d1aaa86d718282b72086155`.

The original commit history remains part of this Git repository. The `upstream`
remote should continue to point to `https://github.com/nonozone/MailCli.git` so
future maintainers can inspect provenance and selectively evaluate upstream
changes.

MailSplice is an independent derivative work, not an official MailCli release.
The major differences include:

- the MailSplice name, command, module path and public contracts;
- operating-system keyring storage instead of plaintext credentials;
- Gmail OAuth 2.0 and generic IMAP/SMTP XOAUTH2 runtime support;
- a central `allow` / `confirm` / `deny` policy for every mailbox action;
- exact, expiring, one-use approvals and append-only audit records;
- account-qualified IDs and explicit untrusted-email boundaries for agents;
- a unified local multi-account inbox and SQLite/FTS index;
- terminal policy and approval interfaces;
- removal of MCP and the local web panel from the product surface;
- cross-platform packaging, checksums and installation diagnostics.

## License obligations

The complete Apache-2.0 text is in [`LICENSE`](LICENSE). Redistributors should
preserve that file, [`NOTICE`](NOTICE), this provenance record and the applicable
third-party notices. Source files remain traceable through Git history; generated
release archives include the attribution files alongside the binary.

No compatibility, endorsement or trademark relationship with the upstream
project is implied by the fork.
