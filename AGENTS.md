# AGENTS.md

Instructions for coding agents working in this repository.

## Commands

```bash
make build      # bin/hac with version from git describe
make test       # go test ./...
make check      # vet + golangci-lint (.golangci.yml) + tests — run before finishing a change
make cover      # coverage summary
```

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

- `gofmt.sh`, after an edit: formats the changed `.go` files, then `go vet ./...`
- `go-test.sh`, before the agent stops: `go test ./...` if Go files changed; a failure sends the agent back to work
- `deny-secrets.sh`, before a shell command or a read: blocks the hac config (Claude Code: deny rules instead)

An agent without these hooks runs `make check` itself before it finishes. Permissions have no shared format: change
`.claude/settings.json` and `.codex/rules/hac.rules` together. Gemini CLI asks before every shell command; do not
list commands in its `tools.allowed`, that denies all the others. Keep this file under 32 KiB, Codex reads no more.

## Safety

- **Secrets:** config lives in `~/.config/hac/` (or `HAC_HELPER_CONFIG_DIR`). A legacy `./.config/`
  in the working directory is still used if present. It holds `credentials.enc` and `sessions/*.json`
  (live portal cookies). Never read, print or copy these; the harness blocks it.
  `HAC_VAULT_PASSWORD_CMD` (a shell command printing the master password) replaces the vault prompt.
  `prop get` prints the values of secrets too, only `hac mcp` hides them: do not read such keys, nor use a mask that
  can match them.
- **State-changing commands:** `groovy --commit`, `prop set`, `loglevel`, `cache clear`, `auth`,
  `config setup/refresh/remove` hit real environments or delete local data — ask before running. Environments `p*` are production:
  the state-changing ones prompt for confirmation there, which fails without a TTY — add `--yes` only after
  the user approved that exact command.
  Read-only commands (`flexsearch`, `count`, `enumcodes`, `cronjobs`, `uptime`, `prop get`, `config list`) are pre-allowed.
- **Injection:** never `Sprintf` user input into FlexibleSearch/Groovy. Use `cmd/escape.go`:
  `escapeSQLString`, `groovyQuote`, `validateTypeCode`, `validateLocale`.

## Architecture

Go CLI tool (Cobra) that authenticates against `portal.commerce.ondemand.com` via **IAS OAuth2 SSO** using browser emulation — no OAuth or API keys. The HTTP client maintains a cookie jar across the multi-step redirect chain.

### File Structure

