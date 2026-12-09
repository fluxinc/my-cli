---
name: my-cli
description: Use when working inside a My AI umbrella (a per-user operating dir, e.g. ~/my, containing a .my-cli/ directory and a generated AGENTS.md), or when the user asks about the `my` CLI, organization manifests, launch-scoped skills, mounts, meeting notes, customers, the product catalog, onboarding a harness, or syncing/publishing local workspace changes. Also use when an AGENTS.md says the workspace is My AI-managed.
---

This skill teaches a harness how to operate inside a My AI workspace.

`my` is a small, dependency-free CLI that bootstraps an AI agent's working
environment from a single organization **manifest**. One command gives installed
harnesses (Claude Code, Codex, OpenCode, Antigravity, Grok, Cursor) the same
company context, manifest-defined launch profiles, and local tooling.

## When To Use

Use this skill when any of these are true:

- the working directory is, or sits under, a My AI **umbrella** (a `.my-cli/`
  marker directory and a generated `AGENTS.md` are present)
- the user mentions `my`, an organization manifest, launch-scoped skills, mounts,
  meeting notes, customers, the product catalog, onboarding, or syncing the
  workspace
- the user wants to record a meeting/decision or publish local workspace changes

Prefer the `my` CLI over hand-rolled git or file edits for anything it owns.
Run `my --help` (or `my <command> --help`) for the authoritative surface.

## The Model

`my` has nine concepts. Everything in the CLI is one of these:

- **Manifest** — an organization's configuration in its own private Git repo:
  declares skills, mounts, data bindings, catalog, services, roles, and tool
  hints. The single source of truth, and the control plane only — the manifest
  is not the workspace; the
  workspace is a mount of things the manifest defines, and day-to-day work
  never edits the manifest. Registered locally with `my init <org-id>` for a
  new organization or `my manifests add <name> <git-url>` for an existing
  repo, then refreshed with `my manifests sync`.
- **Skill** — a capability exposed to harnesses. Organization skills are
  *static* (a directory in the manifest repo) or *tool-provided*; `my ai`
  composes them into the launch root's `.agents/skills/` (with a `.claude/skills/`
  mirror for Claude Code and a `.grok/skills/` mirror for Grok) for harnesses with
  a project-local skill seam (Claude Code, Codex, Antigravity, Grok, Cursor).
  Pick the loadout with `my ai --skills all|none|<id,...>`
  or `my ai --profile <id>` (mutually exclusive); with no selector, `my ai`
  uses the default for the launch target: selected role skills for a base
  umbrella, workspace-satisfied skills for a session, all org skills for an
  unscoped umbrella, and no org skills for a repo launch. Named loadouts come
  from the manifest's `profiles` list. OpenCode is compatibility-global until
  that seam is proven, so its org skills stay user-global and `--skills`/`--profile`
  are rejected for it.
- **Umbrella** — a per-user operating envelope (e.g. `~/my` or `~/acme`): a
  `.my-cli/` identity namespace plus mounts and local scratch. Launch harnesses
  from here so they pick up the generated `AGENTS.md` context.
- **Mount** — a Git-backed content folder cloned into the umbrella (handbook,
  customers, meeting notes, policy, docs).
- **Session** — an isolated unit of work under `<umbrella>/sessions/<id>`: a git
  worktree per content mount on a fresh `my/session/<id>` branch, plus
  session-local `scratch/`, with a registry record under `.my-cli/sessions/`.
  Create one with `my session start` or `my ai --new-session`; join another
  harness with `my session join <id> <harness>`. Work leaves a session only
  through `my session finish --land | --publish | --discard`.
- **Catalog** — JSON inventories: products (business entities, which may link
  repos) and repos (the organization's repositories, cloned on demand under
  `repos/<id>` via `my repos add`). Customer identities are mounted workspace
  records, not manifest catalog rows.
- **Guidance** — the generated root `AGENTS.md` (and `CLAUDE.md` pointer) built
  from a public baseline plus manifest and selected-role fragments. A manifest
  `contract` list, or `guidance/contract.md` with one `- rule` per line
  (`contract_source` plus an inline copy for older releases, or file-only
  `contract_file`), adds short, binding org rules rendered as an
  `## Organization Contract` section. Governed manifests also add a compact,
  role-scoped `## Organization Policies` consultation index; treat both
  sections as obligations.
- **Tool** — an external executable the org depends on; `my` reports presence
  and install hints, it never silently installs tools.
- **Governance** — optional manifest policy that binds exact policy documents,
  immutable GitHub acceptance evidence, repository access baselines, protected
  append-only/no-delete paths, pull-request publication, and trusted-base CI.
  Local roles never grant provider permissions. Before acting on a topic named
  by an applicable policy, read every matching policy with
  `my policy show <id>`; the exact policy text overrides summaries and other
  guidance.

## Operational vs Admin

Use workspace commands for day-to-day work and admin commands for shared
configuration.

