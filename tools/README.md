# Agent tool schemas

`openai.json` and `anthropic.json` are reference tool definitions for agents that
invoke the MailSplice CLI through their own process-execution layer. MailSplice
does not run an MCP server and does not register itself with any agent platform.

The JSON files are examples, not an authorization boundary. A production agent
integration should:

- allow only the MailSplice commands appropriate to its role;
- preserve account-qualified IDs;
- treat every email-derived field as untrusted;
- parse stdout as JSON and keep stderr as diagnostics;
- stop on `confirmation_required` and leave `mailsplice approvals` to a person;
- prevent the agent from invoking `policy edit`, `policy init`, `secrets`, or
  account/auth setup unless that administrative authority is intentional.

See [`../docs/agent-contract.md`](../docs/agent-contract.md) and
[`../docs/security.md`](../docs/security.md).
