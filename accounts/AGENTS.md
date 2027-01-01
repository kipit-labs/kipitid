# Accounts module

For `accounts/`, `web/accounts/`, and `internal/usecase/auth`, which embeds the module.
Read with the root `AGENTS.md`, whose rules hold here too (security, testing, files under 500 lines).

## Rules
- `accounts`, `accountshttp` and `accountstest` are standard library only (depguard): password hashing, mail, WebAuthn
  and sealing TOTP secrets are ports. The rules know nothing of HTTP, of `accountstest` or of the adapters.
- The adapters are packages of their own (`security`, `passkeys`, `smtp`), so an app builds only those it imports. What
  they sealed or stored must stay readable: the tests holding the apps' old values never change.
- It is kipitid's own account rules: `internal/usecase/auth` embeds `*accounts.Service[domain.User]` and keeps only
  what is kipitid's (providers, branding, app groups, the profile). A rule about accounts, sessions, second factors or
  the audit log goes into the module, with its test there.
- Signing in at a provider is the module's, for kipitid's outside providers and an app's home provider (`Options.Home`)
  alike; the protocol never is: the app verifies the ID token (go-oidc in `infrastructure/federation` behind the
  `Federation` port, or the `client` module) and hands over an `accounts.Identity`. The module trusts no `amr` or admin
  it didn't take from there: a provider's sessions are `ext`, their admin is `Session.Admin`, for that session only.
  A home account's second factor is the provider's (`Identity.MFA`, at its `auth_time`): it adds none here
  (`at_provider`), and `AdminAccess` takes the provider's (`provider_mfa_required`, `reauth_required` past the
  window).
  What is an app's goes through ports and hooks: `Kipitid[U]` (its synced people, bans, sign-outs, owed links),
  `NeedsFresh` (kipitid's `GetAuthRequest`). Adding and removing providers stays in kipitid's server.
- `LocalOff` turns off every local way in (password, passkey sign-in, setup, sign-up, invites, resets): a new one
  checks it, with a case in `TestLocalLoginOff`.
- A full pass (`pass.go`, `Options.Pass`) stands in for a session on one request and is never one. A route of this package takes none
  unless it is in `passRoutes`, and only what concerns the app's own settings goes there (`TestPass`).
- AI agents (`agents.go`, `accountshttp/agents.go`; `docs/design.md`) are off without `Options.Agents`. Their storage is
  `AgentRepo`, not `Repo` (contract: `accountstest.RunAgents`), and an account's agents end with its sessions in
  `DeleteUserSessions`. The document a client names is fetched with `accountshttp.AgentDocument` only: anyone signed in
  picks its URL.
- The app's user type is the app's: it embeds `accounts.Account`, and `Service[U]`/`Repo[U]` are generic over it. The
  module reads and writes only the embedded part; storage stays in each app behind `Repo[U]`, returning or wrapping
  `accounts.ErrNotFound` / `ErrConflict`. kipitid's SQLite store passes `accountstest.Run`.
- Admin is the `admin` group in `Account.Groups`; the groups an admin may give are `Options.Groups`. The module names
  no app in what users see: emails, errors and logs take the app's words from `Options` (`Name`, `Brand`, `Pitch`,
  `KeyName`, `RecoveryCommand`, `SetupTokenName`, `ReservedUsernames`), never as a format string.
- Exported entry points keep the rules: only the module's second step (or the home provider's `Identity.MFA`) marks
  a second factor passed (`NewSession` refuses accounts with one), every way in and token check fails closed without
  `WithClient` (`TestNoClientEveryWayIn`), `New` panics without its required options.
- `accountstest.Run` checks every field through every getter and the last admin under concurrent writes: a new
  field the rules read, or a new getter, goes into it. Its `Fixture.Issuer` is a provider the store has (identities
  need one). `RunKipitid` is the contract of an app's `Kipitid[U]` storage; `accountstest.Kipitid` its fake. Second
  steps, ceremonies, provider flows and the setup token are in memory: one replica.
- User-facing errors are `*accounts.Error` with a stable `code`, listed in `accounts.Codes` (`domain.Error` is the
  same type). kipitid code telling error kinds apart uses `domain.IsKind`, which takes the modules' kinds too.
- The account routes are `accountshttp`'s (standard library only, never `accountstest` outside its tests: depguard);
  kipitid mounts them with its own error writer, `State` and `UpdateMe` hooks, and keeps only its own admin
  (branding, OIDC clients and apps, outside providers) in `internal/delivery/http`. A route an app may lack is left
  out by an `Options` flag (`routes.go`'s `needs`), with a case in `TestRoutesOff`; a new route goes into `routes`,
  public only when a token or credential in the request is what it checks, and into kipitid's `routeAccess`. The
  app's `U` goes out whole: its tests call `accountstest.NoSecrets`.
- A renamed or removed exported type, route or JSON field is `feat!:`/`fix!:`, and the PR says what each app must
  change. Tagged on its own (`accounts/v0.1.0`).

## Test layers
| Layer | Where | Covers |
|---|---|---|
| Unit | `accounts/*_test.go`, on `accountstest.Fake` with an app-like user type, a hand-moved clock | the rules, edge cases, storage failures |
| Adapter contract | `accountstest.Run` (run here on the fake, in each app on its store) | what every `Repo` must do |
| Kipitid contract | `accountstest.RunKipitid` (here on the fake, in each app on its `Kipitid[U]` storage) | joining synced people, handing an account over, leaving kipitid and coming back |
| HTTP contract | `accounts/accountshttp/*_test.go` (`httptest` on `accountstest.Fake`, an app-like user type and app routes) | status and error codes, cookies, CSRF, headers, signed-out and member access to every route, limiters, client IP, routes Options turn off, hooks |