- **Operational** commands cover workspace and service work. Start with
  inspection and use write or publish commands when the task calls for them.
  Common commands include `my skills list/show/status`,
  `my meetings list/search/get`, `my support list/search/get`,
  `my fleet list/search/get` (with service-backed fleet these call the
  bound service and resolve its credential),
  `my customers list`,
  `my products list`, `my repos list/add/remove`, `my tools list/info`,
  `my services list/get`,
  `my services auth set/status/unset/refresh/lock/cache` (personal API access and
  the in-memory `op://` key cache), `my roles list/get`, `my contract list`,
  `my policy list/show/status/acceptances`,
  `my compile`, `my root`, `my attempts list`,
  `my ai`, `my doctor`, `my manifests list`, `my mounts list`,
  `my session start/join/status/list/resume/finish` (sessions are local execution-plane
  state; `finish --publish` only publishes what the sync policy allows),
  `my sync`, and `my sync --print`.
  `my update --check` is also safe for inspection. Run `my update` itself
  only when the user explicitly asks to update the local CLI binary.
- **Admin** commands mutate the shared source of truth (the manifest,
  product/repo catalog, guidance, skills declarations). They live under
  `my admin ...`
  (`my admin skills add/remove`, `my admin tools add/edit/remove`,
  `my admin repos add`,
  `my admin roles add/edit/remove`, `my admin services add/edit/remove`,
  `my admin manifest-mounts add/remove` (manifest mount declarations; mode
  `role` is a role-only mount cloned only for a role that selects it;
  `remove --prune-roles` drops role references in the same write),
  `my admin min-version` (declares `min_my_version` so an older `my` asks
  for `my update` instead of rejecting newer manifest features),
  `my admin contract add/remove`,
  `my admin policy add/remove`,
  `my admin manifests/mounts/meetings/support/setup`) and require explicit
  intent.
  Do not run them to "fix" something unless the user asked to change the
  organization's configuration.

When unsure, inspect the current state first and use `--print` to preview
publication.

## Common Tasks

Bootstrap / refresh the workspace:

```sh
my init <org-id> [--name NAME] [--path DIR] [--umbrella DIR]
                                    # create manifest + content repos locally and register them
my publish [--manifest NAME] [--print]
                                    # publish remotes and reviewed manifest control-plane edits
my onboarding [--manifest NAME] [--home DIR] [--umbrella DIR] [--agent|--no-agent] [--harness NAME]
                                    # launch guided onboarding; --no-agent prints the deterministic walkthrough
my setup [--manifest NAME] [--role ROLE] [--interactive] [--no-refresh] [--no-update-check]
                                    # create umbrella, write guidance/MCP config, install self-skill, sync mounts
my root [--repo ID] [--no-refresh] [--no-update-check]
                                    # print the umbrella (or repo) path
my ai [--new-session|--session ID|--resume [ID]|--no-session] [--repo ID] [--skills all|none|ID,...] [--profile ID] [--goal REF] [--setup] [--print] [--no-refresh] [--no-update-check] [harness]
                                    # verify guidance is current, compose launch-scoped org skills, then start a harness
                                    # --skills / --profile pick the org skill loadout (mutually exclusive); see the Skill model above
                                    # --setup reconciles the umbrella first when guidance is stale or missing
my compile --role ROLE [--manifest NAME] [--umbrella DIR] [--home DIR]
                                    # print deterministic role-scoped launch JSON, including applicable policy refs
my doctor [--no-fetch] [--fix]   # git freshness, sessions, services, derived drift, last sync, manifests, tools
```

When `--manifest` is omitted, `my` prefers the manifest recorded by the current
umbrella or `--umbrella DIR`. Outside an umbrella it uses the registry default,
which starts as the first manifest added; repoint it with
`my manifests default <name>` (or `my manifests default --clear` to revert to the
first added). Use `--manifest` to override per command.

Use `my onboarding` when a human wants the guided tour. In an interactive
terminal it launches a harness by default, introduces the operator to My AI,
and configures the workspace through validated `my` commands. Use
`my onboarding --no-agent` for the deterministic walkthrough: it writes no state
until setup actually runs, and with no registered manifest it prints the
`my manifests add <name> <git-url>` next step. Completed tour state is local to
the umbrella under `.my-cli/state.json`. `my onboard` remains a compatibility
alias.

Use `my init` only when the user explicitly wants to create a new
organization. It creates two local repos — a private manifest repo at the
registry path and a content repo at `<umbrella>/workspace` — commits and
registers them, and prints manifest-scoped next commands for setup, launch,
and publish. Everything reports `local-only` until published. Run
`my publish --manifest <org-id>` only when the user wants the organization
shared: it creates private remotes (`<org>-manifest`, `<org>-workspace`),
rewrites the manifest's local mount URLs to the published repos, and pushes
both. Never hand-edit mount URLs and never push a manifest that still
references local paths — `my sync` holds it and `my doctor` names the
offending mounts.