```
cmd/
  root.go             — Cobra root, global flags -p/--project, -s/--subscription (defaults from
                        HAC_PROJECT/HAC_SUBSCRIPTION, else "local"/"t1"), --debug
  defaults.go         — Shared flag defaults (defaultProject="local", defaultSubscription="t1",
                        defaultEnvironment="d1", defaultAspect="backoffice", defaultHACPath="/hac",
                        allTargets="all"), env var names, envOr()
  run_hac.go          — Shared HAC target resolution:
                          HACRunOpts struct, addHACFlags(), addWriteFlags(), runOnHAC()/runOnHACTo(w),
                          newHACClient(), resolveHACTargets(), aspectsForNode(), confirmProduction(),
                          vaultMasterPassword() ($HAC_VAULT_PASSWORD_CMD or prompt), loadVault(),
                          selectAspects() (checks -p/-s/-e/-a/--node before any prompt), environmentOf()
  completion.go       — shell completion of -p/-s/-e/-a values from project YAML
  auth.go             — auth login/logout
  config.go           — configCmd root (setup of hac itself — not SAP properties)
  config_projects.go  — config list [--creds], config remove <project> [-s] (config + vault + sessions)
  prop.go             — prop subcommand root (no aliases: keeps the ask rules of the agents exact)
  prop_get.go         — prop get <key|mask with *>... via HAC Groovy console; propGetScript(), isSecret() (hidden for
                        MCP only)
  prop_set.go         — prop set key=value... via HAC platform configstore; parseKVPairs()
  config_setup.go     — config setup wizard
  config_refresh.go   — config refresh; portalSession() (cached session or SAML login), portalRelogin();
                        refreshDoAuth(): the one SAML login (auth login, refresh, deployed), asks once for a
                        new SAP password on portal.ErrLoginRejected and saves it via setSAPPassword()
  deployed.go         — deployed [-e env...|all] [-f/-o]; deployments + builds from the portal;
                        currentDeployment()
  flexsearch.go       — flexsearch command (FlexibleSearch + SQL); checkFormat; queryOutput (-f/-o/--sep,
                        shared by flexsearch/enumcodes/cronjobs), warnIfTruncated, printQueryTable/CSV/JSON
  enumcodes.go        — enumcodes command
  groovy.go           — groovy command (script/file/dir/stdin)
  credentials.go      — credentials root (passwords only; projects are listed/removed via config)
  credentials_edit.go — credentials edit <project> [-s] [-e]; effectiveHACCreds(), setEnvHACCreds()
  credentials_sap.go  — credentials sap-password [--no-verify]; sapLogins(), setSAPPassword() (all
                        subscriptions of one S-user); used by refreshDoAuth's retry on ErrLoginRejected
  loglevel.go         — loglevel <logger>=<LEVEL>...; POST /platform/log4j/changeLevel
  cache.go            — cache clear; POST /monitoring/cache/regionCache/clear
  count.go            — count <TypeCode> [--where]; buildCountQuery(); wraps FlexSearch
  cronjobs.go         — cronjobs --cronjob|--job|--bean [--like] [-f table|csv|json] [-o file];
                          cronJobsQuery() (shared with MCP; a row per trigger), buildCronJobsCondition(); wraps FlexSearch
  uptime.go           — uptime [-f datetime|timestamp]; Groovy: getRuntimeMXBean().getStartTime() and build.version;
                          formatDuration()
  mcp.go              — hac mcp: stdio MCP server (go-sdk) for one -p/-s; tools flexsearch, groovy, cronjobs,
                        prop_get, uptime, prop_set, loglevel, deployed; mcpConfirm() asks via elicitation (multi round-trip input
                        request) before any p* HAC call, groovy commit, prop_set, loglevel; fails closed; a wrong
                        target fails before the question. mcpInstructions(): environments, VPN from the config.
                        Sets portalLoginDisabled: no OTP without a terminal, the error says to run auth login
  escape.go           — escapeSQLString, groovyQuote, validateTypeCode, validateLocale

internal/
  config/
    models.go         — Config, ProjectConfig, Subscription, Environment, Aspect,
                        CredentialsStore, ProjectCreds, SubCreds, EnvCreds
    config.go         — ConfigDirPath (env override → legacy ./.config → ~/.config/hac),
                        per-project YAML: LoadProject, SaveProject, ListProjects, Load
    aspects.go        — AspectAliases, RelevantAspects, ServiceToEndpoint,
                        ResolveAspectCodes, ResolveHACCreds, ResolveAspects
    vault.go          — AES-256-GCM + Argon2id credentials.enc
  hac/
    client.go         — HAC HTTP client: Login (Spring Security + CSRF; ErrNoHAC on 404, ErrIPFilter on 403,
                        ErrNoConnection), refreshCSRF, SetRoute;
                        post()/postJSON(): every endpoint goes through them (CSRF, debug log, status and login page → error)
    flexsearch.go     — ExecuteFlexSearch, ExecuteSQL; response key = "resultList"; error text = exception.message
    groovy.go         — ExecuteScript → ScriptResult{ExecutionResult, OutputText, StacktraceText}, Err() = message + script line
                        (Commerce 2211 sends no stack trace: a runtime error has no line there)
    configstore.go    — SetConfigProperty: POST /platform/configstore (form-encoded key/val)
    loglevel.go       — ChangeLogLevel: POST /platform/log4j/changeLevel (form-encoded)
    cache.go          — ClearRegionCache: POST /monitoring/cache/regionCache/clear
    manager.go        — Target, ResolveTargetsDirect, ResolveTargetsCCV2, DialTarget (sets the Target to the node that
                        answered: ROUTE cookie; an explicit --node must match), ExecuteAll (all logins at once, then
                        fn on the targets one by one; error = reason per target; one without HAC is a warning if
                        another one worked, for reads also one closed by its IP filter or without a connection)
  portal/
    client.go         — PortalClient: http.Client + cookiejar + TLS skip verify
    auth.go           — IAS OAuth2 SSO flow; goquery HTML parsing
    api.go            — v1: GetEnvironments, GetEnvironment, GetServices; v2 (management API schema on the
                        portal session): GetDeployments, GetBuild → BuildInfo{CommerceVersion(), Revision()};
                        ErrSessionExpired
    session.go        — SessionCache load/save at <configDir>/sessions/{project}_{subscription}.json;
                        sliding 15 min expiry (portal ends sessions after ~15-20 min), renewed by keepPortalSession() after each successful portal call
  ui/
    prompt.go         — PromptPassword, PromptOTP, PromptText, PromptTextDefault,
                        PromptConfirm, PromptSelect
    tty_*.go          — attachTTY; DetachStdio (hac mcp: protocol on dup'ed fds, fd 0 → /dev/null, fd 1 → stderr)
```

### Key Pattern: Multi-Target HAC Execution

