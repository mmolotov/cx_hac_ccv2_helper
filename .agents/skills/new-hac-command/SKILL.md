---
name: new-hac-command
description: Scaffold a new hac CLI command that talks to HAC, end to end
argument-hint: <command name> — <what it should do>
---
Add the hac command the user describes (its name and what it should do).

Follow the checklist in order; do not skip steps.

1. **Study a sibling.** Read the closest existing command first:
   - multi-target (runs on every aspect/node): `cmd/loglevel.go`, `cmd/cache.go`, `cmd/uptime.go`
   - single-target query: `cmd/count.go`, `cmd/cronjobs.go`
2. **HAC call** (if a new endpoint is needed) — add `internal/hac/<name>.go` modelled on
   `internal/hac/configstore.go`: call `c.post(path, form)` (or `c.postJSON` for a JSON answer), which adds CSRF and
   debug logging and turns an error status or the login page into an error. Add it to `TestPostFailures`.
3. **Command** — `cmd/<name>.go`: one `var <name>Opts HACRunOpts`, registered with
   `addHACFlags(cmd, &<name>Opts, allTargets)` (multi-target) or `addHACFlags(cmd, &<name>Opts, defaultAspect)`
   (single-target) — never declare `-e`/`-a`/`--hac-path`/`--node` by hand. If the command changes state,
   also `addWriteFlags(cmd, &<name>Opts)` (production confirmation + `--yes`). Then `runOnHAC(<name>Opts, fn)` or
   `newHACClient(<name>Opts)`. Project/subscription come from the global flags. Data goes to stdout via `fmt`
   (multi-target: to the `out` writer `runOnHAC` passes), messages via `pterm` (stderr). Reuse existing flag names
   for the same meaning (`-f/--format`, `-n/--max-count`, `-l/--locale`) and add an `Example:`.
4. **Injection safety** — never `Sprintf` user input into a query or script unescaped. Use
   `escapeSQLString`, `groovyQuote`, `validateTypeCode`, `validateLocale` from `cmd/escape.go`.
5. **Tests** — pure helpers in `cmd/<name>_test.go`; HTTP behaviour in `internal/hac/<name>_test.go`
   with `httptest.NewServer` + `newTestClient` (assert method, path, form fields, CSRF header, error path).
6. **Docs** — add the command to the "Commands Reference" table and file list in `AGENTS.md`,
   to the "HAC Endpoints" table if a new endpoint was added, and a section to `README.adoc`.
7. **Verify** — `make check` (vet + lint + test) and `make build && ./bin/hac <name> --help`.

Do not run the new command against a real environment unless the user asks; if it changes state
(writes config, clears caches, commits data), ask before running it.