`root`, `ai`, and `setup` make a best-effort, TTL-gated refresh of clean
manifest/content checkouts before reading workspace context. They do not touch
dirty, diverged, repo, or remote-unknown repositories. Use `--no-refresh`
for one command, `MYCLI_NO_AUTO_REFRESH=1` globally, or `MYCLI_REFRESH_TTL=30m`
to tune the default six-hour window. `my ai` also ensures the bundled `my-cli`
self-skill is installed for the selected filesystem harness before exec.

A separate workspace warning can report behind counts for the manifest and
content mounts on stderr and suggest `my sync`. It does not pull. Configure
its default two-hour fetch interval with `MYCLI_WORKSPACE_CHECK_INTERVAL`
or the manifest's `sync.workspace_check_interval`, or set either to `0` or
`off` to disable it. JSON output skips the warning. With `--no-refresh` or
`--no-fetch`, the warning uses existing local tracking refs only.

Use `my setup --role <id>` when the manifest declares local operating roles.
The selected role is stored in `.my-cli/state.json`; generated `AGENTS.md`
includes that role's guidance fragments, and umbrella-root `.mcp.json` is
materialized only for locally described MCP services selected by that role.
Inspect available role and service declarations with `my roles list|get` and
`my services list|get`. Roles never prune mounts.

Use `my compile --role <id>` to inspect the contained-runner handoff for a
role. It is read-only and prints deterministic JSON only: no container launch,
no service invocation, no credential resolution, and no descriptor fetch.
When a manifest declares roles, `--role` is required; a manifest with no roles
compiles an unscoped full projection. A local mount `git_url` is a compile
error because contained launches must not leak host paths. Governed projections
carry universal plus exact-role `policies[]` references; compilation fails if
an applicable policy's mount is outside the selected role.

Pass `--umbrella DIR` to observe commit pins from the umbrella's **base** mount
checkouts. A pin identifies the checked-out commit when it is reachable from
that repository's locally cached upstream. Git probes are local and do not
fetch. If the projection has a pin, the runner must materialize that exact
commit or fail. When there is no pin, `pin.unavailable` gives the reason.
`dirty: true` reports uncommitted changes outside the pinned commit.

For a governed launch, generated guidance already names every applicable
policy and its topics. When the current task touches a named topic, run every
matching `my policy show <id>` before acting and follow the exact text. Do not
infer policy from its summary, do not accept a policy for the operator, and do
not bypass a launch-time missing/digest-mismatch failure. Real `my ai` launches
prove required and optional policy blobs locally before guidance or harness
execution; `my ai --print` remains a shell-command preview with governance
notices on stderr.

By default, `my ai` starts the harness from the base umbrella, or from the
current active session when run inside `<umbrella>/sessions/<id>`. Treat the base
umbrella as inspection/admin space; do not create shared content directly in
base mounts unless the operator explicitly asks for a base edit. Use
`my ai --new-session <harness>` to create an isolated content session,
`my ai -r <id> <harness>` to resume an active session, and
`my ai --no-session <harness>` to ignore a current session for base
inspection/admin/debug. Repo launches are base checkouts in this release, so
use `my ai --repo <id> <harness>` for them. Products are business catalog
entries, not checkouts: records reference them with `--product`, while code
lives in catalog repos managed by `my repos`.

When the refresh cannot converge a checkout, these commands print a stderr
line per repository in the form `notice\t<repo>\t<state>; run ...` (dirty,
ahead, behind, or diverged, with the reconciling command). On seeing one,
finish the current step, then run the suggested command — usually `my sync`,
or `my doctor` for diverged checkouts. Repo clones live under
`repos/<id>` (legacy `products/<id>` keeps resolving until `my setup`
migrates it).

These startup commands also make a best-effort, stderr-only check for a newer
My AI release. The notice never changes stdout, so `cd "$(my root)"` remains
safe. Use `--no-update-check`, `MYCLI_NO_UPDATE_CHECK=1`, or
`MYCLI_UPDATE_CHECK_TTL=12h` when the user needs deterministic/offline startup.

Work in sessions:

```sh
my session start [--slug SLUG] [harness]  # create an isolated session; optionally launch a harness
my session join <session-id> <harness>    # launch another harness in the same session
my session status [--all]                 # list sessions with per-mount dirty and unlanded state
my session list [--all]                   # alias for status
my session resume [session-id] [harness]  # print cd, or launch a harness in an active session
my session finish [session-id] --land     # commit session content, merge into base, remove worktrees
my session finish [session-id] --publish  # land, then publish landed content per the sync policy
my session finish [session-id] --discard  # delete the session's worktrees, branches, and directory
my session leftovers [--json]             # inspect registered and raw worktrees on managed repos
my attempts list [--running|--unclosed|--local-changes] [--json]
                                          # local evidence of earlier my ai launches; not work tracking
my session close-worktree <path> --yes    # remove one clean leftover while preserving its branch
```

`my attempts list` shows local launch evidence, including nearby checkout
observations and exits that `my` recorded. `--unclosed` finds launches whose
launcher stopped without recording an exit. A shared checkout can change
independently of any one launch. `my ai --goal REF` adds an opaque reference to
that launch record. Check the bound work service for tracked task status when
one is configured. `--print` and native Windows launches produce no attempt
record.

