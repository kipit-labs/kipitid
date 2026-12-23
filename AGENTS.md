# kipitid

Design doc: `docs/design.md` — read before architectural changes. Roadmap in "Phases". `README.md` has the
configuration and the API: keep it current with every change.

The repo holds the kipitid server and the Go modules the apps import, each with its own `go.mod` so an app pulls in
nothing else:
- The server (root module `github.com/kipit-labs/kipitid`): one Go binary, SQLite, the React app (`web/app/`)
  embedded. Accounts, sessions, invites, password resets, bans, admins, passkeys, TOTP, audit log, OpenID Connect
  provider.
- `social/`: the friend, block, visibility, kudos and comment rules (`social`), the contract every storage adapter passes and
  an in-memory store (`socialtest`), the shared `/api/social/*` routes (`socialhttp`).
- `web/social/`: `@kipit-labs/social`, the React UI on those routes; its JSON types are generated from `social` (tygo),
  so a changed JSON field means `pnpm types` there. Done when its `typecheck`, `lint`, `test`, `build` and
  `types:check` scripts pass.
- `accounts/`: the account rules kipitid runs on and the apps will (`accounts`: first admin, sign-up, sign-in,
  sessions, invites, resets, bans, admins, passkeys, TOTP, audit log), the contract every storage adapter passes, an
  in-memory store and fakes of the ports (`accountstest`), the account routes every app serves (`accountshttp`).
  Being built (#74).
- `web/accounts/`: `@kipit-labs/accounts`, the React UI on those routes (sign-in, sign-up, the account page, the
  admin's members and invites); its JSON types are generated from `accounts/wire.go` and `accounts/accountshttp/wire.go`
  (tygo), so a changed JSON field means `pnpm types` there. Done when its `typecheck`, `lint`, `test`, `build` and
  `types:check` scripts pass. `web/app` takes it from there (`file:../accounts`, built first by `make ui-deps`) until
  it is published.
- `client/`: connecting an app to kipitid: the sign-in handlers and sign-out URL (`client`), a fake provider for the
  apps' tests (`clienttest`). go-oidc and `golang.org/x/oauth2` only (depguard); the root module `replace`s it with
  `./client`, so `cmd/kipitid/journey_client_test.go` signs in to an app with it through the real `wire()`.

## Server rules
- Clean architecture, dependencies point inward: `internal/domain` (entities, ports, errors) has no framework imports;
  `accounts` (the module), `internal/usecase/auth` and `internal/usecase/provider` hold every rule; `internal/infrastructure` the adapters
  (SQLite with bun, age; bcrypt, SMTP and WebAuthn are the module's packages); `internal/delivery/http` the stdlib `ServeMux` handlers, `internal/delivery/oidc`
  the OpenID Connect routes. Wiring only in `cmd/kipitid/main.go` (`wire`). depguard in
  `.golangci.yml` enforces it: never `//nolint` it, fix the dependency.
- OpenID Connect: zitadel's `op` does the protocol, only in `internal/delivery/oidc` (depguard denies
  `github.com/zitadel/oidc` elsewhere, tests aside); never hand-roll protocol code. That package only translates: the
  rules (clients, PKCE S256, single-use codes, claims by scope, key rotation) are in `internal/usecase/provider`, the
  session checks in `auth.Authenticate`. Standard scopes give standard claims only; kipit-specific claims go behind
  the `kipit` scope, groups behind `groups`, so any OIDC app can be a client. Signing keys are sealed with
  `domain.Encryption` (age, `KIPITID_SECRET_KEY`). How a user signed in (`amr`) comes from `provider.Methods(session)`, which reads `Session.AMR`; `acr` is
  `provider.ACR(amr)`. TOTP secrets are sealed with the same key (`auth.Options.Secrets`): none, no authenticator apps.
  An OIDC route goes into `routeAccess` too, and a flow change into `journey_oidc_test.go` and `e2e/oidc.e2e.ts`.
- Interfaces only where the code meets the outside (database, mail, password hashing, encryption), declared in `domain`.
- Schema changes are goose migrations in `internal/infrastructure/sqlite/migrations`, additive; STRICT tables, TEXT
  ULIDs, UTC times. No destructive migration without asking.
- Security is the product: tokens (sessions, invites, resets) are stored as SHA-256 only and shown once; a wrong
  email and a wrong password look the same; every security event (sign-ins, failures, locks, password changes, bans,
  group changes, deletions, invites, session revokes) goes to `audit_events`. A new one is an `AuditKind` with a
  translation: the module's in `web/accounts` (`admin/audit-kinds.ts`), kipitid's in `web/app` (`features/admin/Audit.tsx`). Free text going into the log is capped (`Service.Record`). Links carry tokens in the fragment (`#token=`).
  Unauthenticated routes answer the same whatever the account: mail they trigger goes out in the background.
  Rules about the last admin are conditions of the write itself (SQL), never a check before it.
- Every route is behind `accountshttp`'s `Protect` (session, CSRF, `no-store`) unless public in `accountshttp`
  (`Public`) or in kipitid's `publicRoutes`; admin checks are in the usecase, before any other check, so a member
  learns nothing.
- Admins are the `admin` group; an admin may grant `domain.Groups` and the apps' declared `<client>:<name>` groups
  (`provider.Groups`, `auth.Options.Groups`).
- Second factors (`accounts/mfa*.go`, `passkeys.go`): every `/api/admin/*` route goes through
  `Service.AdminAccess` in `Protect` (admin, then a second factor, then one passed within `AdminMFAWindow`), and
  `TestAdminRoutesNeedMFA` holds every admin route to it. A sign-in that finds a second factor returns
  `*auth.SecondStep`, never a session: a new caller of `Login`/`ResetPassword` handles it (it fails closed). Sessions
  keep how they signed in (`Session.AMR`, RFC 8176) and when a second factor last passed (`Session.MFAAt`). The
  WebAuthn library stays in `accounts/passkeys` behind `domain.WebAuthn`; `passkeystest.Authenticator` is a
  software passkey for adapter and journey tests. Time comes from `wire(..., now, ...)`: journeys advance it (TOTP
  codes work once per 30-second step).
- UI components come from `@kipit-labs/kipitidy` (imported per file), the social ones from `@kipit-labs/social`, the
  account ones (sign-in, account page, members, invites, audit log) from `@kipit-labs/accounts`: a change to those screens goes
  there, for every app, and `web/app` keeps only what is kipitid's (OIDC screens, apps, branding, providers).
- Every UI string goes through react-i18next, in both `web/app/src/locales/en/` and `fr/` (`app`, `auth`, `admin`, `errors`.json, merged into one namespace; French plurals need
  `_many` too); API errors carry a `code` with a translation (`errors.<code>`). Tests enforce both
  (`TestErrorCodesTranslated`, `catalogs.test.ts`). The accounts package's strings are in its `accounts` namespace;
  `locales/*/accounts.json` overrides the few kipitid words differently, and `errors.<code>` here wins over the
  package's.
- Mobile first: the app must work on an iPhone (WebKit).

## Social module rules
- `social` is standard library only and stays on Go 1.22 (apps must not need a newer toolchain), enforced by depguard
  in `.golangci.yml`; never `//nolint` it, fix the import. The rules (`social` itself) know nothing of HTTP or test
  helpers.
- The rules live in `social`; storage stays in each app (its SQL, migrations, feed query), behind `social.Repo` and
  `social.InteractionRepo`. Adapters return or wrap `social.ErrNotFound` / `social.ErrConflict`.
- JSON types, their consts and the error codes live in `social/wire.go` and nothing else does: the UI generates its
  TypeScript from that file. The same goes for `accounts/wire.go` and `accounts/accountshttp/wire.go`
  (`TestWireCodesAreCodes` checks their codes are the `Codes`).
- User-facing errors are `*social.Error` with a stable `code`, listed in `social.Codes`; the apps map them to their
  own error type and translate each code. A new code is a change the apps must follow.
- Sessions and the error JSON stay the app's: `socialhttp.Options` brings `CurrentUser` and `WriteError`. App data
  (hike counts, records…) never comes in.
- A renamed or removed exported type, route or JSON field is `feat!:`/`fix!:`, and the PR says what each app must
  change. Modules are tagged on their own (`social/v0.1.0`).

## Accounts module rules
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

## Both
- Files stay under 500 lines (revive, oxlint); split by concern, not by size. Comments only for the why.

## Testing
A change is done when `make cover`, `make e2e` and `make lint` pass, run, not assumed (they cover the server and the
`social`, `client` and `accounts` modules; `web/social` and `web/accounts` have their own scripts).

Server, five layers, each one required for what it covers:

| Layer | Where | Covers |
|---|---|---|
| Unit | `internal/usecase/*/*_test.go`, fakes in each `fakes_test.go` | the account, admin and provider rules, edge cases, storage failures |
| Adapter integration | `internal/infrastructure/*/*_test.go` (SQLite in a temp dir, SMTP on a local listener) | SQL, migrations, mail, age |
| HTTP contract | `internal/delivery/*/*_test.go`, `cmd/kipitid/routes_test.go` (`routeAccess`) | status codes, error codes, cookies, CSRF, headers, who may call each route |
| API end to end | `cmd/kipitid/journey*_test.go`: the real `wire()` over HTTP on SQLite, only email faked; OIDC with zitadel's `rp` as the app, kipitid reached as `http://kipitid.test` | user journeys across every layer |
| UI end to end | `web/app/e2e/*.e2e.ts` (Playwright): the real binary, WebKit at iPhone size and desktop Chromium; `e2e/rp.ts` is an app signing in through it | user journeys in a browser, phone layout, uncaught page errors |

Social module:

| Layer | Where | Covers |
|---|---|---|
| Unit | `social/*_test.go`, on `socialtest.Fake` | the rules, edge cases, storage failures |
| Adapter contract | `socialtest.Run`, `socialtest.RunInteractions` (run here on the fake, in each app on its store) | what every `Repo` / `InteractionRepo` must do |
| Feed visibility | `socialtest.VisibilityCases` (checked against `CanView` here, against each app's feed SQL there) | who sees what, in Go and in SQL alike |
| HTTP contract | `social/socialhttp/*_test.go` (`httptest`) | routes, status, JSON bodies, signed-out access |

Accounts module:

| Layer | Where | Covers |
|---|---|---|
| Unit | `accounts/*_test.go`, on `accountstest.Fake` with an app-like user type, a hand-moved clock | the rules, edge cases, storage failures |
| Adapter contract | `accountstest.Run` (run here on the fake, in each app on its store) | what every `Repo` must do |
| Kipitid contract | `accountstest.RunKipitid` (here on the fake, in each app on its `Kipitid[U]` storage) | joining synced people, handing an account over, leaving kipitid and coming back |
| HTTP contract | `accounts/accountshttp/*_test.go` (`httptest` on `accountstest.Fake`, an app-like user type and app routes) | status and error codes, cookies, CSRF, headers, signed-out and member access to every route, limiters, client IP, routes Options turn off, hooks |

- A new route goes into `routeAccess`; a new user-facing flow adds or extends a journey in both end-to-end suites
  (API, and UI for what users click). A new page is opened by `e2e/pages.e2e.ts`, with data in it.
- UI tests find elements by role and label, never by CSS class or test id: an element a test cannot find by name is
  an accessibility bug. They wait on state or responses, never on timeouts. Any uncaught page error fails the test
  (`e2e/fixtures.ts`). Each test makes its own accounts, deleted after, from a client IP of its own (`X-Real-IP`), so
  the per-IP sign-in limiter never mixes tests. The admin's session (with its second factor) is made once by
  `e2e/global-setup.ts` and shared; `e2e/totp.ts` computes codes. Passkey tests use Chromium's virtual authenticator
  (CDP), so they skip on WebKit.
- Write the test first and watch it fail for the right reason. Table tests.
- Never weaken, skip or delete a test, add `//nolint`, or lower a coverage floor to get green. If a test is wrong, fix
  it in its own commit and say why in the PR.
- Tests are deterministic: no sleeps, no real network; time comes from an injected clock; races are staged by
  wrapping the fake.
- `COVERAGE_FLOOR`, `SOCIAL_COVERAGE_FLOOR`, `CLIENT_COVERAGE_FLOOR` and `ACCOUNTS_COVERAGE_FLOOR` (Makefile) only go up: raise them when
  coverage does.
- Frontend logic (formatting, parsing) gets vitest tests next to it.
- A new e2e test runs repeated before it is trusted: `make e2e ARGS="--repeat-each 5"`; `retries: 0`.

## Commands
`make dev-mail` / `make dev-api` / `make dev-web` / `make test` / `make cover` / `make lint` / `make e2e` (Playwright in
its Docker image; `ARGS=` passes options) / `make build` / `make docker`. Each of test, cover and lint has a `-server`,
a `-social`, a `-client` and an `-accounts` part. `go:embed` needs `web/app/dist`: `make ui-stub` makes a placeholder.
