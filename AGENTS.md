# kipitid

Design doc: `docs/design.md` — read before architectural changes. Roadmap in "Phases". `README.md` has the
configuration and the API: keep it current with every change.

The repo holds the kipitid server and the Go modules the apps import, each with its own `go.mod` so an app pulls in
nothing else:
- The server (root module `github.com/kipit-labs/kipitid`): one Go binary, SQLite, the React app (`web/app/`)
  embedded. Accounts, sessions, invites, password resets, bans, admins, passkeys, TOTP, audit log, OpenID Connect
  provider.
- `social/`: the friend, block, visibility, kudos and comment rules (`social`), the contract every storage adapter passes and
  an in-memory store (`socialtest`), the shared spaces' (`social/spaces`), the shared `/api/social/*` routes (`socialhttp`).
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
  `types:check` scripts pass. `web/app` takes it from there (`file:../accounts`, built first by `make ui-deps`), not
  from npm; the other apps take the published one.
- `client/`: connecting an app to kipitid: the sign-in handlers and sign-out URL (`client`), a fake provider for the
  apps' tests (`clienttest`). go-oidc and `golang.org/x/oauth2` only (depguard); the root module `replace`s it with
  `./client`, so `cmd/kipitid/journey_client_test.go` signs in to an app with it through the real `wire()`.

## Read first
Each module's rules are in its own file. Open it before you plan or change anything there: some agents load only this
one.

| Working on | Read |
|---|---|
| `social/`, `web/social/` | `social/AGENTS.md` |
| `accounts/`, `web/accounts/`, `internal/usecase/auth`, or anything about sign-in, sessions, passkeys, second factors, invites, resets, bans, admins or the audit log, wherever the code is | `accounts/AGENTS.md` |

Both modules are imported by the apps: a renamed or removed exported type, route or JSON field breaks them (`feat!:` /
`fix!:`).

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
- The website's demo is this server built for WebAssembly (`cmd/kipitid/demo_js.go`, `web/app/src/demo`): everything
  `wire()` reaches must build with `GOOS=js GOARCH=wasm` (`make demo`). Never fake a route for it: its made-up people do
  what the audit log says through the API (`web/app/src/demo/seed.ts`).

## Both
- Files stay under 500 lines (revive, oxlint); split by concern, not by size. Comments only for the why.

## Testing
A change is done when `make cover`, `make e2e` and `make lint` pass, run, not assumed (they cover the server and the
`social`, `client` and `accounts` modules; `web/social` and `web/accounts` have their own scripts).

Server, five layers, each one required for what it covers (the modules' layers are in their own `AGENTS.md`):

| Layer | Where | Covers |
|---|---|---|
| Unit | `internal/usecase/*/*_test.go`, fakes in each `fakes_test.go` | the account, admin and provider rules, edge cases, storage failures |
| Adapter integration | `internal/infrastructure/*/*_test.go` (SQLite in a temp dir, SMTP on a local listener) | SQL, migrations, mail, age |
| HTTP contract | `internal/delivery/*/*_test.go`, `cmd/kipitid/routes_test.go` (`routeAccess`) | status codes, error codes, cookies, CSRF, headers, who may call each route |
| API end to end | `cmd/kipitid/journey*_test.go`: the real `wire()` over HTTP on SQLite, only email faked; OIDC with zitadel's `rp` as the app, kipitid reached as `http://kipitid.test` | user journeys across every layer |
| UI end to end | `web/app/e2e/*.e2e.ts` (Playwright): the real binary, WebKit at iPhone size and desktop Chromium; `e2e/rp.ts` is an app signing in through it | user journeys in a browser, phone layout, uncaught page errors |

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
`make dev-mail` / `make dev-api` / `make dev-web` / `make demo` / `make e2e-demo` / `make test` / `make cover` / `make lint` / `make e2e` (Playwright in
its Docker image; `ARGS=` passes options) / `make build` / `make docker`. Each of test, cover and lint has a `-server`,
a `-social`, a `-client` and an `-accounts` part. `go:embed` needs `web/app/dist`: `make ui-stub` makes a placeholder.

Skills (`.agents/skills/`): `feature`, `fix`, `release`.