When `tt` (Talking Stick) is installed, each `my` launch into a session pins
`TT_ROOM` to that session's room once `tt` confirms it. It then prints a
`tt chat --in <room>` line for people. If the check fails, it says why. `TT_ROOM` alone
does not prove which room you are in. Harnesses that `my` launches into a session
also get `MYCLI_SESSION_ID` and `MYCLI_SESSION_PATH`. The room is for the
session's conversation. Landing or building in base checkouts still needs a turn
in the room that coordinates them.

Use `my session join <id> <harness>` to run multiple harnesses in the same
session; for example, `my session join <id> claude-code` and
`my session join <id> codex` launch into the same session directory. The bot-stable
shortcut is `my ai --session <id> <harness>`. With exactly one active session,
`my session resume codex` or `my ai -r codex` auto-selects it. With multiple
active sessions, an interactive terminal gets a picker; non-interactive agent
use must pass an explicit id and never waits on a prompt. `my session resume`
with no harness refreshes generated session guidance from the current local
manifest, then prints `cd <path>` without making a network call. Join and
resume-with-harness use the governed launch path, including freshness and
policy-blob proof immediately before exec.

If you are running inside a session (the working directory is under
`<umbrella>/sessions/<id>`), keep all edits in the session's mount worktrees and
`scratch/`; never edit the base mounts directly. Content record commands
(`my meetings add`, `my support add`, `my fleet add`, and `my customers add`)
automatically target the current session's mount worktree when run from inside
the session. Finish is the only exit:
`--land` holds unadopted `??` files and non-content changes instead of
committing them, so adopt records first (the record add commands do this
automatically). While a session is dirty or unlanded, `my sync` holds outbound
publish of that mount and names the session — finish or discard the session
rather than working around the hold.

Prefer My AI sessions over raw harness worktrees. Before stopping work, run
`my session leftovers`; land registered sessions with `my session finish`, and
only close a raw worktree after its work is landed or intentionally preserved.
`close-worktree` refuses dirty, detached, locked, missing, active-session, and
base worktrees. It never force-removes a worktree or deletes its branch.

Catalog code repos are not included in work sessions yet. Use
`my ai --repo <id> <harness>` for a base repo checkout, and land code changes
through that repository's normal Git or pull-request workflow.

Update My AI when explicitly requested:

```sh
my update --check                 # compare this binary with the latest release
my update                         # download, checksum-verify, and replace it
my update --version 0.5.0         # install a specific release
```

`my update` refuses package-managed or non-writable installs and prints the
right follow-up command, such as `brew upgrade my`,
`go install github.com/fluxinc/my-cli/cmd/my@latest`, or re-running
`install.sh`.

Find and record knowledge:

```sh
my meetings list   [--since DATE] [--customer ID] [--partner ID] [--json]
my meetings search <text>        # single keywords match best
my meetings get    <id|path>
my meetings add    <slug> [--date DATE] [--title TEXT] [--customer ID] [--attendees NAME] [--partner ID] [--source-id ID]
                     # --attendees/--partner repeatable; each occurrence is one literal value, commas preserved
                     # a slug that starts with YYYY-MM-DD sets the date and is not double-prefixed
my support list    [--since DATE] [--customer ID] [--identifier ID] [--claimed-by MEMBER] [--product ID] [--area TEXT] [--tag TEXT] [--feature-candidate] [--json]
my support search  <text>        # qmd-first support record search when available
my support get     <id|path>
my support link    <id|path> --record <stable-id> [--record <stable-id>]  # link a published incident to service-backed fleet
my fleet list      [--status TEXT] [--customer ID] [--partner ID] [--identifier ID] [--branch NAME] [--where KEY=VALUE] [--json]
my fleet search    <text>        # qmd-first fleet registry search when available
my fleet get       <id|identifier|path>   # resolves any identifier; lists related support records
my fleet set       <id|identifier> KEY=VALUE... [--confirm ID]...  # markdown: scalar frontmatter updates; service: one all-or-nothing write
my fleet transition <id|identifier> <operation> [KEY=VALUE...]  # service-backed workflow moves
my fleet index     [--rebuild]   # private semantic index of a bound fleet service
my fleet add       <id> [--customer ID] [--partner ID] [--status TEXT] [--device TEXT] [--serial TEXT] [--identifier ID] [--config-repo NAME] [--config-branch NAME] [--deployed-site TEXT] [--ship-to TEXT] [--contact TEXT] [--install-date DATE] [--print] [--json]
my support add     <slug> [--date DATE] [--title TEXT] [--customer ID] [--identifier ID] [--claimed-by MEMBER] [--observed-by MEMBER] [--approved-by MEMBER] [--product ID] [--area TEXT] [--tag TEXT] [--status open|workaround|resolved] [--feature-candidate] [--print] [--json]
                     # --identifier repeatable: record every device, order, or asset
                     # identifier that applies (workstation name, equipment/box ID,
                     # functional location, sales order) so records link later
                     # --claimed-by = org member who worked it; --observed-by repeatable
                     # for others involved; never set --approved-by without explicit
                     # operator approval — it is the human sign-off field
my customers list  [--json]      # mounted customer IDs, aliases, partners
my customers list --identity --json # portable ID/domain/alias projection; fails on stale or dirty source
my customers add   <domain|slug> [--name TEXT] [--domain DOMAIN] [--domain-confirmed] [--alias TEXT] [--partner ID] [--print] [--json]
```

