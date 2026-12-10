# Manifests and Mounts

Manifests define the workspace contract. Mounts materialize Git-backed content
inside the umbrella.

## Manifest lifecycle

```sh
my init acme --name "Acme"
my publish
my manifests add acme <git-url>
my manifests list
my manifests sync acme
my manifests validate acme
```

The manifest repository is the control plane: it defines the workspace but is
not part of it. `my init` keeps it at the registry path, outside the
umbrella, so day-to-day work cannot accidentally edit `manifest.json`; admin
authoring commands write to a maintainer checkout through `--manifest-dir`.
Content lives in separate mounted repositories — `my init` scaffolds one at
`<umbrella>/workspace` — which also lets hosting permissions differ: admins
push the manifest, the whole organization pushes content.

Until `my publish` runs, the scaffolded mount's `git_url` is the content
repo's local path and every sync reports `local-only`. `my publish` creates
the private remotes, rewrites mount URLs to the published repositories, and
pushes; `my sync` refuses to publish a manifest that still references local
paths, and `my doctor` names each such mount.

For a fuller neutral reference, browse the
[Acme example workspace](https://github.com/fluxinc/my-cli/tree/master/examples/acme-workspace),
which keeps the manifest fixture and content fixture in separate directories.

When `my manifests sync` pulls or clones exactly one manifest, it also
reconciles generated guidance, umbrella MCP config, and launch-scoped skill
state for an existing matching umbrella. Derived state means generated guidance
(`AGENTS.md` and the `CLAUDE.md` pointer), umbrella-root `.mcp.json`, and
legacy global org-skill cleanup notices; `my ai` materializes the actual
organization skill loadout into each launch root. Use `--no-derived` for a
cache-only refresh when you know derived state is already current, or
`--umbrella DIR` to target a specific umbrella.

Manifests can also set the default sync publish policy and workspace behind check interval:

```json
{
  "sync": {
    "publish_policy": "auto",
    "workspace_check_interval": "90m"
  }
}
```

Allowed values are `auto`, `never`, and `pr`. The setting applies when
`my sync --push` is run; bare `my sync` stays pull-only. An explicit
`--publish` flag overrides it.
`my sync --scope all|local|content|manifest|repos` limits a run to local-only
changes, content mounts, manifest checkouts, or catalog repo clones
(`repos`).

The optional `sync.workspace_check_interval` defaults to `2h`. Users can
override it with `MYCLI_WORKSPACE_CHECK_INTERVAL`. Use `0` or `off` to
disable the [workspace behind warning](./sync-and-doctor.md#workspace-behind-warning).

## Organization contract

A manifest can add short, binding rules to the generated guidance with a
top-level `contract` list:

```json
{
  "contract": [
    "Continue an existing relevant support record or create a new dated record when working on any fleet member."
  ]
}
```

Each entry must be a non-empty, single-line rule, with no duplicates. The rules
render as an `## Organization Contract` section in generated `AGENTS.md`,
between the public baseline and any manifest guidance fragments, so every
harness sees them as obligations rather than background reading. A growing
contract can move to a file in the manifest repo instead:
`guidance/contract.md`, one `- rule` per line with optional `## ` groups.
`my admin contract migrate` points `contract_source` at it and keeps the inline
`contract` list as a copy older `my` releases read, so no member has to
upgrade first. Inspect the rules
in force with `my contract list` or `my contract show`, and edit them with
`my admin contract add|remove|replace|migrate`. Longer narrative guidance still belongs in
`agent_guidance.paths` fragments. See
[Guidance and Contract](./guidance-and-contract.md) for the full picture.

## Governance policy declarations

Governance is opt-in. Each policy points at one committed document in a mount
and binds its version to a digest:

```json
{
  "governance": {
    "policies": [
      {
        "id": "release-policy",
        "title": "Release policy",
        "mount": "handbook",
        "path": "policy/release.md",
        "version": "2026-08",
        "sha256": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
        "acceptance": "required",
        "summary": "Rules for preparing and approving a release.",
        "topics": ["releases", "deployment approval"],
        "roles": ["operator"]
      }
    ]
  }
}
```

An empty `roles` list is universal. `summary` is optional, one line, and at
most 240 characters; `topics` is an optional deduplicated list of at most 32
one-line entries of at most 80 characters each. Prefer
`my admin policy add` over hand editing: registered authoring derives the
digest from committed upstream bytes and proposes an isolated manifest PR.
See [Governance](./governance.md).

## Mount lifecycle

```sh
my mounts list
my mounts add handbook
my mounts sync --all
my mounts remove handbook --print
```

Required and default mounts are synced during onboarding. Optional mounts are
selected on demand and recorded in umbrella state. Code repositories are not
mounts: they live in `catalog/repos.json` and are cloned under `repos/<id>`
with `my repos add <id>` (legacy `products/` checkouts auto-migrate at
`my setup`).

Content mounts can be broad, such as a handbook, or narrow, such as meetings or
support. A support mount is intended for private anonymized records that capture
problem, context, solution, validation, and feature signals for later search.
A fleet mount is a registry rather than a journal: one record per deployed
instance, keyed by a stable id, updated in place with `my fleet set`, with
state history carried by the record's git log. (When fleet is bound to a
service, the service holds the records and their history; see
[Records](./records.md#service-backed-fleet).) Its own repo gives
remote-access and commercial fields a tighter access boundary than the
handbook.

## Sparse content

Content mounts can use sparse include paths so only the relevant subtree
lands in the umbrella.

## Catalog and customer commands

```sh
my products list
my repos list
my customers list
my customers add <domain|slug>
```

Products are business catalog entries; each may link the repos that implement
it (`repos: ["<repo-id>"]`) and reference related manifest skills. Repos are
the organization's repositories in `catalog/repos.json`, cloned on demand with
`my repos add <id>`. Cloning a catalog repo does not let that repo inject
organization-namespaced skills. Customers are mounted workspace records under
`customers/*.md`, so `my customers list` and `my customers add` follow the
data-plane mount rather than the manifest catalog.