All commands that execute against HAC use `runOnHAC` (multi-target) or `newHACClient` (single-target):

```go
var myOpts HACRunOpts

func init() {
    rootCmd.AddCommand(myCmd)
    addHACFlags(myCmd, &myOpts, allTargets)    // registers -e, -a (default here: all), --hac-path, --node
    addWriteFlags(myCmd, &myOpts)              // only if it changes state: --yes + production prompt
}

// Multi-target (prop get/set, loglevel, cache, uptime: every replica; groovy: one node per aspect
// unless --all-nodes, via OneNode)
return runOnHAC(myOpts, func(client *hac.Client, target hac.Target, out io.Writer) error {
    return execMyCmd(client, out)              // print data to out: "[node] " prefix when several targets
})

// Single-target (flexsearch, enumcodes, count, cronjobs): addHACFlags(..., defaultAspect)
client, err := newHACClient(myOpts)            // errors unless exactly one aspect (not "all")
```

`resolveHACTargets` is the shared core inside `run_hac.go`: takes project/subscription from the global flags,
validates subscription/environment/aspects (errors list the available values), narrows to the aspect that
owns `--node`, asks for production confirmation if `Writes` — all *before* prompting for the vault password —
then resolves HAC credentials and expands aspects → targets. Handles both `direct` and
`ccv2` project types transparently.

### HACRunOpts fields
- `Environment string` — `-e`, default `$HAC_ENVIRONMENT` or `"d1"`
- `Aspects []string` — `-a`; empty or containing `"all"` → all aspects
- `HACPath string` — `--hac-path`, default `"/hac"`
- `Node string` — `--node`: pin to a cluster node via ROUTE cookie; the aspect is the one whose `Routes` list it
- `OneNode bool` — keep one replica per aspect (first route, as single-target commands); groovy sets it unless `--all-nodes`
- `Label bool` — prefix the output with the node even when there is one target (uptime)
- `Writes bool` / `Yes bool` — set by `addWriteFlags`; groovy sets `Writes = --commit` at run time

### Config Model Hierarchy

`Config → ProjectConfig{Type} → Subscription{SubscriptionID, LastUpdated} → Environment{Code, Name, Aspects} → Aspect{Code, Name, URL, ContextPath, Routes[]string}`

- **direct** project: `HACURL + HACUser` in ProjectConfig; `HACPassword` in vault
- **ccv2** project: subscriptions map; `SubCreds{SAPLogin/Password, DefaultHACLogin/Password, Environments map[string]EnvCreds}`
- HAC creds fallback: `Environments[envCode]` → `DefaultHACLogin/Password`
- `Routes` = READY replica names (ROUTE cookie values for node pinning) at the last refresh. Every deployment renames
  them; the balancer then picks a node itself, so `runOnHACTo` runs once per node that answered and warns
- An environment missing in the config is normal: an S-user may have access to some only (`environmentOf`)

### IAS OAuth2 Flow (`internal/portal/auth.go`)

`Authenticate` starts every login with an empty cookie jar (so a retry is clean). After the password step a
2FA form is expected; any other page returns `ErrLoginRejected` (wrong / rotated / expired password).

1. **initSession** — GET portal environments page → JS redirect → IAS login form
2. **submitForm(loginURL, +j_username)** — submit username → intermediate form
3. **submitForm(nextURL, intermediate)** — intermediate → password form
4. **submitForm(nextURL, +j_username+j_password)** — credentials → SAML ACS
5. **handleACS** — POST ACS data; detects 2FA
6. **twoFactorChoiceTOTP** (optional) — select TOTP method; extracts JSESSIONID
7. **twoFactorAuth** (optional) — prompt OTP, POST `j_otpcode` + CSRF headers; follows 302 → `/login/callback`

### Vault (`internal/config/vault.go`)

File layout: `[4B magic='HACV'][16B salt][12B nonce][AES-256-GCM ciphertext]`
Key derivation: Argon2id(masterPassword, salt), time=1, mem=64MiB, threads=4, keyLen=32

### HAC Endpoints

| Operation | Method | Endpoint | Body |
|-----------|--------|----------|------|
| FlexSearch | POST | `/console/flexsearch/execute` | form: `flexibleSearchQuery` |
| SQL | POST | `/console/flexsearch/execute` | form: `sqlQuery` |
| Groovy | POST | `/console/scripting/execute` | form: `script`, `scriptType=groovy` |
| Config store | POST | `/platform/configstore` | form: `key`, `val` |
| Log level | POST | `/platform/log4j/changeLevel` | form: `loggerName`, `levelName` |
| Cache clear | POST | `/monitoring/cache/regionCache/clear` | empty |