Bare `my meetings` and `my support` perform their `list` action and accept the
same filters. They never create a record or open an interactive command menu.

Manage skills on this machine:

```sh
my skills list                   # manifest/source skills available to install
my skills status                 # what's installed across harnesses, and where
my skills install [harness...] | --all  # explicit user-global org skill materialization
my skills sync                   # reconcile manual materializations (prune stale)
my tools list                    # manifest-declared external tools
my tools info <name>             # install hints for one external tool
my services list|get             # manifest-declared remote surfaces
my roles list|get                # manifest-declared operating roles
my contract list                 # binding organization contract rules
my contract show                 # the contract file as written, with its blob id
my contract status               # active/installed revisions and per-launch emission state
my contract pending              # local pending update; manual output never records receipt
my contract diff --from REV --to REV # local historical contract diff (no fetch)
my changes                       # manifest changes you have not been told about; records them as seen
```

Before a new task in a long session, check `my contract status`. Apply contract
updates printed by `my` within the existing instruction hierarchy, including
explicit retractions. Emission receipts do not prove model acceptance.

If a session opens with a summary of manifest changes, or asks you to run a
`my changes` command, tell the user in plain words what changed before anything
else, with every link it prints. A session that opened without one runs
`my changes` once before its first task.

For advisory conflict review, use `my admin contract review --harness claude
--model MODEL` (or an explicit manifest selection). Review reads the whole
contract and verified committed policy blobs; missing sources are incomplete,
never clean. Authoring invokes a model only with `--review` or manifest opt-in.
Findings suggest edits but never authorize, apply, approve, or merge them.
`my admin contract review --check` checks saved evidence locally without a model
call. A clean review is not a certificate of consistency; rerun after contract,
policy, model or prompt changes. Codex review is currently unavailable.

Keep organization skill source directories immutable. Store mutable runtime
state — credentials, cookies, caches, and downloads — under
`~/.local/state/my-cli/skills/<manifest>/<install-slug>/`. `my doctor` warns
about unexpected files in any declared skill source, and publish/sync holds
them as `unadopted_skill_source` unless a reviewed source change was explicitly
staged.

## Sync: reconcile, review, and publish

`my sync` is the routine "make this workspace current" command. Bare `my sync`
pulls inbound updates and reconciles local guard state; it never publishes local
changes. Publishing requires an explicit operator action: use `my sync --push`
to publish eligible local changes according to the manifest policy (or the
default auto policy when none is set). Auto policy only direct-pushes **private,
content-only** changes (e.g. new customer records, meeting notes, support
records, or fleet updates);
manifest/catalog/admin changes, public repos, divergent branches, and unsafe
duplicate-remote checkouts are held back.

For deliberate manifest control-plane edits, use `my publish --manifest NAME`
after review. It can commit and push dirty files under `manifest.json`,
`catalog/`, `skills/`, `guidance/`, and `agent-guidance/`; the equivalent
low-level sync form is `my sync --publish direct --scope manifest`. Default
`--push` remains content-only in auto mode, and unrelated dirty files in the
manifest checkout still hold.

```sh
my sync                          # pull/reconcile only; never publishes local changes
my sync --print                  # plan the pull-only default
my sync --push --print           # preview explicit publish work
my sync --push                   # publish eligible local changes per policy
my sync --scope repos            # limit to catalog repo clones (all|local|content|manifest|repos)
my sync --publish direct --scope manifest  # publish reviewed manifest control-plane edits
my sync --no-derived             # skip derived guidance/MCP/skill reconcile after manifest changes
my sync --publish never          # explicit local-only reconcile
my sync --publish pr             # pre-check, push a topic branch, and open a governed PR
my sync --push --record <domain>/<record-id> # link a governed source PR to its reciprocal record
my policy list|show|status       # inspect exact policy bytes and acceptance state
my policy accept <id> --yes      # queue evidence and attempt an attestation-only governed PR
my policy acceptances [--json]   # report local, submitted, and merge-proven acceptances
my policy supersede <id> --subject-id <github-id> --reason <text> --yes # append an admin-authorized supersession
my governance audit --json       # audit live GitHub rulesets/workflow enforcement
my admin policy add <id> --title TEXT --mount ID --path PATH --version VERSION --acceptance required|optional [--summary TEXT] [--topic TEXT] [--role ID] # propose an isolated manifest PR
my admin policy remove <id>       # propose removal without rewriting old acceptance evidence
my admin contract add "RULE" [--under HEADING] [--manifest NAME] [--umbrella DIR] # propose an isolated manifest PR
my admin contract remove <index|"RULE"> [--manifest NAME] [--umbrella DIR]
my admin contract replace <index|"OLD"> "NEW" [--manifest NAME] [--umbrella DIR] # one atomic edit
my admin contract migrate [--from-inline] [--manifest NAME] [--umbrella DIR] # inline contract -> guidance/contract.md + inline copy; also repairs drift
my record domains                # inspect manifest-routed generic record classes
my record add <domain> <slug>    # write, queue, and optionally PR-submit a record
my record outbox                 # distinguish queued/failed/submitted publication
my record reconcile              # recover queue state from unpublished Git records
my record flush [--include-manual] # retry eligible PR submissions
```

