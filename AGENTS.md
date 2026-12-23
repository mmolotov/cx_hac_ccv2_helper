# AGENTS.md

Instructions for coding agents working in this repository: the rules, and what a single file does not show. Commands
and flags are described in `README.adoc` and `hac <command> --help`.

## Commands

```bash
make build      # bin/hac with version from git describe
make test       # go test ./...
make check      # vet + golangci-lint (.golangci.yml) + tests — run before finishing a change
make cover      # coverage summary
```

To try the working tree on a real HAC: `.agents/scripts/mcp-call.py <server> '[["uptime", {"environment": "d1"}]]'`.
It builds `hac` and runs it as the MCP server that is registered in Claude Code as `<server>`; read-only tools, no
production.

CI (`.github/workflows/ci.yml`) runs vet, `go test -race`, golangci-lint and govulncheck on push/PR and weekly.
Tag `v*` → GoReleaser (`.github/workflows/release.yml`, `.goreleaser.yaml`) publishes binaries.
Dependabot: `.github/dependabot.yml`.

## Agent harness

All agents share this file, the skills in `.agents/skills/` and the hook scripts in `.agents/hooks/`: change those.
The files of a single agent only connect them:

| Agent | Connected by |
|-------|--------------|
| Claude Code | `CLAUDE.md` (imports this file), `.claude/skills/` (a symlink per skill), `.claude/settings.json` (hooks, permissions) |
| Codex | `.codex/hooks.json`, `.codex/rules/hac.rules` (permissions); finds this file and the skills itself |
| Gemini CLI | `.gemini/settings.json` (this file, hooks); finds the skills itself |

- `check.sh`, before the agent stops: if the Go code, the README or `.agents/` changed, formats the code and runs
  `make check`; a failure sends the agent back to work
- `deny-secrets.sh`, before a shell command or a read: blocks the hac config (Claude Code: deny rules instead)

An agent without these hooks runs `make check` itself before it finishes. Permissions have no shared format: change
`.claude/settings.json` and `.codex/rules/hac.rules` together. Gemini CLI asks before every shell command; do not
list commands in its `tools.allowed`, that denies all the others.

Keep this file short: every agent reads it in every session, and what repeats the code goes out of date.

## Safety

- **Public repository:** no customer names, real hosts, node names, build versions or e-mails in code, tests, docs,
  commit messages and PR texts. `.agents/git-hooks/pre-push` refuses commits with a word from
  `.git/info/private-words` (once per clone: `git config core.hooksPath .agents/git-hooks`); it does not see PR texts.
- **Secrets:** config lives in `~/.config/hac/` (or `HAC_HELPER_CONFIG_DIR`). A legacy `./.config/`
  in the working directory is still used if present. It holds `credentials.enc` and `sessions/*.json`
  (live portal cookies). Never read, print or copy these; the harness blocks it.
  `HAC_VAULT_PASSWORD_CMD` (a shell command printing the master password) replaces the vault prompt.
  `prop get` prints the values of secrets too, only `hac mcp` hides them: do not read such keys, nor use a mask that
  can match them.
- **State-changing commands:** `groovy --commit`, `prop set`, `loglevel`, `cache clear`, `auth`, `credentials`,
  `config setup/refresh/remove` hit real environments or change local data — ask before running. Environments `p*` are production:
  the state-changing ones prompt for confirmation there, which fails without a TTY — add `--yes` only after
  the user approved that exact command.
  Read-only commands (`flexsearch`, `count`, `enumcodes`, `cronjobs`, `uptime`, `prop get`, `config list`) are pre-allowed.
- **Injection:** never `Sprintf` user input into FlexibleSearch/Groovy. Use `cmd/escape.go`:
  `escapeSQLString`, `groovyQuote`, `validateTypeCode`, `validateLocale`.

## Architecture

Go CLI (Cobra). It learns the environments and nodes from the Cloud Portal, `portal.commerce.ondemand.com`, where it
logs in like a browser (IAS OAuth2 SSO with 2FA, no API keys), and works through the pages and endpoints of HAC.

```
cmd/                   a file per command, and
  run_hac.go           the targets of every HAC command: runOnHAC() on all nodes, newHACClient() on one aspect
  flexsearch.go        also the output of every query command: -f/-o/--sep, table, CSV, JSON
  config_refresh.go    also the only portal login: portalSession(), portalRelogin()
  credentials_sap.go   also setSAPPassword(): a password belongs to the S-user, so to every subscription using it
  mcp.go               hac mcp: the tools, the confirmation through the client (elicitation), the instructions
  escape.go            escaping and validation of user input
internal/config/       project YAML, config directory, aspect aliases, vault
internal/hac/          client.go: login, post()/postJSON(); a file per endpoint; manager.go: targets, logins, calls
internal/portal/       auth.go: login with 2FA; api.go: portal API v1 and v2; session.go: cached cookies
internal/ui/           prompts on the terminal, also when stdin is piped
```

### Easy to get wrong

- A wrong `-p/-s/-e/-a/--node` fails before any question (`selectAspects`), and the question about production comes
  before the vault password. Keep that order.
- An environment missing in the config is normal: an S-user may have access to some only (`environmentOf`).
- HAC credentials are those of the environment, else the default of the subscription (`ResolveHACCreds`).
- Node names (`Routes`) come from the last `config refresh`, and every deployment renames the nodes. The balancer then
  picks one itself and names it in the ROUTE cookie, so `runOnHACTo` runs once per node that answered and warns. An
  explicit `--node` must match.
- `ExecuteAll` logs in to all nodes at once but calls them one by one: a script that commits must not run on two nodes
  at a time.
- Commands have no aliases: the permission rules of the agents match on the names.

### Output convention

stdout carries only data (query results, script output, `key = value`); everything else — pterm messages,
spinners, prompts — goes to stderr. Print data with `fmt` to stdout, never with `pterm`. In multi-target commands print
to the `out` writer that `runOnHAC` passes: with several targets it prefixes every line with `[replica]`, so output
saved to a file still says which node it came from.
Under `hac mcp` there is no terminal and pterm output is off: anything the agent has to know (a skipped node, a newer
deployment) must be returned as a warning or an error (`runOnHACTo`, `deployedResult`), not printed.

### Adding a HAC command

Follow the `new-hac-command` skill (`.agents/skills/new-hac-command/SKILL.md`): the full checklist lives there.

### Adding a portal API call

Add a method to `*PortalClient` in `internal/portal/api.go`. Use `apiGet()`: it returns `ErrSessionExpired` when the
portal answers with HTML. Get a client with `portalSession()`, on `ErrSessionExpired` call `portalRelogin()` once and
retry, and finish with `keepPortalSession()`, which renews the cached session (see `deployed.go`).
The v2 paths follow the Cloud Portal management API spec (`commerce-cloud-management-api-v2.yaml`, e.g. in the
SAP Commerce IntelliJ plugin repo), served on `portal.commerce.ondemand.com` with the session cookies.
