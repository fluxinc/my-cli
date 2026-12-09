# Sync, Doctor, and Updates

Three commands keep a workspace healthy. `my sync` converges it, `my doctor`
diagnoses it, and `my update` keeps the CLI itself current.

## my sync

```sh
my sync                 # pull/reconcile only; never publishes local changes
my sync --print         # plan the pull-only default
my sync --push --print  # preview explicit publish work
my sync --push          # publish eligible local changes per policy
```

One routine verb: it pulls every registered repository (manifest cache,
content mounts, catalog repo clones), reconciles derived state when the
manifest changed (generated guidance, umbrella `.mcp.json`, launch-scoped skill
reconciliation notices), and never publishes local changes unless `--push` or
an explicit `--publish` mode is passed. When a startup notice says something is
stale, bare `my sync` is the command it means. When local changes should be
shared, preview with `my sync --push --print`, then run `my sync --push`.

What publishes under the `auto` policy after explicit `--push`:
committed-or-adopted, content-only changes in private repos — new customer
identity records, meeting notes, support records, and fleet updates. What
holds: public repos, diverged branches, plain untracked files that were never
adopted (see `my record adopt`), and mounts with dirty or unlanded active
sessions. For reviewed manifest/catalog/admin control-plane edits, run
`my publish --manifest NAME`; the low-level equivalent is
`my sync --publish direct --scope manifest`.

Held rows include a stable `reason_code` in JSON and, when the remedy is clear,
`next_command`; text output shows the same command as `next=...`. Clean behind
checkouts point at `my sync`, dirty-behind checkouts point first at the local
status command, and diverged checkouts point at `my doctor`.

When a raw content-mount worktree has commits absent from its base checkout,
sync adds an `attention` result with reason code `unlanded_worktree` and points
to `my session leftovers`. This row is informational: it never changes sync
eligibility, pull/publish behavior, or exit status.

Scoping and policy:

```sh
my sync --scope all|local|content|manifest|repos
my sync --push
my sync --publish auto|never|direct|pr
my sync --no-derived          # skip the derived reconcile
my sync --push --message TEXT # commit message for published content
```

A manifest can set `sync.publish_policy` as the mode used by `--push`.
`--publish pr` submits eligible changes through GitHub pull requests. Governed
manifests require PR mode for outbound sync and reject `--publish direct`.
Bare `my sync` stays pull-only. `--backend auto` is target-aware: exact Gnit roster members
use coordinated publication, while unrostered checkouts use the guarded
built-in Git path. Before delegating, My AI verifies that whole-workspace Gnit
push cannot exceed the selected scope. Every non-print sync writes an audit to
`.my-cli/last-sync.json`.

## my doctor

```sh
my doctor [--no-fetch] [--fix] [--json]
```

The dry run for workspace repair. It reports manifest validity, per-checkout
Git freshness (fetching refs first unless `--no-fetch`), derived
guidance/MCP drift, legacy global org-skill drift, service materialization health,
session health, registered and raw worktree leftovers, partial Gnit topology,
legacy session layout migration, historical launch observations, and the last
sync audit. Worktree findings name `my session leftovers` for exact path-bound
remediation. For HTTP services with an `op://` reference, doctor reports
[key cache eligibility](./services-and-roles.md#key-caching) without reading
credentials or calling the service. Every
repairable finding is marked
`would ...` with a closing fixable count; nothing changes until you re-run
with `--fix`, which applies exactly that plan. Findings `--fix` cannot repair
— dirty or diverged checkouts, repo clones, session work — keep explanatory
remediation text instead. `my doctor --fix` never removes, prunes, merges, or
otherwise changes worktrees.

## Startup freshness

`my root`, `my ai`, and `my setup` run a best-effort, TTL-gated refresh of
clean manifest/content checkouts before reading workspace context (default
window six hours; tune with `MYCLI_REFRESH_TTL`, opt out per-command with
`--no-refresh` or globally with `MYCLI_NO_AUTO_REFRESH=1`). They never touch
dirty, diverged, repo, or remote-unknown checkouts — those get stderr-only
`notice` lines naming the repository and the command to run. Stdout stays
clean, so `cd "$(my root)"` is always safe.

## Workspace behind warning

After a successful command, `my` can print a single stderr warning that totals
the commits by which the workspace's manifest and content mounts trail origin.
The check only fetches and compares refs. It does not merge or fast-forward
checkouts. Run `my sync` to catch up. Diverged checkouts are left to
`my doctor`.

Each repository has its own fetch interval (default `2h`). Between fetch
attempts the check uses local tracking refs. Failed fetches are quiet until
the interval expires. They do not fail the command.

Set `MYCLI_WORKSPACE_CHECK_INTERVAL` to override the manifest's
`sync.workspace_check_interval`. Both accept Go durations such as `90m`;
`0` or `off` disables the warning and its fetches. An invalid environment
value falls back to the manifest or default. Help, version, `my update`,
`my sync`, contract hooks, and commands with `--json` skip the check.
`--no-fetch` and `--no-refresh` leave the check local-only.

## my update

```sh
my update --check             # read-only version comparison
my update                     # download, checksum-verify, replace
my update --version X.Y.Z     # specific release
```

`my update` verifies the release tarball against `checksums.txt` and
atomically replaces the binary when the install is writable and not
package-managed; otherwise it prints the right follow-up (`brew upgrade`,
`go install`, or re-running `install.sh`). The same startup commands above
emit a stderr-only notice when a newer release exists, using GitHub's public
release redirect rather than the rate-limited REST API; suppress with
`--no-update-check` or `MYCLI_NO_UPDATE_CHECK=1`.