Keep the human surface noun-simple. An employee launches with `my ai`; when a
required policy changes, that interactive launch displays the exact document,
asks for acceptance, records it, and continues. Never hand the operator the
policy/admin/record command block above as a runbook. Those verbs are agent and
administrator plumbing: run them yourself when authorized, and report the
outcome in plain language. Never accept a policy on a person's behalf.
When no revocation baseline exists, `my ai` performs a read-only live access
check without recording a baseline or activating the monitor. `my root` and
`my ai --print` remain non-prompting and put concise governance notices on
stderr so their stdout stays safe for scripts.

Registered-manifest contract authoring opens an isolated governed PR and
preserves the sync-managed manifest checkout and index. Use the compatibility
`--manifest-dir DIR` form only when a maintainer explicitly wants a local edit
to publish later.

Registered policy authoring has the same isolated-PR and cache-preservation
contract. `my admin policy add` fetches the declared mount and hashes the
committed upstream policy blob; it never binds a manifest to dirty worktree
bytes. For an independent maintainer checkout, use `--manifest-dir DIR` with an
explicit `--sha256 sha256:...` on add.

`my policy acceptances` is the authoritative operator-facing ledger report:
distinguish local, submitted, and merge-proven evidence. Acceptance publication
deliberately does not refresh the manifest-freshness TTL; the attestation's
manifest commit is provenance, and later governed operations must pass their
own freshness gate. A superseded subject cannot re-accept the same version and
digest; a new policy version is required.

Plain untracked (`??`) files under declared content paths are held instead of
being published. Use `my customers add`, `my meetings add`, `my support add`,
or `my fleet add` for new records; those commands mark the created file with
Git intent-to-add.
For a manually created file that should publish, run `my record adopt <path>`
after checking that it belongs in the shared content repo. Explicit `git add`
also counts as adoption. Held-back JSON results include `reason_code` and,
when the remedy is unambiguous, `next_command`; text output shows that command
as `next=...` on the held-back row.

When governance is configured, outbound sync refuses direct push and uses PR
mode even if the legacy publish policy says `auto`. The CLI validates the
prospective commit under rules loaded from the trusted manifest base, proves
the remote branch and numeric PR author, then attaches the checkout to the
topic branch while restoring the protected base ref to upstream. It leaves all
working-tree bytes in place on any failure. A local pre-check is convenience; the required
`my-governance` GitHub check remains authoritative. Never disable or rewrite
the workflow, CODEOWNERS, ruleset, or acceptance ledger to make a publish pass.

Automatic access-revocation quarantine is a separate experimental
endpoint-security plane. Policy acceptance, record publication, and governance
dogfood never activate it. `my access check --dry-run` is the zero-write
inspection path; `my access activate --yes` is the explicit per-machine gate,
and `my access status` reports its state. "Immediate" quarantine means after
revocation is detected and confirmed; detection latency can include the monitor
interval, positive-access TTL, and denial-confirmation count and interval.
Never recommend activation for a real umbrella until a disposable-private-repo
drill with a second identity proves ambiguous-denial handling, dirty/untracked/
ahead/session recovery, capsule restore, and no purge fallback.

Generic record domains are opt-in and path-scoped. Treat their retention and
review fields as binding policy: `append-only` records are corrected with new
records, `codeowner` review is enforced by the Git host, and `manual-pr`
records are never swept into ordinary sync. A successful local write is not a
successful publication. Read `my record outbox` and report `submitted` as
awaiting checks/merge; only the authoritative repository can establish that a
record was merged. The local outbox stores record hashes and paths, never the
record body.

"Derived" means the artifacts generated from the manifest: root guidance
(`AGENTS.md` plus the `CLAUDE.md` pointer), umbrella-root `.mcp.json`, and
launch-scoped skill reconciliation notices. `my ai` materializes the actual
organization skill loadout into each launch root where the harness supports it;
OpenCode keeps org skills on its global compatibility path for now.
During interactive onboarding, if an existing launch-scope skill entry collides
with the selected manifest skill, the CLI asks whether to replace or skip it and
then continues. Treat this as an operator choice, not a fatal setup condition.

