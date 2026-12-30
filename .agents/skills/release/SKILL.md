---
name: release
description: Cut a kipitid release — the server (`VERSION`), a UI package (`@kipit-labs/accounts`, `@kipit-labs/social`) or a Go module (`accounts`, `social`, `client`). Use when the user says "release", "cut a release", "deploy", or invokes /release [server|accounts-ui|social-ui|accounts|social|client] [version|major|minor|patch].
argument-hint: "[server|accounts-ui|social-ui|accounts|social|client] [patch|minor|major|X.Y.Z]"
disable-model-invocation: true
---

# Release

Each part has its own version and tags:

| Part | Version in | PR title | Tag | Made by |
|---|---|---|---|---|
| server | `VERSION` | `chore(release): X.Y.Z` | `X.Y.Z` | `release.yml`: image `ghcr.io/kipit-labs/kipitid`, GitHub release |
| accounts-ui | `web/accounts/package.json` | `chore(release): accounts-ui X.Y.Z` | `accounts-ui/vX.Y.Z` | `release-accounts-ui.yml`: npm, GitHub release |
| social-ui | `web/social/package.json` | `chore(release): social-ui X.Y.Z` | `social-ui/vX.Y.Z` | `release-social-ui.yml`: npm, GitHub release |
| Go module `accounts`, `social`, `client` | the tag only | none | `<module>/vX.Y.Z` | by hand, no workflow |

One part per PR. `release-pr.yml` refuses a version change without its title.

## Steps

1. **Pick the part.** From `$ARGUMENTS`, else list what changed since each part's last tag and ask. An app needs the Go
   module before the UI package that calls its new routes.

2. **Preflight** — stop and report if any fails:
   - on `main`, working tree clean, `git fetch --tags origin`, local `main` == `origin/main`
   - the part's last tag, never with `git describe` (it mixes the parts): `git tag -l '<glob>' | sort -V | tail -1`, with
     `[0-9]*.[0-9]*.[0-9]*` for the server, `<prefix>/v*` for the others
   - there are commits since then in the part's folder (server: `git log <last>..HEAD`)
   - `make cover`, `make lint` and `make e2e` green, plus the package's own scripts for a UI package

3. **Pick the version** from the conventional commits since that tag, unless given: any `!:` or `BREAKING CHANGE` →
   major (minor while below 1.0.0), any `feat` → minor, otherwise patch.

4. **Confirm with the user**: part, last → new version, the commit subjects, every breaking change with what each app
   must change. Wait for a yes.

5. **Release.**
   - Server or UI package: a branch `chore/release-<part>-X.Y.Z` changing only the version, a PR with the title above,
     `gh pr checks --watch`, then `gh pr merge --rebase --delete-branch`. Never push its tag by hand.
   - Go module: `git tag <module>/vX.Y.Z && git push origin <module>/vX.Y.Z` on the up-to-date `main`. A pushed module tag
     can't be taken back (the Go proxy keeps it): a bad one is fixed by the next.
   No AI attribution on the commit or the PR.

6. **Check it.** Watch the run (`gh run list --workflow <file> --limit 1`, `gh run watch <id> --exit-status`; on failure
   stop and show `gh run view <id> --log-failed`). Then the server's image: `docker manifest inspect
   ghcr.io/kipit-labs/kipitid:X.Y.Z`; a package: `npm view @kipit-labs/<name>@X.Y.Z version` (can lag a few minutes); a
   module: `go list -m github.com/kipit-labs/kipitid/<module>@vX.Y.Z` from outside the repo.

7. **Deploy** (server only, ask first: every app signs in through it). Prod runs on the homelab k3s cluster: ArgoCD
   auto-syncs `main` of `~/work/homelab/ops`, so the push is the deploy.
   ```sh
   cd ~/work/homelab/ops
   git status --porcelain            # must be empty, else stop
   git checkout main && git pull --ff-only
   docker buildx imagetools inspect ghcr.io/kipit-labs/kipitid:X.Y.Z --format '{{.Manifest.Digest}}'
   ```
   In `clusters/homelab/infrastructure/kipitid/deployment.yaml`, set the image to
   `ghcr.io/kipit-labs/kipitid:X.Y.Z@<digest>` (exact version and digest, never `latest`); `git diff` shows only that
   line. Then `git commit -am "chore(kipitid): bump image to X.Y.Z" && git push origin main`. ArgoCD can take a while to
   notice: `ssh mat@morpheus 'sudo -n kubectl -n argocd annotate application kipitid argocd.argoproj.io/refresh=hard
   --overwrite'`. Check the rollout there (`sudo -n kubectl -n kipitid rollout status deploy/kipitid`), then the public
   URL's `/api/health` answers 204 and one app still signs in. To roll back, pin the previous tag and digest the same way.

8. **Report**: part, version, release URL, what was published or deployed and the checks' results, and which apps should
   now bump it. Bumping an app is a PR in its repo, only when asked.
