# AGENTS.md

GlueOps/manual-approval is a GitHub Action that pauses a workflow until listed approvers approve it by commenting on an issue the action opens. It is a hardened fork of [trstringer/manual-approval](https://github.com/trstringer/manual-approval) (MIT). The goal of the fork: pinning `GlueOps/manual-approval@<commit-sha>` pins every byte that runs.

## Repo map

| Path | What it is |
|---|---|
| `action.yaml` | Action definition. `runs.image: Dockerfile`: the runner builds the image from this repo on every run. |
| `Dockerfile` | The image consumers run. Base images pinned by digest; Go modules come from `vendor/`. |
| `main.go`, `approval.go`, `approvers.go`, `constants.go`, `approvalstatus.go` | The action (Go). |
| `*_test.go` | Unit tests against an `httptest` fake. Never call the real GitHub API from tests. |
| `vendor/`, `go.mod`, `go.sum` | Committed dependencies. `vendor/` is what ships. |
| `tools/Dockerfile` | Pinned dev/CI images (Go toolchain, golangci-lint) used by the Makefile. Not shipped. |
| `.github/workflows/` | CI, CodeQL, dependency review, Scorecard. |
| `renovate.json` | Repo rules for the org's Renovate bot (dependency update PRs). |

## Build and test

Everything runs in Docker; nothing needs Go installed on the host. Bind mounts need a path the Docker daemon can see.

```sh
make tidy        # go mod tidy + go mod vendor (writes go.mod, go.sum, vendor/)
make tidy-check  # fails if go.mod, go.sum or vendor/ differ from a fresh tidy + vendor
make test        # go vet + go test -race
make lint        # golangci-lint
make build       # docker build -t manual-approval:dev .
```

CI runs the same targets, plus a smoke job that runs the image and the action (`uses: ./`) with bad input.

## Rules

- **Credits stay.** Never remove or alter the copyright notices in `LICENSE`, the credits to Thomas Stringer and the upstream contributors, or the "Forked from" notes in `README.md`. Add GlueOps lines; don't replace theirs.
- **No published image.** `action.yaml` must keep `image: Dockerfile`. CI fails on any `docker://` reference.
- **Pin everything.** Base images by digest (`name:tag@sha256:…`, multi-arch index digest); GitHub Actions by full commit SHA with a `# vX.Y.Z` comment; dependencies vendored. After changing `go.mod`, run `make tidy` and commit `vendor/`. Keep the Go version in `Dockerfile` and `tools/Dockerfile` the same (CI checks).
- **Never use `pull_request_target` or `workflow_run`.** CI builds and runs PR code; it must never get a write token or secrets.
- **Commits and PRs.** Squash merge only. The PR title is the commit, so it must be a Conventional Commit (`feat:`, `fix:`, `build:`, `ci:`, `docs:`, `refactor:`, `test:`, `chore:`, and Renovate's `deps:`).
- **Releases** (once release-please is added): the PR title is the changelog entry, and only `feat`, `fix` and `!` changes cut a release. Put breaking-change text in a `BEGIN_COMMIT_OVERRIDE` … `END_COMMIT_OVERRIDE` block in the PR body; release-please reads that block instead of the squash message. Don't hand-edit `CHANGELOG.md`, `version.txt` or `.release-please-manifest.json`.
- **Who merges.** AI agents open PRs; a human merges. Agents never merge, push to `main`, or rewrite pushed history.
- **Consumers pin release SHAs.** There is no moving `v1`/`v2` tag. Docs tell users to pin the commit SHA a `vX.Y.Z` release tag points to (a SHA from a fork also resolves under this repo's name).
- **Keep the Go module path** `github.com/trstringer/manual-approval`, so upstream fixes cherry-pick cleanly.

## Tracking upstream

Check [upstream](https://github.com/trstringer/manual-approval) by hand from time to time and cherry-pick fixes worth having (`git remote add upstream https://github.com/trstringer/manual-approval`). There is no automated sync. Cherry-pick with `git cherry-pick -x`, and keep `Co-authored-by: <upstream author>` and a link to the upstream commit or PR in the squash message, so the original author keeps credit. Never take upstream's `action.yaml` image line, Dockerfile, or release process as-is.

## Decisions

Settled; reviewers shouldn't re-raise these.

- **Build from source** costs about 25–40s per job. ARC in Kubernetes mode can't build Dockerfile actions and is unsupported.
- **Builder image from `mirror.gcr.io`** (same digest as Docker Hub) because consumers can't `docker login` before the runner builds the action. Runtime egress: `mirror.gcr.io` and `gcr.io` only. Google gives no SLA for the mirror.
- **Container runs as root** (distroless static root variant). GitHub requires the default user for Docker actions.
- **Release-please** (GlueOps template, plain `vX.Y.Z` tags); the first fork release is v2.0.0.
- **Outcomes** (from v2): `approved` exits 0; `denied` exits 1, or 0 with `fail-on-denial: false`; `timed-out`, `cancelled` and `error` always exit 1. `0` for `minimum-approvals` means all approvers.
- **CodeQL uses host Go** via `actions/setup-go`, an accepted exception to "everything in Docker", because CodeQL traces a host `go build -mod=vendor` (manual build mode; autobuild would run `make`).
- **harden-runner removed.** CI holds no secrets; audit mode blocks nothing and block mode is a fragile allowlist.
- **No code owners or required approvals** on `main` for now (single maintainer). Revisit when a second maintainer joins.
- **Renovate, not Dependabot,** keeps dependencies current (the org-wide `public-glueops-renovatebot`, whose global config sets commit types: `deps:` for patch/digest updates, `feat(deps):` for minor/major). It updates the same image in both Dockerfiles in one PR, which keeps the CI Go-version check passing, and re-vendors Go modules; `renovate.json` adds `go mod tidy`. GitHub's Dependabot security alerts stay on as a repo setting.
- **Renovate PRs carry `[skip ci]`** (org config), so CI, including `tidy-check`, doesn't run on them by itself. Before approving one, push an empty commit (`git commit --allow-empty -m "ci: run checks"`) and wait for CI to pass; this matters most for PRs that change `vendor/` or a Dockerfile.
- **Retitle Renovate PRs before merging** (the PR title becomes the commit, and only `feat`/`fix` cut a release): `fix(deps):` for anything that ships (`go.mod`/`vendor/`, the root `Dockerfile`); `ci(deps):` or `build(deps):` for CI-only changes (GitHub Actions, `tools/Dockerfile`). Renovate's defaults (`deps:` for patches, `feat(deps):` for minors) would otherwise skip shipped security fixes and release CI-only bumps.
- **Accepted risks:**
  - The release-please App private key is an org secret visible to all GlueOps repos, so any org writer could read it from a branch workflow. Not raised on GlueOps/skills for now.
  - Base-image CVE fixes reach consumers only through a new release.
  - A hard kill (SIGKILL, lost runner) can leave an approval issue open.
- **Deferred:** comment-edit forgery (repo writers can edit an approver's comment); team lookups that fail fall back to a username; team pagination beyond 30 members; assignee fallback; permission-based and CODEOWNERS-based approvers; `GITHUB_TRIGGERING_ACTOR` for initiator exclusion.