Rule of thumb for the similar verbs: `my sync` converges inbound state and
local guards (use it by default); `my sync --push` is the explicit publish
step; `my doctor` is the repair dry run — it diagnoses,
marks each repairable finding with `would ...`, and prints a fixable count,
while `my doctor --fix` applies exactly that plan; `my manifests sync`
refreshes the registered manifest checkout. Use `my manifests sync` before an
umbrella exists or for multi-manifest administration; when exactly one
manifest changes and an umbrella is known, it also reconciles generated
guidance, umbrella `.mcp.json`, and launch-scoped skill notices.

`my sync --push` chooses publication per checkout. Exact **Gnit** roster members
use coordinated multi-repo publishing; unrostered checkouts use a guarded
built-in Git path, even when the umbrella contains unrelated Gnit metadata.
Before delegating, My AI holds if whole-workspace Gnit push would exceed the
selected scope. Run `my sync --push --print` first to see the explicit publish
plan; do not ask employees to choose a backend.
`my sync --publish pr` submits eligible changes through GitHub pull requests
using `gh`. A manifest can set `sync.publish_policy` to `auto`, `never`, or `pr`
for `--push`. Governed manifests route outbound sync through pull requests
and reject `--publish direct`. Bare `my sync` stays pull-only. A non-print sync
writes `.my-cli/last-sync.json`. Use `my doctor` to review the last sync audit.
Doctor fetches refs before reporting behind/ahead counts by default. Pass
`--no-fetch` to use the local tracking refs. It also reports service
materialization health (URL-only MCP descriptors, missing checked-in
descriptors, unset referenced environment variables, and missing optional
resolver tools such as `op`), active work-session health, missing session
worktrees, and archived session counts. `my doctor --fix` only
fast-forwards clean stale manifest/content checkouts and reconciles generated
guidance, umbrella `.mcp.json`, plus legacy global org-skill cleanup; it reports dirty,
diverged, repo, remote-unknown checkouts, and session work instead of touching
them.

## Personal key cache

Run `my services auth cache status` or `my doctor` to diagnose whether an
`op://` service key can be cached. The eligibility check can list local
1Password accounts without reading a key or calling the service. An eligible
cache can still be empty. If multiple accounts are configured, save an
unambiguous choice with `my services auth cache account <email|url|uuid>`.
`OP_ACCOUNT` takes precedence over the saved choice. Cache settings apply to
the current user, and `my services auth lock` clears the keys held in memory.
Use `my services auth status <service>` to verify access live. It may request
1Password approval.

## Agent-Operated Onboarding

When launched through `my onboarding`, greet the operator and begin an
agent-operated learn-by-example walkthrough. Run routine local checks and
validated `my` setup commands yourself while explaining what each step changes
and teaches. The operator supplies intent; do not make the operator relay every
command and result. Offer a manual walkthrough if the operator wants to type
and practice the commands instead.

The assistant starts in a neutral temporary directory before organization setup.
It does not enter the umbrella or materialize organization skills or MCP
configuration. Global harness preferences still apply; this is not a security
sandbox. Use the explicit `--home`, `--manifest`, and `--umbrella` selectors from
the launch prompt on commands that support them. Preserve those selectors when
retrying. Find the actual umbrella with `my root` after setup; do not assume the
bootstrap directory is the organization workspace.

**Teach while operating.** Explain each small meaningful step, run it, inspect
the result, and continue. Batch routine checks. When something fails, diagnose
one root cause, fix it within the authorized local scope, and retry the exact
continuation command. Report what you tried, what changed, and any remaining
human action. Do not turn every check into a confirmation round trip.

**Human boundaries.** Pause for login or browser authentication, privilege or
password prompts, policy acceptance, material role/configuration choices,
destructive work, and outward publication. Never ask for a password or token in
chat, never accept policy for the operator, and never silently install optional
tools. For a required privileged installation, give one exact command for the
operator's terminal, explain its source, and resume after the operator runs it.
Use explicit, trusted install guidance for required tools; verify installation
before continuing. Do not invent downloads or silently build arbitrary source
when an architecture-specific artifact is missing.

**One adaptive flow.** Inspect `my manifests list --json` first. No registered
manifest means AUTHOR, registered but unsynced means JOIN_BOOTSTRAP, a readable
checkout means JOIN, and an invalid checkout means JOIN_REPAIR. Keep an existing
organization registered; never redirect a failed join into creating another org.

### AUTHOR (no manifest registered)

Confirm the operator wants a new organization and obtain its name and purpose.
With explicit go-ahead, run `my init <org-id> --name "<Name>" --json`.
This creates local-only manifest and content repos. Retain the returned manifest
path, then run `my manifests validate <manifest-dir>`, `my setup`, and `my doctor`.
Nothing is published. Teach only the basic daily loop below; deeper organization
design can follow in normal work.

### JOIN and JOIN_BOOTSTRAP

1. Check Git and, for GitHub-backed manifests, `gh` and `gh auth status`.
   These are setup prerequisites, **not prerequisites for starting this guide**.
   Install missing required tools from explicit platform-appropriate sources.
   Have the operator complete `gh auth login` when needed, then retry
   `my manifests sync <name>`. For HTTPS, My supplies `gh auth git-credential`
   to its own Git child process; do not rewrite global Git configuration with
   `gh auth setup-git`. SSH transport uses the operator's SSH keys.
