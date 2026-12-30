---
name: feature
description: Build a kipitid feature end to end — explore, plan and ask, implement, test for real, report coverage in the PR. Covers the server, the social, accounts and client modules and their UI packages. Use when the user asks for a new feature or invokes /feature <description>.
---

# Feature

Four phases, in order. Never skip the questions or the real-usage tests.

## 1. Explore and plan

- Read `AGENTS.md`, then `social/AGENTS.md` or `accounts/AGENTS.md` when its "Read first" table says so, the part of
  `docs/design.md` the feature belongs to, and the code it touches.
- Decide where it lives. A rule about accounts, sessions, second factors or the audit log goes into the `accounts`
  module, its screens into `web/accounts`; friends, visibility, kudos and comments into `social` and `web/social`. The
  server and `web/app` keep only what is kipitid's own (OIDC, apps, branding, providers).
- Write a plan: what changes where, the PR split (multi-step work = a `gh stack`, one `feat/...` branch per step), what
  each app importing a module or package must change, and the real-usage test list for phase 3.
- **Ask before implementing.** List every open question, ambiguity and contradiction (with the rules, `docs/design.md`,
  existing behavior, or the request itself) with AskUserQuestion, wait for the answers, then start. A plan with zero
  questions is suspicious: say why nothing is unclear.

## 2. Implement

Follow the rules of the files read in phase 1, tests first. Then:

- A changed `wire.go`: `pnpm types` in the package generated from it (`web/social`, `web/accounts`).
- A new route goes into `routeAccess`, a new user-facing flow into both end-to-end suites, a new page into
  `web/app/e2e/pages.e2e.ts`.
- `README.md` (configuration, API, module docs) and `docs/design.md` when behavior or the plan changes.
- `make cover`, `make lint` and `make e2e` green, plus `typecheck`, `lint`, `test`, `build` and `types:check` in each UI
  package touched, before phase 3.

## 3. Test in real usage

- `make dev-mail` (Mailpit, http://localhost:8025), `make dev-api` and `make dev-web`. `dev-api` keeps its data in
  `./data` (git-ignored): move an existing one aside rather than deleting it. The setup token is `dev-setup-token`.
- Drive it through the API (curl with a cookie jar) and a real browser, at iPhone width first, in light and dark, in
  English and French, as an admin, a member and signed out.
- A change to signing in is also tried from an app: `e2e/rp.ts` signs in through kipitid as one.

For each case record what you did, expected and actual. Failures are fixed and retested, not just reported.

## 4. Report

In the PR description (the last PR of a stack), under `## Testing`:

```markdown
## Testing

`make cover` / `make lint` / `make e2e`: green. `web/accounts` scripts: green.

| # | Case | How | Expected | Result |
|---|------|-----|----------|--------|
| 1 | Sign in with a wrong password | POST /api/auth/login | same answer as an unknown email | ✅ |

Apps: <nothing to change | what each app importing the module or package must change>.
Not covered: <case> — <why>.
```

✅ works, ❌ broken, ⚠️ works with a caveat. In the final message, repeat only the counts, the ⚠️/❌ rows and the PR link.
