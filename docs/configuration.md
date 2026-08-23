# Configuration

Run `mailsplice doctor --json` to obtain the exact platform paths. By default,
`config.yaml` and `policy.yaml` live in the user configuration directory; the
SQLite index, approvals, audit and operation logs live in the user state
directory. `MAILSPLICE_CONFIG_DIR` and `MAILSPLICE_STATE_DIR` override them.

## Account shape

```yaml
current_account: work
accounts:
  - name: work
    provider: generic-imap
    driver: imap
    email: user@example.com
    auth_method: password
    host: imap.example.com
    port: 993
    username: domain\mail-user
    secret_ref: keyring:accounts/work/imap-password
    tls: true
    mailbox: INBOX
    archive_mailbox: Archive
    trash_mailbox: Trash
    sent_mailbox: Sent
    drafts_mailbox: Drafts
    smtp_host: smtp.example.com
    smtp_port: 587
    smtp_username: domain\mail-user
    smtp_secret_ref: keyring:accounts/work/imap-password
    smtp_tls: true
```

`driver: imap` is the generic network driver. `driver: dir` reads local `.eml`
fixtures and `driver: stub` is for tests. Relative `path` values on directory
accounts resolve relative to `config.yaml`.

`email` is the mailbox address used as the default sender. `username` and
`smtp_username` are transport login identifiers and may differ from that address.

Only the selected account's secrets are resolved. A missing keyring entry for one
account cannot block unrelated accounts.

## Keyring references

References have the form `keyring:accounts/<account>/<kind>`. Supported kinds:

- `imap-password`
- `smtp-password`
- `oauth-client-secret`
- `oauth-refresh-token`
- `oauth-access-token`

Use `mailsplice secrets set`, `status`, and `delete`. Secret values are read from
a masked terminal prompt or from stdin only when `--stdin` is explicit. Legacy
`${ENV_NAME}` references remain readable for migration but current setup commands
prefer the keyring.

## Authentication

Password, app-password and mailbox authorization-code accounts use the password
fields above. In each case, the stored value should be the provider-specific mail
credential, never a general account password when the provider forbids it.

OAuth runtime configuration is provider-neutral:

```yaml
auth_method: oauth2
oauth_client_id: desktop-client-id
oauth_client_secret_ref: keyring:accounts/work/oauth-client-secret
oauth_refresh_token_ref: keyring:accounts/work/oauth-refresh-token
oauth_auth_url: https://provider.example.com/oauth/authorize
oauth_token_url: https://provider.example.com/oauth/token
oauth_scopes:
  - mail-scope
```

The IMAP and SMTP driver uses SASL XOAUTH2 and refreshes access tokens through the
configured token endpoint. Password SMTP authentication negotiates PLAIN first
and falls back to LOGIN when that is the only compatible mechanism advertised
over TLS. `mailsplice auth google` provides the complete Google
Desktop OAuth onboarding flow. Other providers can populate the same generic
fields and keyring references with their provider-approved authorization flow.

With `tls: true`, IMAP port 993 uses implicit TLS and other IMAP ports negotiate
STARTTLS. With `smtp_tls: true`, SMTP port 465 uses implicit TLS and other ports
(including 587) negotiate STARTTLS. Authenticated network connections without
TLS are rejected, and TLS 1.2 or newer is required.

MailSplice bounds IMAP connection attempts to 15 seconds and network inactivity
to 60 seconds. The inactivity deadline is renewed on every read or write, so a
large message may transfer for longer while continuous progress is being made.
Silent and half-closed connections fail predictably so synchronization and watch
recovery can reconnect. IMAP IDLE is restarted every two minutes under a longer
dedicated inactivity deadline.

OAuth authorization and token endpoints must use HTTPS. The Google desktop flow
uses PKCE, a random state value, a five-minute timeout and an OS-selected loopback
port that is closed immediately after the callback.

## Folder names

Archive, trash, sent and drafts folder names are not portable across IMAP
providers. Configure them per account. `archive` and `trash` use those configured
names, with `Archive` and `Trash` only as generic fallbacks. `move` accepts an
explicit destination.