2. Inspect `my roles list` and help the operator choose when roles exist.
   Run `my setup --role <id>` (or `my setup` without roles), preserving the
   launch prompt's manifest/home/umbrella selectors. Check the resulting mounts
   with `my mounts list` and tools with `my tools list`.
3. For HTTP services, inspect `my services list` and the declared `auth_setup_url`. Have the human create a personal key there and save it in a private password-manager item, then run `my services auth set <id> --ref op://Private/item/credential` (or an env:// reference). Verify with `my services auth status <id>`. Never collect a literal key in chat or replace an organization shared credential.
4. Resolve each missing required tool through `my tools info <name>` and its
   explicit install source. Explain and verify each installation; optional tools
   remain opt-in. Diagnose errors and rerun setup or the failed continuation.
5. Run `my doctor` and inspect its results. Handle applicable policy gates with
   the operator; use the normal `my ai <harness>` launch for organization work.
   Do not bypass authentication, policy acceptance, or role checks to finish.

### JOIN_REPAIR

Inspect the named failure and preserve recoverable local state. Repair one issue
at a time using validated commands, then retry `my manifests sync <name>` and
continue JOIN. Do not overwrite unrelated files, delete the broken checkout, or
create a replacement organization without explicit intent.

### Teach the daily loop

Once setup is verified, explain the umbrella and show the operator how to open
normal organization work from a terminal with `cd "$(my root)"` and
`my ai <harness>`. A nested interactive harness is a human terminal handoff;
do not start it inside your own command tool and claim successful interaction.
Teach these small groups as useful workflows, without requiring practice after
every command unless the operator chose the manual walkthrough:

```sh
my sync
my ai <harness>
```

```sh
my ai --new-session <harness>
my session status
my ai -r <session-id> <harness>
my session finish <session-id> --land
```

```sh
my sync --push --print
my sync --push
```

Explain that humans can provide raw context: paste it into the harness conversation and let the agent select the appropriate deeper command surface.
Do not teach the full content, fleet, catalog, or admin CLI during onboarding.

### Finish and preserve boundaries

After required tools and policy gates are handled, setup/doctor are verified,
and the operator confirms the walkthrough and first normal launch worked, run
`my onboarding --complete` and `my onboarding --status`. Completion records local
tour state only; never mark it early or treat an installed executable as proof
of a successful interactive launch.

Use validated `my` commands; never hand-edit manifests or generated files.
Never collect or store literal secrets. Before any publication, run validation,
setup, doctor, and applicable compile gates; show `my publish --print` and obtain
explicit approval before `my publish`. Local setup authorization is not
publication authorization.

If the operator asks to file an issue about a generic, public-safe CLI problem,
file it in the requested project tracker. Do not substitute a personal scratch note
or memory; clarify only when the target or privacy boundary is ambiguous.

## Tips

- Launch harnesses with `my ai <harness>` for base inspection/admin work, or
  `my ai --new-session <harness>` for isolated content work. If you are
  already inside a session, plain `my ai <harness>` keeps launching from that
  session; use `--no-session` only to ignore the current session.
- Data-returning commands accept `--json`; structured errors carry a concrete
  remediation command — read it and follow it.
- To record what happened in a meeting, use `my meetings add` and then
  `my sync --push` to publish it, rather than editing files and pushing by hand.
- To record a resolved support problem, use `my support add` with anonymized
  body text; put linkable attribution in frontmatter — the canonical customer
  ID, every applicable device, order, or asset identifier (`--identifier`,
  repeatable), and the org members involved (`--claimed-by` for who worked it,
  `--observed-by` for others) — so recurrence on the same equipment or by the
  same people is discoverable later. Leave `approved_by` empty unless the
  operator explicitly approves the record.
- To look up a deployed instance, prefer `my fleet get <id-or-identifier>` —
  any sales order, functional location, serial, or hostname resolves — and use
  the related support records it lists. Before substantive fleet work,
  continue a relevant support record from that list or create a new dated
  anonymized one with `my support add`; put the fleet record id and every
  useful device, order, or asset identifier on the support record with repeated
  `--identifier` flags. For markdown fleet records, record workflow
  transitions with `my fleet set <id> status=<value>`, then publish with the
  suggested `my sync --push --message` command so each transition stays a
  readable git commit. For service-backed records (`get` shows a
  `service:` surface), use `my fleet transition <id> <operation>`; the change
  is live and there is nothing to publish.
- For a service-backed fleet, publish an incident record before adding its
  reference with `my support link <id> --record <stable-id>` (repeat `--record`
  for each explicitly selected fleet record). The current record bytes must be
  on the workspace's canonical default branch. The command sends only the
  incident ID, never its body, and repeated calls create no duplicate. It does
  not run automatically when creating or publishing a record. If a later link
  fails, inspect the completed links reported in the output before retrying.
- This skill is installed and kept current by the `my` CLI itself; do not
  hand-edit the installed copy.