All POST requests include `_csrf` in form body (where applicable) + `X-CSRF-TOKEN`/`X-XSRF-TOKEN` headers.

### Commands Reference

| Command | Flags | Notes |
|---------|-------|-------|
Global: `-p` (`$HAC_PROJECT` or local), `-s` (`$HAC_SUBSCRIPTION` or t1), `--debug`.
Every HAC command also takes `-e` (`$HAC_ENVIRONMENT` or d1), `-a` (repeatable; `all` = every aspect), `--hac-path`,
`--node`. State-changing ones (`prop set`, `loglevel`, `cache clear`, `groovy --commit`) add `-y/--yes`.

| Command | Default `-a` | Own flags | Notes |
|---------|--------------|-----------|-------|
| `auth login/logout` | — | — | |
| `config list` | — | `--creds` | Projects, subscriptions, envs, config age, session; no vault password without `--creds` |
| `config remove <project>` | — | `-s` (explicit only) | Deletes config file/subscription, vault entry, sessions |
| `config setup` | — | — | Interactive wizard; saves `LastUpdated` |
| `config refresh` | — | — | Reuses portal session if valid |
| `prop get <key>...` | all | — | Groovy: `configurationService.getConfiguration()`; `*` in a key = mask, up to 200 per node |
| `prop set key=val...` | all | — | POST to `/platform/configstore` |
| `flexsearch [query]` | backoffice | `--sql`, `-n`(200), `-f`/`-o`/`--sep`, `-l`, `--query-timeout` | stdin if no arg; one aspect only |
| `enumcodes <TypeCode>` | backoffice | `-l`(en), `-n`(1000), `-f`/`-o`/`--sep` | Fixed FlexSearch query |
| `count <TypeCode>` | backoffice | `--where` | `SELECT count({PK}) FROM {T} [WHERE ...]` |
| `cronjobs` | backoffice | `-c\|-j\|-b`, `--like`, `-n`(200), `-f`/`-o`/`--sep` | At least one of -c/-j/-b, combined with AND |
| `groovy [script\|file\|dir]` | backoffice | `--commit`, `--all-nodes`, `-y` | stdin if no arg; one node per aspect by default |
| `loglevel <logger>=<LEVEL>...` | all | — | Levels: TRACE DEBUG INFO WARN ERROR FATAL OFF |
| `cache clear` | all | — | Clears region cache on all targeted nodes |
| `uptime` | all | `-f datetime\|timestamp` | Groovy: `getRuntimeMXBean().getStartTime()`, `build.version` |
| `deployed` | — | `-e`(repeatable, `all`), `-f`/`-o`/`--sep` | Portal, not HAC: commerce version, build, branch, revision |
| `mcp` | — | — | stdio MCP server; needs `HAC_VAULT_PASSWORD_CMD`; p*, groovy commit, prop_set, loglevel confirmed via elicitation |
| `credentials edit <project>` | — | `-s`, `-e` | Menu for subscription unless `-s`/`$HAC_SUBSCRIPTION` given; offers HAC login check |
| `credentials sap-password` | — | `--no-verify` | New S-user password into every subscription using it; verified by a portal login |

### Output convention

stdout carries only data (query results, script output, `key = value`); everything else — pterm messages,
spinners, prompts — goes to stderr (`pterm.SetDefaultOutput(os.Stderr)` in `Execute`, prompts via `ui.out()`).
Prompts read the terminal: when stdin is piped, `ui.attachTTY` dups `/dev/tty` onto fd 0 (readline uses fd 0).
Print data with `fmt` to stdout, never with `pterm`. In multi-target commands print to the `out` writer that
`runOnHAC` passes: with several targets it prefixes every line with `[replica]` (`prefixWriter`), so output
saved to a file still says which node it came from; with one target it is plain stdout.
Under `hac mcp` pterm output is off: anything the agent has to know (a skipped node, a newer deployment) must be
returned as a warning or an error (`runOnHACTo`, `deployedResult`), not printed.

### Adding New HAC Commands

Follow the `new-hac-command` skill (`.agents/skills/new-hac-command/SKILL.md`) — the full checklist lives there.

### Adding New Portal API Calls

Add methods to `*PortalClient` in `internal/portal/api.go`. Use `apiGet()` which returns `ErrSessionExpired` on HTML response (session expired).
Get a client with `portalSession()`; on `ErrSessionExpired` call `portalRelogin()` once and retry (see `deployed.go`).
The v2 paths follow the Cloud Portal management API spec (`commerce-cloud-management-api-v2.yaml`, e.g. in the
SAP Commerce IntelliJ plugin repo), served on `portal.commerce.ondemand.com` with the session cookies.
