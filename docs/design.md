# kipitid design

One account for every kipit-labs app deployed together: a "world". kipitid signs people in (it is an OpenID Connect
provider) and holds the little data every app shares: who people are and who their friends are. Each app keeps its own
data (hikes, workouts) and a local copy of what it needs from kipitid. Built on the kipitiny pattern: one Go binary,
SQLite, the React app embedded.

| Topic | Decision |
|---|---|
| Backend | kipitiny pattern: Go, SQLite, bun, goose |
| OIDC provider | `github.com/zitadel/oidc/v3/pkg/op`, never hand-rolled |
| Owns | accounts, passkeys, TOTP, invites, bans, admin groups, profile, friendships |
| Does not own | anything one app alone needs: hikes, workouts, comments, kudos, visibility rules |
| Sign-in methods | password, passkey, + external OIDC providers (Google, Authentik, Pocket ID…) |
| Sync to apps | event log; kipitid pokes, the app pulls changes since its cursor |
| Transport | HTTP + JSON; request and response types live in the `client` module, which kipitid's server imports too. No NATS or gRPC: the SQLite event log is already durable and replayable, and both would add a service or a toolchain for a handful of calls |
| Clients (apps) | static, from config; kipitiny's template generates their secrets |
| Apps without kipitid | unchanged: own accounts and friends, or any external OIDC for sign-in only |
| UI | `@kipit-labs/kipitidy`, English + French |
| Colour | rose `#ff4fa3`, slot 0 (top of the K's spine) |
| Clients for now | kipitrek and kipitfit only. kipitiny is not one: it deploys the world and keeps its own operator accounts (its SSO can add kipitid as a provider by config, no code). Later apps (kipitsplit…) connect the same way |

## Three ways to run an app

| Setup | Sign-in | Shared friends and profile |
|---|---|---|
| App alone | its own passwords, as today | no |
| App + external OIDC (Authentik…) | that provider | no |
| App + kipitid | kipitid (which may itself use external providers) | yes |

The app knows which by its OIDC issuer's discovery document: kipitid adds `kipitid_changes_endpoint` to it. An app
pointed at any other issuer only uses it for sign-in.

```
Google / Authentik / Pocket ID …        sign-in methods (optional)
              │ OIDC (kipitid is the client)
           kipitid                       accounts · profile · friends · event log
              │ OIDC (kipitid is the provider) + changes API
   kipitrek · kipitfit · kipitsplit …    own data + local copy of people and friends
```

## What kipitid owns

- **Accounts**: email, verified email, password hash, passkeys, TOTP, sessions, invites, bans. The first account is the
  admin (setup token, as kipitfit).
- **Groups**: `admin` (admin everywhere) and an app's own `<client>:<name>` (`<client>:admin`, admin of one app), for
  the names its client declares. Sent in the `groups` claim; a `restricted` app signs in only admins and its groups'
  members. Shared groups (`family`) belong to no app: a `restricted` app lists those it lets in (`allowedGroups`), and
  they are in no claim. A restricted kipit app's sync holds only who may sign in; its epoch is a hash of the log's and
  of those people, so a change of access is a snapshot, which apps already handle, with nothing more to store.
- **Profile**: name, username, avatar, language (`en`/`fr`), unit (`kg`/`lb`), visibility default. Claims `name`,
  `preferred_username`, `picture`, `locale`, plus `kipitid_unit`. A username stays with the account that held it, after
  a rename or a deletion too (`usernames`), so it never passes to someone else.
- **Friendships**: one row per pair, requested by one side, accepted or pending; [blocks](#blocks-visibility-per-app-and-pictures-141-142-139).
- **Shared spaces**: who is in each and as what, never what is kept in one ([below](#shared-spaces)).
- **External identities**: (issuer, subject) linked to an account, as kipitiny's `sso_identities`.

Rule for anything new: it goes in kipitid only if it is about a person or between people, and two apps need it.

## Signing in through external providers

Ported from kipitiny's `internal/usecase/identity/sso*.go`. The admin adds a provider; each has a policy for an unknown
person:

- **link only** (default): they need an account or an invite; signed-in users link the provider from their account page.
- **create**: a first sign-in creates the account, optionally only for listed email domains (your own Authentik).

Identities are matched by (issuer, subject). An email is trusted only when the provider says `email_verified`, and
never links an existing account: its owner signs in and links the provider (password, and a recent second factor when
the account has one, as for changing factors).

Built (phase 5) as a port and an adapter: `domain.Federation` is the provider side, `infrastructure/federation` does
it with go-oidc and `golang.org/x/oauth2`, the rules are in `usecase/auth/external*.go`. Decisions:

- A provider's sign-in is `amr` `ext`, never kipitid's second factor: an account with one passes it after the
  provider, so admin rights (which need `mfa`) never come from a provider alone. `acr` is `kipitid:external` without it.
- The flow lives in the server's memory, keyed by the hash of its state, the state in an HttpOnly cookie: a callback
  works once, in the browser that started it.
- "The last way to sign in" (password, passkey, identity at an existing provider) is a condition of the `DELETE`
  itself, for unlinking and for removing a provider.
- An app's `prompt=login` / `max_age` asks the provider for a fresh sign-in and checks its `auth_time`; kipitid
  decides it from the app's request and the browser's session, never from the browser. The session then starts at
  kipitid's now, otherwise at the provider's `auth_time` (unknown: 30 days ago).
- For `create`, the email domain allow-list is the main defence: a provider signs in whoever it knows, so without
  domains it makes an account for anyone it has.
- An account without a password confirms changes to how it signs in by a fresh sign-in at one of its identities
  (kipitiny's `confirmSSO`), recorded on the session (`confirmed_at`, 15 minutes), never by its session alone.

## Apps as clients

Each app is a confidential OIDC client: `client_id`, its profile (`kipit` for a kipit app, `oidc` for any other),
one or two `client_secret`s (two during a rotation), exact redirect URIs, post-logout redirect URIs, changes-poke URL. Clients come from kipitid's config (env `KIPITID_CLIENTS`,
JSON), which the world template writes, and from the admin pages (`oidc` apps only, kept in `oidc_clients`); the
config's are read-only there. The README has the fields and the rules they are checked by.

```json
[{"id": "kipitrek", "profile": "kipit", "secrets": ["…"], "redirectURIs": ["https://trek.example.com/api/auth/oidc/callback"],
  "postLogoutRedirectURIs": ["https://trek.example.com/"], "poke": "http://trek:8080/api/kipitid/poke"}]
```

Done (phase 1): zitadel's `op` serves the code flow with PKCE S256 required, `state`, `nonce`, single-use codes (a
minute), `iss` in the authorization response (RFC 9207); no implicit or hybrid flow. Refresh tokens came later, for
`oidc` apps with `offline_access` (kipit apps keep their own sessions). First-party clients get no consent screen. ID and access tokens (JWT) last 10 minutes, RS256.
Standard scopes give standard claims; `groups` and the kipit-only `kipitid_unit` come with the `groups` and `kipit`
scopes, so a non-kipit app can be a client with the standard ones; an app sees `admin` and its own `<client>:…`
groups only. A sign-in request is bound to the browser that started it (a cookie, hashed with the request), so its
link is worthless elsewhere; `prompt=login`, `max_age` and `prompt=none` are honoured. Each address has a budget of
sign-in requests and of token requests with a wrong client secret, and the waiting requests are capped. The client JSON takes new fields additively
(unknown ones are refused, so each is added on purpose): `profile` (built, replacing the planned `firstParty` flag;
[generic-oidc.md](generic-oidc.md)), consent for `oidc` clients (built: `name`, `skipConsent`, grants revocable from
the account page), public clients (built: `public`, no secret, PKCE its proof, RFC 8252 redirects), refresh tokens
(built: `offline_access`, rotating, hashed, a family ended on reuse, revocation endpoint). Only `kipit`
clients get the `kipit` scope, `/api/v1` and a poke; `/api/v1` and `kipitid_changes_endpoint` exist only when one is
configured. A client without `profile` is `kipit`, with a warning at start, until 1.0.

On the app, three settings: `<APP>_OIDC_ISSUER`, `<APP>_OIDC_CLIENT_ID`, `<APP>_OIDC_CLIENT_SECRET`, plus
`<APP>_LOCAL_LOGIN=false` to hide the password form.

- First sign-in creates the local user, keyed by a new `users.subject` column (unique). Local primary keys stay as they
  are (UUID in kipitrek, ULID in kipitfit).
- `groups` (scope `groups`) sets `is_admin` on every sign-in.
- An existing local user is linked automatically when kipitid says the email is verified and it matches; otherwise the
  person signs in with their old password once to link. kipitid says `email_verified: true` once an emailed invite
  was accepted, a sign-up's emailed link opened, or a provider's verified email made the account; other accounts link by password.

## Sync: event log, poke, pull

kipitid appends every change to an `events` table with an increasing `seq`:
`user.upserted`, `user.deleted`, `user.banned`, `user.sessions_revoked`, `friendship.upserted`, `friendship.deleted`.

- `GET /api/v1/changes?after=<seq>` (client credentials): the events after the cursor, as full current rows, paged.
- After writing an event kipitid POSTs an empty poke to each client's poke URL. The poke carries nothing, so it needs no
  signature: the app reacts by pulling.
- The app also pulls every 5 minutes and on startup, so a lost poke only delays.
- Events are kept 30 days. A cursor older than that gets `410`, and the app pulls `GET /api/v1/snapshot` (all users and
  friendships) and starts again from its `seq`.

On the app:

- `user.upserted` makes or updates a local user row for every person of the world, signed in yet or not, so friendships
  have someone to point to. Rows with no sign-in yet show as "not on kipitrek yet".
- `user.deleted` deletes the user and their data, as the app's own account deletion does.
- `user.banned` and `user.sessions_revoked` delete their app sessions: a `user.sessions_revoked` with a `sid` (one
  kipitid session signed out) only those signed in from it. A ban also updates the row (`banned`), as its lifting
  does (a `user.upserted`): the app refuses a banned user's sessions.
- Friendships land in the app's existing table, so feeds and visibility stay plain SQL joins.

## Writes go to kipitid

The app's friend buttons call its own server, which calls kipitid's API with its client credentials and the acting
user's subject:

- `POST /api/v1/friendships` `{from, to}`, `POST /api/v1/friendships/accept`, `DELETE /api/v1/friendships`

The app then applies the change from the event, like any other, so there is one path for data.

The global settings (name, language, unit, visibility, picture) are edited on kipitid's account page only,
for every app: an app has no write for them (`PATCH /api/v1/users/{subject}` and `Puller.UpdateProfile` went in
`client` v0.4.0, once kipitrek and kipitfit stopped calling them), and gets them from the sync. Its settings page
links to `<issuer>/account?from=<client_id>`; kipitid resolves `from` to the app's first `postLogoutRedirectURIs`
(`GET /api/me/back/{id}`) and shows "Back to <app>". The link goes only to a page the operator registered for the
app, never to a URL the request brings: no open redirect. A restricted app's name and page are for those who may
sign in to it. kipitid is another origin than an installed PWA's, so on iOS the account page opens outside the
app's own window, and "Back to <app>" loads the app's web page there; how that looks is to check on a device (#27).

The home page (`/`) lists the apps the person may open, by the same rule that lets them sign in
(`OIDCClient.Allows`), so it can't disagree with it and nobody keeps a second list. It is no dashboard: no widgets,
status or bookmarks, which a homelab's own start page does. kipitid never fetches an app's icon: that would have the
server call addresses an admin types.

Write after read: the UI refetches as soon as the write returns, before kipitid's poke has made the app pull, so the
friend button would show the old state. `client.Friends` pulls (`Sync`) after kipitid answers and before returning: the copy has the change by then, and the sync stays its only writer. Applying the
returned relation locally was the other way, but it makes a second writer racing the sync. A pull failing after a write kipitid took is logged, not an error: the next poke brings
it.

> **Trust:** a client asserts which user acts. A `kipit` client's secret can act as any user on friendships, blocks and spaces, nothing
> else: not the profile, which only its owner edits at kipitid. Only the operator makes a client `kipit` (`KIPITID_CLIENTS`); any other (`oidc`) gets
> `403 first_party_only` here, so third-party apps can be clients without the user's own access token.

## Shared Go modules

The friend rules already exist twice: kipitfit's `usecase/social` and `domain/social.go` are a copy of kipitrek's, one
on `uuid.UUID`, the other on `string`. kipitid would be a third copy. They move into the kipitid repo as two nested
modules, each with its own `go.mod`, so an app importing them does not pull in zitadel or kipitid's server.

### `github.com/kipit-labs/kipitid/social`: the rules, standard library only

- `Visibility`, `Relation`, `Friendship` (IDs as `string`; kipitrek's adapter does `uuid.String()`), `RelationFor`,
  `CanView(visibility, relation)`.
- `Repo`, the storage interface: `Get`, `Create`, `Accept`, `Delete`, `ListConnections`, returning `social.ErrNotFound`
  / `social.ErrConflict` (adapters wrap their own).
- `Service`: `AddFriend` (request, or accept the one already received, with the concurrent-request retry), `RemoveFriend`,
  `Relation`, `CanView`. Errors carry the codes the apps already translate (`self_friend`).
- `EffectiveVisibility(item, owner)`: an item's own visibility, or its owner's when it has none.
- Interactions on an app's items (a hike, a workout): `Interactions` with `ToggleKudos`, `Comment`, `DeleteComment`
  (by its author or the item's owner), all gated by `CanView`; over an `InteractionRepo` the app implements on its own
  `kudos` and `comments` tables. The rules are shared, the data stays in the app.
- `socialtest.Run(t, newRepo)` and `socialtest.RunInteractions(t, newRepo)`: test suites every adapter runs
  (kipitrek's Postgres, kipitfit's SQLite, kipitid's), so storage cannot drift either. The services' current unit
  tests move here.
- `socialtest.VisibilityCases`: the table of (owner visibility, item visibility, relation → visible). Feeds filter
  visibility in SQL, which `CanView` cannot do; each app's feed integration test runs every case against its own
  query, so the SQL and the Go rule cannot disagree.

All social rules come from this module: friends, visibility, kudos, comments. Stays in each app: SQL and migrations,
the feed query itself, the HTTP handlers for its items, mapping errors to its own types, and what a profile shows.

Who runs the rules:

| Setup | Writes | Reads |
|---|---|---|
| App alone | `social.Service` over the app's repo | same |
| App + kipitid | `client.Friends`: forwards to kipitid, which runs `social.Service` over its repo | `social.Service` over the app's copy |

`client.Friends` embeds `social.Service` and only replaces `AddFriend` and `RemoveFriend`, so the app's handlers take one
interface (`socialhttp.Service`, which `socialhttp.Mount` serves) and `main` picks the implementation from the config.
Connected, the app's `Repo` writes are called only by the sync. Built: `Puller.Friends(svc)` maps the app's ids to
subjects (`People.Subject`, the reverse of `UserID`) and pulls after each write (below).

### `github.com/kipit-labs/kipitid/client`: connecting to kipitid

- OIDC login: `/api/auth/oidc/start`, `/api/auth/oidc/callback` handlers (go-oidc, as kipitiny), PKCE + state + nonce.
- The puller: poke handler, 5-minute loop, cursor stored by the app.
- An interface the app implements: `UpsertUser`, `DeleteUser`, `RevokeSessions`, `UserID`/`Subject`, `Subjects`,
  `Cursor`/`SetCursor`; friendships go through the app's `social.Repo`.
- `Friends` (above), `Puller.Linked` for the import (below). No profile write: it is edited at kipitid.
- `clienttest.NewKipitid`: the fake provider plus `/api/v1` on a world the test sets up (social's and kipitid's rules,
  an event per change, pokes when the test says), so the apps' journeys run connected without kipitid.

Both are tagged on their own (`social/v0.1.0`, `client/v0.1.0`); the apps bump them like any dependency.

### `social/socialhttp`: the same routes everywhere

`socialhttp.Mount(mux, svc, opts)` serves `/api/social/*` (people search, profile, connections, add, remove,
visibility) with the JSON types of `social`. `opts` brings the app's `CurrentUser(r)` and `WriteError(w, err)`, so
sessions and the error shape (`{code, message, params}`) stay the app's. kipitid mounts it too for its own pages. Its
HTTP contract tests live in the module; each app still lists the routes in its `routeAccess` test.

### `github.com/kipit-labs/kipitid/accounts`: an app's own accounts (#74)

An app's local accounts were written three times (kipitfit's `usecase/auth`, kipitrek's `usecase/account` + `auth`,
kipitchat next), and kipitid's own accounts are the fullest of them. So the module is kipitid's account rules,
moved out of `internal/usecase/auth` and made generic over each app's user type: kipitid runs on it first, then
kipitfit, kipitrek and kipitchat move onto it. The rules shared, the storage in each app, as with the friend rules.

- **The rules are standard library only**, as `social`. Password hashing (`Hasher`), mail (`Mailer`), WebAuthn
  (`WebAuthn`), sealing the TOTP secrets (`Secrets`), the audit log (`AuditRepo`, part of `Repo`) and the clock
  (`Options.Now`) are ports or options the app fills.
- **The adapters come with it, each in its own package** (`accounts/security`, `accounts/passkeys`, `accounts/smtp`;
  #82): the five apps had a copy each, and the copies had begun to differ in what they refused. An app builds only
  those it imports, so go-webauthn is in no binary without passkeys; depguard keeps the rules from importing them. In
  the same module, not one each, as a module more is a release more; the price is their versions in every app's
  `go.sum`, and go-webauthn's Go version (1.26) as the module's, which every app is past. The merged copies keep every
  refusal any of them had, and tests open what each app's old code sealed. Kipitid takes the hasher, the passkeys and
  the mailer; its TOTP secrets stay sealed with age, as its signing keys are.
- **The app's user type stays the app's.** It embeds `accounts.Account` (id, email and when verified, name, username,
  password hash, groups, language, ban and reason, created, TOTP secret, MFA, last sign-in) and the service is
  generic over it: `accounts.New[domain.User](repo, opts)` with `opts.Account func(*U) *Account`. `Authenticate`
  returns the app's own user in one read; the module only reads and writes the embedded part. kipitid's
  `domain.User` embeds it beside unit, visibility and when its sessions were revoked; the JSON is unchanged.
- **Admin is a group**: `Account.Groups []string`, admin when it holds `"admin"` (`IsAdmin`). An app that knows
  nothing but admins stores only that group; kipitid keeps the apps' `<client>:<name>` groups in the same list. One
  representation for every app, so the last-admin rule is one SQL condition everywhere.
- **`Repo[U]`**: `UserRepo[U]`, `SessionRepo`, `InviteRepo[U]`, `LinkRepo` (resets, sign-ups), `AuditRepo`,
  `MFARepo`. Returns or wraps `accounts.ErrNotFound` / `ErrConflict`. IDs are `string`. Every getter (`GetUser`,
  `GetUserByEmail`, `ListUsers`) fills every field the rules read: `Login` reads `MFA` from `GetUserByEmail`, so a
  getter dropping it would skip the second factor; the contract checks each field through each getter.
- **The last admin holds under concurrent writes.** Removing, banning or deleting an admin is one atomic write with
  its condition: a single statement (`UPDATE … WHERE (SELECT count(*) …) > 1`), a SERIALIZABLE transaction, or row
  locks on the admins. Under READ COMMITTED (Postgres' default) a count in one statement and the write in another
  let two admins removing each other both see two left, and both go; kipitrek's Postgres adapter must take one of
  the three. SQLite serializes writes. The contract removes the last two admins at once, from two goroutines, and
  wants exactly one through: passing doesn't prove a store atomic, failing proves it isn't.
- **The last admin is one of the app's own.** The home provider manages only the admin rows it made
  (`SetProviderAdmin`, at each sign-in there, no condition): it gives the group, and may take it at their next
  sign-in. So they don't keep the last admin: removing or deleting an admin of the app's own needs another of the
  app's own left; removing one of the provider's needs any other admin. Otherwise, with local login on, a kipitid
  admin K could demote the local admin L (or L leave), then lose the group at kipitid, and leave the app with no
  admin. An admin of the app's own is never the provider's: it saying admin keeps the row the app's, and it saying
  not admin (a sync, or linking an own admin who isn't admin at kipitid) takes nothing, so the last own admin never
  drops out by linking, and their sessions there are admin too. A group given here (`SetGroup`) is the app's own
  again. The stores keep which admin rows the provider made (kipitid's `user_groups.by_provider`, always 0 as it has
  no home provider) and count them apart in the same condition; the contract checks it, concurrently too, and
  through an app's leave path (`RunKipitid`). With local login off the rule is the same: the last local admin left
  from before stays, the way back in if local login comes back on.
- **One process.** Second steps waiting for their code, passkey ceremonies, TOTP setups, the setup token and, unless
  `DeviceKey` is set, the key signing device cookies live in memory: run one replica, and set `DeviceKey` so a
  restart keeps the known devices. kipitid, kipitfit and kipitchat run one replica.
- **What the rules cover**: setup token and the first admin; sign-up (open registration, invites); password sign-in
  with the same answer and timing for a wrong email and a wrong password (a dummy hash); sessions (list, touch, sign
  out one or the others, idle and absolute expiry); password reset and change, email verification and change; bans with a
  reason, admin rights, delete account with the last-admin rule; passkeys and second factors (TOTP, recovery codes, a
  sign-in that finds one returns `*SecondStep`, `Session.AMR`/`MFAAt`, step-up and the admin window); passwordless
  instances and recovery links; and the audit events all these write.
- **A changed email is confirmed at the new address, by the account that asked** (#117). The link alone does nothing:
  mailed to a mistyped address, it would hand the account to whoever has it. The old address is told and its reset links
  die. The change waiting for its link is in memory: a restart only makes the person ask again, and no app needs a
  migration. Ending an account's sessions drops it, as whoever asked may be whom that puts out. Without mail nothing can
  be confirmed: the change is made at once and the address is unverified. A home provider's account changes it there, and
  the app follows at the next sign-in.
- **No app's name in what users see**: emails name `Options.Name` (or `Brand`, per request, for a renamed
  instance), the invite's `Pitch` follows it, and the app's text is never read as a format; the errors that name a
  setting use `KeyName`, `RecoveryCommand` and `Name`, the startup log `SetupTokenName`, and are generic without
  them. Reserved usernames are generic (admin, root…) plus the app's `ReservedUsernames`; the groups an admin may
  give are `Options.Groups` (admin alone by default). kipitid passes its own, so its output reads as before.
- **The app's `U` goes out whole**: in `State[U]` and the sign-ins to the person, in `/api/me` to its owner, in the
  users list to admins. A field of `U` that must stay private needs `json:"-"`; `accountstest.NoSecrets(t, u,
  fields...)` fails when the JSON shows `PasswordHash`, `TOTPSecret` or a field the app names, by key or by value,
  and each app calls it on its own `U`.
- **Exported entry points don't skip the rules.** `NewSession`, for the app's own ways in, refuses an account with a
  second factor (`ErrSecondStepRequired`: `StartSecondStep` instead) and an `amr` claiming one (`ErrMFAClaimed`):
  only the module's second step marks one passed. Every way in (password, passkey, the setup, sign-up, invite, reset
  and recovery tokens, a provider's callback, the home provider, the app's own `NewSession`) and every second step
  needs the request's client (`WithClient`), checked before it uses a token or makes an account: without it the
  per-network lock would count every network as one, so they fail with `ErrNoClient`. `New` panics without `Account`, `Hasher` or `Name`.
- **Coded errors** as `social`: `*accounts.Error` with stable codes, listed in `accounts.Codes`; kipitid's
  `domain.Error` is that type and `domain.Codes` extends the list. kipitid's error kinds (`domain.ErrNotFound`…)
  match the module's and `social`'s alike, so a store's error satisfies both modules' rules; code that tells a kind
  apart uses `domain.IsKind`, which also takes the modules' own errors.
- **Signing in at a provider is one set of rules**, whoever the provider: kipitid's outside providers (an admin adds
  them, policy link-only or create) and an app's home provider (`Options.Home`, kipitid for the kipit apps). The
  protocol stays out: outside providers go through the `Federation` port (kipitid's go-oidc), the home provider
  through the app's `client` module, and the module gets an `accounts.Identity` (subject, email, verified or not,
  name, auth_time, the provider's admin, ID token, SID). A sign-in returns a session or `*SecondStep` as any other;
  its session's `AMR` is `ext`, and keeps the ID token, the SID and the admin the provider said (`Session.Admin`, for
  that session only). The flows' state (state, nonce, PKCE verifier) waits in the module's one expiring map.
  - Outside providers: `StartExternal` / `StartExternalInvite` / `StartLink` / `StartConfirm`, then `FinishExternal`;
    `Identities` and `Unlink` on the account page. The app's hook `NeedsFresh` says whether a page wants a fresh
    sign-in (kipitid: an app's request with `max_age`/`prompt=login`, its `GetAuthRequest`).
  - The home provider (`SignInHome`, `LinkHome`, `LinkHomeWithPasskey`): the first sign-in makes the account; an
    account made here with the email is `link_required`, handed over by its own password or passkey (counted by the
    sign-in locks), and the link drops the local credentials and sessions. `LocalOff` makes the
    provider the only way in. With kipitid as the provider, the `Kipitid[U]` port is the app's synced world: its
    people join on their first sign-in, its bans and sign-outs everywhere refuse sign-ins and end sessions, and a
    link is owed to kipitid (`Account.LinkOwed`; `Linked`, retried by `FinishLinks`) before any session starts. An
    account made or linked while the provider isn't kipitid owes one as well (kipitfit's rule): should it become kipitid, the
    sync never widens who sees the account's items.
  - An account the home provider signs in is the provider's: it sets no password here and its home identity is
    never unlinked (`at_provider`), no admin here changes its admin, and every change confirming it's the person
    (deleting it, its passkeys and second factors) needs a session signed in there within `ReauthWindow`
    (`reauth_required`), whatever password or second factor it has. Its admin is what the provider's groups say at
    each sign-in, the last admin's too (`SetProviderAdmin`, no last-admin condition), for an admin the provider made,
    so its older sessions lose admin with it; an admin of the app's own stays one. A sign-in waiting for its second factor is checked again against kipitid's ban and sign-out when
    it finishes, and its session dates from the provider's `auth_time`. kipitid's ID tokens always carry
    `auth_time` (zitadel's `op` writes the session's start), so counting a missing one as long ago costs nothing at
    kipitid and keeps other providers from passing for fresh.
  - Storage: `ProviderRepo`, `IdentityRepo[U]` (with `LinkFirstIdentity`, one identity per provider in the write
    itself, `LinkOwedIdentity` marking the account owing in the same write, `JoinUser`, so a synced person joins with kipitid disconnected too, and `SetProviderAdmin`) and the session's `id_token`, `sid`, `admin`; `accountstest.Run` checks them (`Fixture.Issuer` names a
    provider the store has), `RunKipitid` an app's `Kipitid[U]` storage, leaving kipitid and coming back included.
- **AI agents connect by signing in** (`accounts/agents.go`, `accountshttp/agents.go`, #107), for an app with an MCP
  server: the app, not kipitid, is the OAuth authorization server, so it works the same with local accounts and with
  kipitid as home provider. Per the MCP authorization spec of 2026-07-28:
  - A client names itself with the URL of its metadata document (Client ID Metadata Documents). No dynamic
    registration, which the spec deprecated: it needs a public route that writes. So a client that only knows it can't
    connect. The document is fetched when a signed-in person opens the request, limited per network, from public
    addresses only (checked as dialed), with no redirect.
  - The authorization endpoint is a page of the app (`/connect-agent`, the UI's `ConnectAgent`) and its answer a normal
    session route: sign-in, second factors and CSRF are the ones there already.
  - An access token lasts an hour, a connection 30 days unused. Refresh tokens rotate; a used one still works for 30
    seconds (two processes of one client), later it disconnects the agent. Codes are in memory, as the other flows.
  - An agent is good for `/mcp` alone, never the app's API, and never an admin. Scopes are the app's; the person may
    grant fewer than asked.
  - `Repo.DeleteUserSessions` ends the account's agents in the same write, so all that signs an account out everywhere
    (a ban, a new password, a reset) disconnects them; kipitid's bans and sign-outs everywhere are checked at each
    call. Signing out of one browser doesn't.
  - Storage is `AgentRepo` (`Options.Agents`), apart from `Repo`: an app without MCP implements and serves nothing.
    `accountstest.RunAgents` is its contract.
- **`accountstest`**: `Run(t, newRepo)`, the contract every adapter passes (kipitid's SQLite runs it), `Fake`, an
  in-memory `Repo` with failure injection, `Kipitid`, a fake kipitid world on it, and fakes of the ports (`Hasher`,
  `Mailer`, `Secrets`, `WebAuthn`, `Federation`, `Clock`).

**What stays in kipitid's server** (`internal/usecase/auth`, a thin layer embedding `*accounts.Service[domain.User]`):
the OpenID Connect provider (`usecase/provider`, `delivery/oidc`); branding and the logo; adding and removing
providers (the admin's CRUD, sealing their secret); the protocol at them (`infrastructure/federation`); which groups
exist (`Options.Groups`, the apps' declared ones; kipitid adds that only an app's `:` group comes off once
undeclared); the profile (unit, visibility); and how recent a sign-in an app's request wants (`GetAuthRequest`,
behind `NeedsFresh`). Those are kipitid's, not every app's.

Where kipitfit and kipitrek differed, the module takes the stricter rule: a ban at kipitid is `banned` and ends the
session for good; a sign-out everywhere is `sign_in_revoked`; a provider sign-in without `auth_time` counts as long ago
(no fresh session from it); a link counts toward the sign-in locks and refuses banned accounts; linking an account already linked is
`link_expired`; a passkey counts as a second factor (a password link of an account with one gets `*SecondStep`); an
account made or linked while the provider isn't kipitid owes kipitid a link.

Built in this order, one PR each: kipitid's rules as the module, kipitid on it; signing in at a provider in the
module; `accountshttp` (`Mount(mux, svc, opts)` serving the account routes, the app bringing `WriteError` and its
`/api/me` body); `@kipit-labs/accounts` (`web/accounts/`, the account pages with their `en`/`fr` catalog); then
kipitfit, kipitrek and kipitchat move onto them, their HTTP, journey and end-to-end tests unchanged.

### `accounts/accountshttp`: the account routes everywhere

The account routes kipitid served from `internal/delivery/http` move into the module as `accountshttp`, so each app
serves the same routes, with the same cookies, CSRF check, limiters and error statuses, on its own user type.
Standard library only, as the rules; it never imports `accountstest` outside its tests (depguard).

- **`Mount(mux, svc, Options[U]) *Server[U]`**, as `socialhttp.Mount`. `svc` is the `Service[U]` interface, not
  `*accounts.Service[U]`: kipitid's `auth.Service` embeds the module's and overrides `SetGroup` (undeclared app
  groups) and `FinishExternal` (landing back in the app that sent the browser), and serves through it unchanged.
- **`Server.Protect(mux)`** wraps the whole mux, the app's routes too, in the order kipitid had: `no-store`, then
  the same-origin check (`cross_origin`), then `accounts.WithClient` (user agent, IP), then the session, then for any
  route whose pattern's path is `/api/admin` or under it (with or without a method or a host, a sub-mux's root too)
  `AdminAccess` (admin, second factor, window) before the handler runs, so a member learns nothing. It finds the
  route by `mux.Handler(r)`: every route needs a session unless the package serves it as public (`Public(pattern)`,
  and only when `Options` mount it: an app's own route on a pattern left out isn't) or the app lists it
  (`Options.Public`). An unregistered path is behind the session too, so
  signed out it is `signed_out`, never which routes exist. `Server.User(r)` is the signed-in user and session in the
  app's own handlers.
- **Cookies**: `<Options.Cookie>_session`, `_device`, `_mfa`, `_external`; with `Secure` they are `__Host-` (Secure,
  Path=/, no Domain), always HttpOnly and SameSite=Lax. The prefix is the app's (`kipitid`, `kipitfit`), so two apps
  on sibling hosts never share a name. `Cookie` is required: `Mount` panics without it.
- **CSRF**: the Origin must be the request's host and `Sec-Fetch-Site` same-origin; every body is JSON only
  (`Content-Type: application/json`, 1 MB, unknown fields refused): a form post can't reach a route.
- **Limiters** per network (`accounts.NetOf`, IPv6 by /64), in memory, counting running attempts too: sign-ins and
  checks of a password, code or passkey 10 per 15 minutes, reset mails 5, ceremonies and provider starts 30.
  `Limiter`/`NewLimiter` export the same limiter for the app's own routes (kipitid's app import, its OIDC login).
- **Client IP**: `RealIP(Proxies, log)` replaces `RemoteAddr` with the client's from `Proxies.Header`, read only from
  a peer in `Proxies.Trusted`; for `X-Forwarded-For`, the rightmost hop that isn't a trusted proxy. A client outside
  the list can't pick its IP; a range wider than /8 (/16 in IPv6) is warned about, and so are proxied-looking requests
  with no header set. `HeaderSetting`/`TrustedSetting` name the app's settings in the warnings. A request whose peer
  address isn't an IP (empty, a Unix socket's `@`) has no client: `Protect` answers it 500 on every route, public ones
  too, and a limiter never counts an empty network. A Unix-socket peer is never trusted either, so an app behind a
  proxy on a Unix socket reaches it over TCP instead (the proxy on loopback, in `Trusted`, sending the header).
- **Errors**: `WriteError` answers `{error, code, params}` with the status of the error's kind (400 invalid, 401,
  403, 404, 409, 429, 499 for a canceled request, 500 logged for anything uncoded). `Codes` are the package's own
  (`cross_origin`, `too_many_attempts`, `invalid_body`) and the kinds' fallbacks, for the app's translations.
  `Options.WriteError` replaces it with the app's own writer: kipitid keeps its `fail`, so its JSON is unchanged.
- **Hooks**: `State` (GET `/api/auth/state`'s body: kipitid adds world, branding and providers), `UpdateMe`
  (PATCH `/api/me`: the body decoded into the app's own type; nil serves no PATCH), `WriteError`, `Public`. GET
  `/api/me` answers `U` whole; a sign-in answers `U` plus `recoveryCodes` when it made them.
- **Routes Options turn off**: `LocalOff`, `PasswordsOff`, `MailOff`, `PasskeysOff`, `ProvidersOff` (set as the
  app's `accounts.Options` are), `Home == nil` and `UpdateMe == nil` leave their routes out (`Options.Routes()` lists
  what is served), so they answer as any unknown route. Left on, the service's own rule answers (`passwords_off`).
- **The home provider**: the OIDC protocol stays out, in the app (the `client` module). Its callback calls
  `Server.SignInHome(w, r, identity)`, which starts the session (or the second step); `ErrLinkRequired` and other
  refusals come back to the app, which holds the sign-in for the link step. The link step's routes
  (`LinkPath`: GET pending, POST password, passkey options and answer, DELETE) are served when the app passes a
  `Home` port (`Pending`, `Claim` with release, `Drop`), which the client module's `HoldLink`/`PendingLink`/
  `ClaimLink`/`DropLink` fill. A claim is one request at a time; it is used up once linked or waiting for its
  second step.
- **Admins of the home provider's accounts** are admin through its second factor: `accounts.Identity.MFA` (the ID
  token's `amr` holds `mfa`; `client.Identity.MFA` reads it) records one passed on the session, at the provider's
  `auth_time`, only on the module's home path (`NewSession` still refuses a claimed `mfa`). `AdminAccess` then lets
  them in for `AdminMFAWindow` after it, answers `reauth_required` past it (sign in at the provider again) and
  `provider_mfa_required` when the provider said none (it must ask for one). These accounts add no second factor
  here (`at_provider`: TOTP, passkeys, so recovery codes too) and can't step up here, so a session stolen fresh from
  the provider can't enrol one of its own; a local admin who links is admin the same way from the link on, whatever
  factor they had here. kipitid has no home provider: its admins are unchanged.
- **Outside providers**: `CallbackPath` is fixed (`/api/auth/external/callback`), the app's
  `accounts.Options.ProviderCallback`. The callback redirects: on to `Next`, or back to the starting page with
  `?external_error=<code>`.
- **The module grew** `Service.AdminGroups` (the groups an admin may give, kipitid's moved in) and
  `Service.Account(u)` (the embedded account, for the device cookie's user ID).
- **Tests**: `accounts/accountshttp/*_test.go` run on `accountstest.Fake` with an app-like user type (a unit
  setting) and the app's own routes beside the package's: every route signed out and as a member, statuses and
  codes, cookies, CSRF, headers, limiters, the IP failing closed, admin patterns in every form, the routes Options
  turn off and the public set following them, the hooks, the link step and home admins, and `NoSecrets` on what goes
  out. kipitid's `routeAccess`, journeys and e2e are unchanged and still hold its wiring.

**What stays in kipitid's `internal/delivery/http`**: branding and the logo, OIDC clients and apps (`/api/admin/
clients`, `/api/me/apps`, `/api/me/back`), outside providers' admin (`/api/admin/providers`), the app import, its
error writer and codes, and `SecureHeaders`. They are kipitid's admin, not every app's.

## Shared social UI

kipitrek (`features/social`) and kipitfit (`features/friends`) each have
their own friends pages, on the same stack: React 19, TanStack Query, i18next, react-router, kipitidy. Two places,
split by kipitidy's rule (kit-level only: no API, routes or wording):

| Where | What |
|---|---|
| kipitidy | `PersonAvatar`: image when there is one, else a critter drawn from the person's id; `PersonRow`: avatar, name, a meta line and an action slot |
| `@kipit-labs/social`, `web/social/` in the kipitid repo | the friends feature: `FriendButton`, `PeopleSearch`, `ConnectionsList`, `ProfileHeader`, `VisibilityPicker`, their TanStack Query hooks on `/api/social/*`, and an `en`/`fr` catalog in its own `social` i18next namespace |

- The app wraps its tree in `<SocialProvider apiBase="/api/social" appName="kipitrek" />` and adds the `social` bundle
  to its i18next; the package brings no router, links go through an `href(person)` prop.
- TypeScript types are generated from the Go `social` structs (tygo); CI fails when they are stale, so Go and TS cannot
  drift.
- Error codes of `social` are translated in the package's catalog, not the apps'.
- kipitid's own account pages use the same package.
- `KudosButton` and `CommentsPanel` (kipitrek's `features/interactions`) move in too, taking the item's API path.
- Stays in each app: its pages around these pieces (the feed, a hike's or a workout's page), its routes.

## Shared accounts UI

`@kipit-labs/accounts` (`web/accounts/`, #74) is kipitid's account UI taken out of `web/app`, for every app on the
`accounts` module: the same stack and the same build as `@kipit-labs/social` (React 19, TanStack Query,
react-i18next, kipitidy imported per file, tsc to `dist/`, `accounts.css` pointing Tailwind at it). kipitid's UI is
built on it and behaves as before: its e2e tests are unchanged.

| In the package | Stays in kipitid's `web/app` |
|---|---|
| sign-in with its second step, passkey and provider buttons; setup, sign-up, email verification; invite acceptance; forgotten and reset password; recovery link | the OIDC screens: consent, no access, an app's sign-out, an app asking for a second factor |
| the account page: profile (name, language), username, email and its link's page, password, passkeys, authenticator app and recovery codes, linked providers, sessions, deletion | its account page's own parts, in the package's slots: the way back to an app (`before`), unit and visibility (`profile`), the apps let in (`aside`), the username warning naming them |
| the admin's members (search, filters, ban, admin and groups, password and recovery links, details), invites and audit log; the admin gate (second factor first, then step-up) | branding, OIDC clients and apps, outside providers' admin, the layout and its navigation, the wordmark |
| TanStack Query hooks over the `accountshttp` routes; an `en`/`fr` catalog in the `accounts` namespace | kipitid's wording where it differs, as overrides in that namespace (`locales/*/accounts.json`) |

- **Types from Go.** tygo generates `src/types.gen.ts` from `accounts/wire.go` and `src/http.gen.ts` from
  `accounts/accountshttp/wire.go`, the role `social/wire.go` plays for social: the JSON types (moved there from the
  files of each concern), their consts, the limits the UI shows (`MinPassword`, `MaxBanReason`…) and every `Code*`
  const, the `Codes` lists built from them. `TestWireCodesAreCodes` parses both files so a code can't be added
  elsewhere. CI fails on stale files (`pnpm types:check`).
- **No router.** The app passes `navigate` and its `paths` (sign-in, sign-up, forgotten password, home, admin,
  invites, a person's audit); links are `<a href>` that go through `navigate` on a plain click. kipitid's routes are
  the defaults.
- **The app's name** is `{{app}}` in the strings (`appName`), its logo over the signed-out card (`logo`).
- **What the server turned off** comes from `GET /api/auth/state` (`localOff`, `passwordsOff`, `emailEnabled`,
  `passkeys`, `registrationOpen`, `providers`), and from the provider's props where the state can't say: `providers`
  (`ProvidersOff`, as `providers` is omitted from an empty state), `usernames` and `home`. A signed-out page the
  server turned off shows "not available here" (`Unavailable`), with the home provider's sign-in when there is one,
  never a form the server would refuse.
- **The account's standing comes from the state too**, never from a prop the app would have to guess: `atProvider`
  (`homeOnly`: an account of the home provider's, no password, passkey or authenticator app here, a link to its account
  there instead), `atKipitid` (that provider is kipitid, so the name, language and friends are its too) and
  `adminAccess` (`AdminAccess`'s code for this session, empty when it may act as admin). `AdminGate` follows
  `adminAccess`, so it asks exactly what the admin routes would refuse: a home admin is never asked for a second factor
  here.
- **Home admins.** `reauth_required` and `provider_mfa_required` turn the admin pages (and the second factors) to a
  button to `home.start?prompt=login&next=<page>`; `step_up_required` and `confirm_required` to the step-up form. The
  package's requests set the `["stepUp"]` query themselves; `noteStepUp` lets the app's error handler do it for its
  own admin pages.
- **Signed out** is the package's to notice too (kipitrek has no global handler): a 401 or `signed_out` on any of its
  requests refetches `["auth"]`, so the app falls back to its sign-in and an expired second step to the sign-in;
  `noteSignedOut` does it for the app's own requests.
- **Errors** show the app's `errors.<code>` (its default namespace) first, then the package's, then the server's
  message: kipitid's texts stay its own, and `TestErrorCodesTranslated` still checks its catalog. The package's
  catalog test fails on a missing code of either `wire.go`, a missing French key or `_many`, a variable mismatch, a
  key the code asks for that isn't there, or a `t(` whose key isn't a string literal (a ternary picks between two
  `t("…")` calls), so every key is visible to it.
- **Requests** go through the app's `fetcher` when it has one, so its error class, retry rule and 401 handling see
  every request; the query keys are kipitid's (`["auth"]`, `["mfa"]`, `["admin", ...]`…), so the app's own queries
  and invalidations still meet them. Mutations show their own toasts (`meta: { error: false }`), as kipitid's cache
  did with the same titles.
- **The app's own fields** go through `AccountPage`'s slots and `useUpdateMe<U>()` (`PATCH /api/me`, the app's
  `UpdateMe` hook); `afterSignIn` says where a sign-in goes on to (kipitid: the app sign-in waiting, `/oidc/login`).
- **kipitid takes it from `web/accounts`** (`file:../accounts`), not from npm, so one PR can change both.
  `make ui-deps`, the Dockerfile and CI build it before `web/app`'s install copies it in.
- **The audit log** (`AuditLog`) names and groups the module's kinds; an app hands it its own (`Options.AuditKinds`) with
  their category and label, as kipitid does for branding, providers, OIDC clients and consent. Its filters are the
  page's query string, which the app's router gives it (`search`), so a view is a link; the members' sheet links to it
  (`paths.audit`). It shows a table where its container has the room, else a list per day: an app's sidebar and page
  width decide, not the screen.
- **The link step** (`LinkAccount`): an account made here before the app joined kipitid, linked with its password or
  passkey (`link_required`, `/api/auth/oidc/link*`), or not (cancel drops the held sign-in). Ported from kipitfit's and
  kipitrek's own pages, with their accessible names, so the three apps share one.
- **Peer ranges.** accounts takes every kipitidy from 0.9 on (`>=0.9.0 <1.0.0`): it is checked with 0.9 and, through
  kipitid's own app, the current one; listing each minor only made apps warn once they were past the list. social
  takes 0.5 on (`>=0.5.0 <1.0.0`), the same way.
- **Kit candidates**, left in the package as the PR may not change kipitidy: `ListState` (a list's skeleton or its
  error with a retry), `Setting` (a labelled control on one line), `OrDivider` and the signed-out `Shell` (logo over a
  card). Each is generic; kipitidy should take them in its next release, and the package import them from there.

## Blocks, visibility per app and pictures (#141, #142, #139)

Built in kipitid, its modules and its packages; the apps adopt them next. The three change what apps store and receive, so their contracts are settled together and released once:
one adoption per app (last part of this section).

### Blocks: the rule

A block goes one way (who blocked, who is blocked) and works both ways: neither sees the other's posts, comments or
kudos, or writes to them, in any app. A friendship or request between them ends. Two people may block each other; one
unblocking leaves the other's block.

- **To the person blocked, the other is someone who isn't their friend and keeps everything private**: a state every
  app has already, with its pages and answers, and what unfriending someone private looks like. So nothing is new to
  them: no error, status or text of its own, anywhere. The profile gives the name, `private` and no relation; an item is
  not found; a friend request goes out and stays pending, as one nobody answers. Only who blocked never sees it.
  "Nobody by that id" was the other candidate, and gives the block away wherever the name still shows (an old
  conversation, a community, a shared hike): there, a person who isn't there is a third state.
- **Who blocked sees that they did**: the profile answers with the name and the relation `blocked`, nothing else, so it
  can offer to unblock (a friend request of theirs is `unblock_first`); and `GET /api/social/blocks` lists the people
  they blocked. Someone who blocked a person who blocked them too still gets this, and learns nothing of the other
  block.
- **Unblocking brings nothing back**: the friendship is gone, and a request sent meanwhile is deleted with the block, as
  if declined. Comments and kudos, only hidden, show again.
- **Admins**: the admin pages list and manage accounts, not posts: blocks don't apply there. Blocks are the business of
  whoever made them: not in the audit log, nor shown to admins.
- **Known limits.** What is public is public (decided): signed out, a public profile or a public link still opens, for
  the person blocked too, and comparing the two tells them. The dialog that blocks says so. A friendship that ends can
  be noticed, and looks like being removed.

Where a read filters: an item (a hike, a workout) is hidden when there is a block between the viewer and its **owner**,
unless the viewer is on it too (below); being tagged by someone else doesn't open a way round. A comment or kudos is
hidden when there is a block between its author and the viewer, or its author and the item's owner; its own author
always sees it, or its absence would tell them. Counts count what shows.

### Places two blocked people share

What both already belong to keeps working for both: leaving is their own choice, and money and history must stay right.
Names show there as before. Nothing new starts between the two: neither can add the other to anything.

| Place | Who blocked | The person blocked |
|---|---|---|
| kipitchat, a community both are in | the other's messages folded ("Message from someone you blocked", with Show), no notification, mention or unread mark from them; the member list keeps them | notices nothing: messages, names, presence and replies as before |
| kipitchat, a voice channel | both may be in it and hear each other: kipitchat can't mute one person for oneself yet | the same |
| kipitchat, their direct conversation | the history and the name stay, writing and calling are off, as when a friendship ends, with Unblock | exactly what being unfriended shows: the history, the name, writing off, and a friend request they may send |
| kipitspend, a shared space | everything stays: entries, balances, settling up, recurring entries | the same |
| kipitspend, picking someone to add to a space | the other isn't listed, and can't be added by id | the same answer as for an id nobody has |
| kipitrek, a hike both are on (owner or tagged) | the hike, its track, and who was there stay; comments and kudos of the other are hidden | the same |
| kipitrek and kipitfit, everything else (feed, profile, items, notifications past and new, cards, exports, similar items, MCP tools) | hidden | hidden |
| kipitshare | no people in it: a link opens for whoever has it | the same |

kipitspend's picker lists friends only (decided): listing everyone of the world, someone missing there was noticed.

Folding is comfort, not protection: the message was written to a room both chose, and "Show" opens it. So kipitchat's
page folds, by the reader's own list of blocks, while the server keeps back what reaches out to them: the notification,
the mention and the unread mark.

### Who holds blocks, and the sync

- **An app alone** keeps them in its own store. **In a world, kipitid holds them** and first-party apps receive them, as
  friendships. `client.Friends` sends `Block` and `Unblock` to kipitid (`PUT`/`DELETE /api/v1/blocks`, `{from, to}`) and
  pulls before it answers, so the app where someone blocks hides at once; the others within seconds (the poke), five
  minutes at worst. When kipitid can't be reached, blocking fails and says so: a block someone believes in must exist.
- **Events**: `block.upserted` and `block.deleted` (subject: who blocked; other: who is blocked), written by the table's
  triggers. The `friendship.deleted` of the pair comes in the same transaction. The snapshot has `blocks`. A restricted
  app gets those between its own people.
- **An app that doesn't know blocks yet** ignores the events. It still sees the friendship end, and no request reaches
  who blocked: kipitid keeps back from it the requests of people blocked, which it would show. But it goes on showing
  the two each other's public posts, so a world is opened to strangers only once its apps are up to date. kipitid warns, in its log and on the admin's
  Apps page, of each first-party app whose last pull didn't say it knows blocks.
- **When such an app upgrades**, the blocks made before are behind its cursor. So the client says what it understands
  (`GET /api/v1/changes?…&with=blocks`), and the epoch kipitid answers it depends on that, as it does on who may sign in
  to a restricted app: a new epoch, so a snapshot, which has them all. Nothing more to store, and the same thing when
  kipitid is the one upgraded last.
- **Connecting an app** pushes its own blocks with its friendships (`ImportRequest.blocks`), before the snapshot that
  replaces them. They add up: a block of any app wins over a friendship of any other. The client drops the app's blocks
  only for a snapshot that has the `blocks` field, so an older kipitid never erases them. Leaving kipitid keeps them as
  the app's own.
- A deleted account takes its blocks with it. Two accounts merged into one by linking bring both their blocks.

### Blocks: the storage contract

```go
// BlockRepo stores who blocked whom. Part of Repo, so an app can't upgrade and forget it.
type BlockRepo interface {
	// CreateBlock stores the block, a no-op when it is there, and deletes the friendship of the pair, in one transaction.
	CreateBlock(ctx context.Context, b Block) error
	// DeleteBlock deletes blocker's block of blocked, and the pair's pending request; ErrNotFound without the block.
	DeleteBlock(ctx context.Context, blocker, blocked string) error
	// BlocksBetween says who of a and b blocked the other.
	BlocksBetween(ctx context.Context, a, b string) (aBlocked, bBlocked bool, err error)
	// ListBlocks returns the people blocker blocked, newest first.
	ListBlocks(ctx context.Context, blocker string) ([]Person, error)
}
```

- `ListComments` takes the viewer, as `InteractionCounts` does already. `Relation` gains `blocked`, given to who blocked
  only; `CanView` is false for it. `Service` checks blocks before anything else in `Profile`, `CanView`, `CanViewItem`,
  `AddFriend` and the interactions.
- `ListConnections` leaves out the requests of people its user blocked. An app that notifies of requests asks the same
  first.
- An app whose people have no visibility (kipitchat) gives everyone's profile as `private`, or a public one would tell
  a block from none.
- Apps filter their SQL with one condition, kept beside their visibility rule:
  `NOT EXISTS (SELECT 1 FROM blocks WHERE (blocker_id = :a AND blocked_id = :b) OR (blocker_id = :b AND blocked_id = :a))`.
- **Proof, in `socialtest`**: `Run` and `RunInteractions` cover the methods; `VisibilityCases` gains blocked pairs, which
  see nothing whatever the visibility, so every feed test covers them. And `RunBlocked` takes the app's reads of other
  people as functions (each list, page, count, notification and MCP tool), blocks a pair, and checks that who blocked
  finds nothing of the other, and that the person blocked gets, read by read, the very answer they get about someone
  private who isn't their friend. An app's test lists its routes, so a new read missing from it fails, as `routeAccess` does for sessions.
- An app without friendships keeps blocks all the same if it lists people (kipitspend); kipitshare lists none and
  stores none.

### Visibility per app

`users.visibility` stays the value every query of the app reads. Three columns beside it: `kipitid_visibility`,
the last one synced, `visibility_from`, whose choice it is: `kipitid`, `link` or `app`, and `link_visibility`, below.

- Following kipitid (the default), a sync sets both. With one they picked in the app (`app`), a sync only updates
  `kipitid_visibility`. Choosing "Same as kipitid" copies it back at once.
- **Never wider unasked.** Upgrading: everyone synced already follows, as today. An existing account whose visibility
  differs from what the first sync after its link brings doesn't start following (`link`): it keeps its own, or takes
  kipitid's if stricter, and no hike needs pinning. `kipitid_visibility` is NULL until that sync, as the copy of the
  person may be out of date. No event may come for long, so the copy waits in `link_visibility`, and settling the link,
  after a whole sync, takes it as the first one if none came. Tried on kipitfit 0.17.0, on every mix of visibilities,
  with kipitid's change before, during and after the link.
  Leaving kipitid keeps the value in force and forgets kipitid's, so coming back can't widen what was narrowed
  meanwhile. kipitrek's per-hike visibility is untouched, but the tags a link moves onto the account are capped at the
  person's. Tried on a copy of kipitrek, on every mix of visibilities, caps and tags: what shows to a friend, a stranger
  and someone signed out before and after each step.
- **Stricter reaches what was only kept.** Someone who kept `friends` at a link and later picks `private` at kipitid
  means it for this app too: kipitrek hides those hikes today, and they never said otherwise in the app. Wider never
  does, so after `private` such an account stays there until they pick. The app's page says which of the three applies.
  A default the user hasn't confirmed: it can be loosened later, a wider one couldn't be taken back.
- Nothing changes in the sync: kipitid isn't told, and its account page says that an app may have its own.
- `@kipit-labs/social`'s `AppVisibility` is the choice, naming what kipitid's is ("Same as kipitid (Friends)").

### Pictures

kipitid stores them in S3, re-encoded small (never the file uploaded), under a random name in a private bucket.

- **Seen by the world's people, through each app**: `client.User` gains `picture`, a version ("" for none), and
  `social.Person` too. The app serves `GET /api/social/people/{id}/picture?v=<version>` to its signed-in people from
  `client`'s handler, which fetches it from kipitid with the app's credentials. It costs an app one option of
  `socialhttp.Mount` and a column, and in return: no page loads anything from another origin (the apps' CSP stays
  `img-src 'self'`), no kipit app shows a picture to someone signed out, and the bucket is never seen. A public page
  seen signed out shows the generated avatar.
- **A block doesn't hide it**, as it doesn't hide the name: the person blocked sees someone private who isn't their
  friend, and those have a picture. One that disappears would be the third state that gives the block away.
- **The generated avatar is the same in every app**: each app has its own user ids, so `social.Person` carries
  `avatarId`, the person's id at kipitid, and `PersonAvatar` draws from it. An app keeps it from the sync alone, as the
  picture's version: the subject of another OpenID provider may be an email, and never goes to other people.
- The standard `picture` claim is for `oidc` apps, which can only take a URL: a random one, given only to an app the
  person signs in to with the `profile` scope, open to whoever has it.
- Without S3 nobody has one. Once S3 is turned off, the versions the apps have answer 404 and the claim is gone: the
  generated avatar shows, as whenever a picture doesn't load.
- **None is left behind**: a trigger writes down the name of a picture replaced, removed or whose account is deleted,
  and a sweep each minute deletes those from the bucket, trying again while it is down. A name is written down before
  its upload too, due an hour later unless someone ends up with it.
- **An admin can remove one**, short of a ban, from the person's details in kipitid's admin pages, where they see it.
  It goes as when the person removes it (the secret address answers 404 at once, the apps learn it from the sync), is
  audited, and the person can add another. The apps' own admins can't: the picture is kipitid's.

### One adoption

`social` v0.4.0, `client` v0.6.0, `@kipit-labs/social` 0.2.0, `@kipit-labs/accounts` if the account page needs it, then
kipitid's server, released together once the three are built. Each app then takes one migration (the `blocks` table,
`users.picture`, `users.visibility_from`, `users.kipitid_visibility`, `users.link_visibility`), the new `Repo` methods, its SQL and `RunBlocked`,
in one release. Order for a world: kipitid first, then the apps, then opening it.

## Shared spaces

kipitspend and kipitdocs each have shared spaces, with the same three roles and nothing between them: made twice, they
drift, someone added in one and forgotten in the other. A space is between people and several apps need it, so it is
kipitid's, and reaches the apps by the road friendships and blocks take. kipitid has no page for them: they are made and
changed in the apps.

- **What kipitid holds**: a name, a kind (`couple`, `flat`, `trip`, `other`), two days, whether it is archived, and its members.
  No plan, no money, no paper.
- **The rules** are `social/spaces` (the README has them), run by kipitid for every app and by an app alone on its own store.
  `spacestest.Run` keeps the stores alike.
- **One event for a space whole**, members included, rather than one per member: applying it twice or late gives the right
  result, and a space is never seen half changed. A space is small, 50 members at most.
- **Two changes at once** don't undo each other: a store reads, checks and writes a space in one transaction
  (`Repo.ChangeSpace`).
- **An app says it knows spaces** with a parameter of its own, `spaces=1`. A longer `with` was the other candidate: a kipitid
  not upgraded yet compares it to `blocks` alone, and would have taken the blocks away from the app. As for blocks, the epoch
  depends on it, so an app that comes to know them takes a snapshot.
- **A restricted app** gets a space with only its own people. When the last of them leaves, it is told the space's id with nobody
  in it, name left out: told nothing, it would go on letting them in. It learns by that how many spaces there are, as
  `deleted` tells it of users.
- **Deleting a space deletes nothing in the apps**: each keeps its part as a space of its own. Money and papers are deleted
  in their own app, on purpose. A space only missing from a snapshot stays as it is, as a user does: restoring an old
  backup of kipitid must not empty the apps.
- **An account that goes** hands its spaces on, in the transaction that deletes it, and before it: the apps hear who owns a
  space now, then that the person is gone.
- **Blocks** keep someone from being added, not from staying: throwing a person out of a flat's accounts isn't for a block to do.
  The answer to who tries is the one about any stranger.

What an app's secret may do grows: act as any of its people on their spaces, as on their friendships. Only first-party apps
have it.

## Passes between apps

Built in kipitid and `client`; kipitogether is the first to use them. A trip there shows the money of kipitspend and the
papers of kipitdocs, so an app has to ask another for what a person may see. The rules and the routes are in the README
([Passes](../README.md#passes)); this is why.

**A pass per person and per app, from kipitid.** One secret shared by the apps would let any of them be anyone, anywhere,
with nothing saying who called. The browser calling each app itself needs cookies across sites, which browsers block more
and more. MCP tokens need each person's consent for each agent, and are made for an AI that reads.

**An issuer of its own.** The OpenID Connect library takes any token signed by kipitid's key with kipitid's `iss` as an
access token: it checks neither `aud` nor `typ`. With the plain issuer, a pass handed to an app would have opened
`/oidc/userinfo`, and been a sign-out hint. A different `iss` stops both, and an app checking an ID token too; the `typ` and the
journey's tests hold it.

**The session, not only the person.** A caller must name a live kipitid session of theirs, so an app taken over reaches only those
signed in to it, not everyone. The session's id is the proof: an app gets it in the ID token of its own sign-ins and
nowhere else, so it stays on the app's server. kipitid keeps no list of which apps a session signed in to.

**A session unused at kipitid still counts,** for its 30 days, unless it was signed out: someone who uses only the apps
doesn't open kipitid for weeks, and refusing after its 7 idle days would stop their passes for no reason they could see.
Opening kipitid then ends it, as it was idle there. Neither that nor its 30 days ends the app's own session, so an app answers
`session_over` by offering to sign in again, not by failing.

**Five minutes, not revocable.** Checking each pass at kipitid would make every card wait for it twice. Five minutes is what a stolen
one is worth, and how late a ban may be; the app called has the ban from its own sync within seconds.

**Off until an admin says so,** per pair and per direction: upgrading gives no app anything.

**Full passes, for kipitworld.** kipitworld is one UI for every app, whose own routes it calls. Writing each app's sixty routes
again for passes would be a second API to keep alike; letting any pass open them would let kipitchat, trusted with a trip's
name, read all of someone's money. So it is a third level, and the word is in the pass: an app that takes full ones refuses
the others on its routes, and each app decides to take them.

- **Who the person is goes in it,** email included: an app makes someone's account at their first sign-in to it, and with no screens
  of its own there is none. Only a caller let do everything gets one, and it knows the email from its own sign-ins.
- **Never by email alone:** an account made in an app before kipitid stays its owner's until they link it there, as at any sign-in. A
  pass that linked it would give it to whoever took that email at kipitid.
- **No pass reaches how someone signs in, or an admin page.** kipitid and the apps ask a second factor again for those, which a pass
  can't show. An admin is a member with one.
- **A pass never makes a person, the sync does:** one signed just before its person was deleted at kipitid would have made them
  again, with nothing left to delete them.
- **When it was signed is what a sign-out is compared to,** not when the person signed in: kipitid just checked their session, so an
  earlier sign-out was another one's.

## Shared theme

Built in kipitid and `client`; the apps take it up one by one. System › Branding sets how kipitid looks. A world has
several apps, so an admin may have them wear the same theme: kipitid's is the default an app can take, and an app with
a theme of its own keeps it.

**What is shared:** the accents, tint, corners, font and density. Never the name or the logo: people have to tell the
apps apart, and a kipitspend named after the server would say nothing.

**Which one an app wears:** its own saved theme when it has one, else kipitid's when shared with it, else its built-in
colours. One of them whole, never mixed: an app's accent over kipitid's tint is a look nobody chose. A field the chosen
theme leaves empty is the app's built-in one, as it is kipitid's rose here.

**Opt-in, one app at a time:** "Use this server's theme" on each kipit app in Sign-in › Manage apps, off by default, so
upgrading changes no app. It is kipitid's setting and not the app's, so an app needs no page and no storage for it, and
an admin sees them all in one place. Only `kipit` apps have it: the others can't call `/api/v1`, and dress themselves.

| Where | What |
|---|---|
| kipitidy | `AppTheme`, `themeCSS` (a theme as the kit's tokens), the presets, `ThemeEditor`. No storage, no route; the words come as `labels`. kipitid and kipitiny each had a copy, and both had gone stale |
| kipitid | the switch, and `GET /api/v1/theme` |
| `client` | `Puller.Theme()`: the theme to wear, `{}` for none |
| each app | adds it to its `/api/auth/state` (the `State` hook), and puts `themeCSS` in a `<style>` |

Not in `accounts` or `@kipit-labs/accounts`: a theme isn't about accounts, and kipitiny, which has one, uses neither.

- **Storage:** a table of the ids of the apps it is on for. Not a field of the client: kipit apps come from
  `KIPITID_CLIENTS`, read-only in the panel. An id no longer configured is ignored.
- **The switch:** `PUT /api/admin/clients/{id}/theme` `{on}`, behind `AdminAccess` as the other admin routes, audited as
  `client_updated`. `GET /api/admin/clients` says whether it is on.
- **`GET /api/v1/theme`**, with the app's client credentials: the theme's fields, `{}` when it is off for that app or
  nothing is set. Nothing secret: `/api/auth/state` already shows it to anyone.
- **Refreshed with each sync** (at start, on a poke, every 5 minutes), so a change reaches the apps within 5 minutes.
  A change of theme sends no poke of its own; an event would, if that turns out to feel slow.
- **When kipitid is down** the app keeps the last theme it got, in memory. An app restarted meanwhile wears its built-in
  colours until kipitid answers. A kipitid too old to have the route (404) is no theme, not an error.
- **Readable everywhere:** kipitid refuses an accent under 4.5:1 in its theme, and `themeCSS` sets the text on it too,
  white or near black: the app's own could be the wrong one. It takes only `#rrggbb` colours and known choices, so
  nothing a server sends becomes CSS.
- **Order:** kipitidy, then kipitid and `client`, then the apps one by one, kipitspend first. kipitiny only swaps its
  copy for the kit's.

## Standards

kipitid follows the kipitfit/kipitrek `CLAUDE.md` rules from the first commit, copied from kipitfit and adapted:

- Clean architecture, dependencies inward, enforced by depguard: `internal/domain` (standard library only) ←
  `internal/usecase/<area>` ← `internal/infrastructure` / `internal/delivery`. zitadel's `op` is only imported in
  `internal/delivery/oidc`. Never `//nolint`.
- Files under 500 lines (revive, oxlint). Coded errors with a translation in both catalogs, tests enforce it.
- The five test layers, each required: unit (fakes in `fakes_test.go`), SQLite adapter integration, HTTP and OIDC
  contract (`routeAccess`), API journeys over the real `wire()`, Playwright end to end by role and label. Test first;
  `COVERAGE_FLOOR` only goes up.
- OIDC conformance: the OpenID Foundation's suite runs weekly against kipitid in Docker (`conformance/run.sh`):
  Config OP passes; Basic OP isn't run, as it sends no PKCE (Gaps).
- The `social` and `client` modules: standard library (plus go-oidc for `client`), each with its own lint and coverage
  floor; `socialtest` is the contract every `Repo` passes.
- Releases tagged and changelogged as the other repos; a renamed or removed exported type, route or JSON field is
  `feat!:`/`fix!:`, and the PR says what each app must change.

## Migrating existing friends

On its first sync, an app pushes its accepted and pending friendships between linked users once:
`POST /api/v1/import/friendships`. kipitid merges: accepted wins over pending; a pair pending both ways becomes accepted.
Friendships with people not linked yet wait in the app and are pushed when they link.

Built in the client: the import runs at the start of the very first `Sync` (no cursor saved yet), before its snapshot,
which would otherwise drop the friendships kipitid doesn't hold; it pushes the pairs between the users `Subjects`
names. The app's link step calls `Puller.Linked(ctx, userID)` once a user has their subject: it pushes theirs. Later
snapshots (a new epoch, a `410`) never import again: kipitid is the truth by then.

The client can't tell a first sync from one after its cursor was lost (the app restored from a backup), nor from one
retried after its snapshot failed: each imports the copy again, which would bring back what was removed since.
kipitid keeps which users each app imported (`friendship_imports`, by client id): an import names the users it
completes (`done`), recorded in its transaction, and kipitid merges a pair only if one of its users isn't recorded
yet for that app, or is the one just linked (`linked`: their old account's friendships are new). A second app's
first import still merges what the first app removed: that's the documented merge.

## Deploying a world with kipitiny

A `kipit-world` template: one compose with kipitid, kipitrek (+ PostGIS), kipitfit (+ Garage), on `id.`, `trek.`,
`fit.` of one domain. Its inputs generate each client secret and `KIPITID_SECRET_KEY` (64 hex characters, the same
age key in another form); it writes `KIPITID_CLIENTS` for kipitid and the three OIDC settings for each app. Pokes go over the project network. No kipitiny code change.

Later, in kipitiny: a "Connect to kipitid" option when deploying one app next to an existing kipitid, which registers
the client (needs a kipitid admin API) and sets the env.

## Phases

0. **Shared social, before kipitid.** The `social` module with `socialtest` and `socialhttp`; `PersonAvatar` and
   `PersonRow` in kipitidy; `@kipit-labs/social`. kipitrek and kipitfit switch to them with their end-to-end tests
   unchanged (the proof nothing broke). Useful on its own: it ends the copy before kipitid exists.
1. **kipitid core.** Repo from kipitfit's skeleton. Accounts, setup token, invites, sessions, admin panel (from
   kipitfit/kipitrek auth); passkeys + TOTP (from kipitiny); OIDC provider with static clients; profile. Site: slot 0.
   Done.
2. **kipitfit signs in with kipitid.** The client package (login half), `users.subject`, groups → admin,
   `LOCAL_LOGIN`. kipitfit first: still a skeleton, fewest users.
   Done (kipitfit 0.6.0, `client` v0.1.0): the `client` module's login half (start, callback, sign-out URL) and
   `clienttest`, its fake provider, with a journey against the real `wire()`. The iOS PWA spike is still to run.
3. **kipitrek signs in with kipitid**, with linking of existing accounts.
   Done (kipitrek 1.6.0, kipitfit 0.6.0, `client` v0.2.0): the `client` module holds the sign-in to link
   (`HoldLink`, `ClaimLink`: 5 minutes, one browser, used once) while the app checks the old password.
4. **Shared friends and profile.** Event log, changes + snapshot API, pokes, the puller, write calls, friendship import.
   Both apps' friend features switch to kipitid when connected.
   Done (kipitrek 1.6.0, kipitfit 0.6.0, `client` v0.3.1): the `client` module's `Friends`, `UpdateProfile`, the
   import and `clienttest.NewKipitid`; both apps take friends and profiles from kipitid when connected. Then the
   profile settings moved to kipitid's account page (kipitrek#91, kipitfit#76), and `UpdateProfile` went (`client`
   v0.4.0, #33).
   kipitid keeps friendships (the `social.Repo` on SQLite) and the profile,
   writes an event per change in its transaction (triggers), serves `/api/v1` (changes, snapshot, writes, import) to
   client credentials and pokes each app; the `client` module's puller applies it all through the app's interface
   and `social.Repo`. ID tokens carry the kipitid session as `sid`, the `client` module hands it to the app
   (`Identity.SID`), and a sign-out of one kipitid session names it in its `user.sessions_revoked` (#28).
5. **External providers in kipitid** (port of kipitiny's SSO, with the link/create policy). Built: see [Signing in
   through external providers](#signing-in-through-external-providers).
6. **`kipit-world` template** in kipitiny. Done: kipitid 0.2.0, kipitrek 1.6.0 and kipitfit 0.6.0 on three domains,
   every secret generated (kipitid's key as hex).
7. Later: a world feed (apps push activity), notifications in one place, "Connect to kipitid" in kipitiny.
8. **Shared accounts** (#74): the `accounts` module, `accountstest`, `accountshttp` and `@kipit-labs/accounts` (see
   [the module](#githubcomkipit-labskipitidaccounts-an-apps-own-accounts-74)); kipitfit moves onto them with its
   tests unchanged, then kipitchat starts on them.
9. **Shared theme**: one look for the apps an admin picks (see [Shared theme](#shared-theme)).

## Risks to settle before building

Spike first:

- **Sign-in from an installed PWA on iOS.** Redirecting to `id.` leaves the app's scope; iOS may open it in an overlay
  whose cookies are not the PWA's, so the session lands in the wrong place. Test on a real iPhone in phase 2, before
  anything depends on it.
- **A restored kipitid.** Restoring an older backup moves `seq` back, and apps holding a newer cursor would miss
  everything until it catches up. Every changes response carries kipitid's `epoch` (new on each restore, setup or event
  log reset); a changed epoch makes the app take a snapshot.
  Detection (built): `seq` is a time in microseconds, strictly increasing, so a restored kipitid never hands out a
  seq an app holds; an app's cursor naming no event kept answers `410` to that app alone. A new epoch, which makes
  every app snapshot, comes only from setup and from the operator's `kipitid epoch new` after a restore: an app
  must not be able to make all the others start over.
- **Snapshots delete too, but only the deleted.** A user missing from a snapshot is not a deleted one: an empty or
  restored-from-old kipitid would wipe every app. kipitid keeps a tombstone of every deleted user forever (written by
  the deletion's own trigger) and the snapshot names them in `deleted`; the app deletes those and no one else. A
  user absent and not tombstoned only has their app sessions ended, and the app logs it. Friendships, which carry no
  data of their own, are replaced by the snapshot's.

Decided:

- **Leaving an app vs deleting the account.** Connected, an app's "delete account" only deletes that app's data
  ("leave kipitrek"); deleting the account is on kipitid and reaches every app.
  An admin deleting an account (`DELETE /api/admin/users/{id}`) goes through the same `Repo.DeleteUser`, so it means
  the same: the app's data goes, and an account kipitid signs in only leaves the app. It stays at kipitid and comes
  back by signing in again; to keep someone out of one app, ban them there. The account page's deletion says "Leave
  <app>" for those accounts (`account.leave*`).
- **Disconnecting an app** (decided, #94: `Service.LeaveKipitid`, how to in the README's "Leaving kipitid"). Its users
  have no password: disconnecting leaves them pending, with password links the admin hands out.
  - Started by a command in the app's container only, never a page: it works with kipitid gone, and nobody ends
    everyone's sessions from a stolen admin session. One transaction in the app's storage (`Kipitid.Leave`), run again
    without harm; the link is made after it, so a failure there costs a second run, never an account.
  - It names one admin, who signed in to the app before: kipitid's admins are admins by its groups, which are gone. Its
    other admins become members, so nobody holds admin without a way in; the app's own admins stay.
  - Kipitid's bans become the app's: leaving must not let anyone back in.
  - Identities aren't deleted but kept under `left:<issuer>`, no provider's, so they sign no one in and a return finds
    each person by subject. Coming back is starting with kipitid configured again: those with no way in of their own go
    back to kipitid; the others link, as any local account does, since kipitid may not hold the same people any more.
  - Someone who never signed in has no email, and gives one with their link. It is unverified: the link came from the
    admin's hands, not to that address.
- **Who administers people** (decided, kipitfit#72). An app's admin keeps its own bans, sign-outs and removals for
  people kipitid signs in: they apply to that app alone, and the people page says so. Kipitid's ban shows there beside
  the app's own, to admins only, and only kipitid lifts it. How those people sign in and their admin role are kipitid's:
  the module refuses a password link, a recovery link (the command's too) and an admin change (`at_provider`), and the
  page doesn't offer them, an account with a password here from before included, as that password is never taken.
  Accounts made here keep everything, and so does everyone once the app left kipitid. An admin can't be banned, so one
  kipitid makes admin loses that role there first.
- **Who emails and notifies.** Social events (friend request, accepted) are notified by kipitid only, or each app
  would send the same one.
- **What apps learn of people.** Apps get id, name, avatar and default visibility of everyone in the world, never an
  email except the signed-in user's own, from the ID token.
- **Signing out reaches every app.** An app's sign-out ends its session and sends the browser to kipitid's
  `end_session_endpoint` with its ID token as `id_token_hint`; kipitid ends its session (done) and, with the event log,
  writes `user.sessions_revoked` for that session's sign-ins, so every app drops them on the next pull or poke. Without
  an ID token of a configured app naming the signed-in user nothing ends, so a link, or an API holding an access
  token, can't sign people out; an expired one ends it only once the user confirms.
  Done: the event names the kipitid session (`sid`, its id, which its ID tokens carry), so the apps drop only what
  signed in from it, in that browser; a ban, a new password, signing out other sessions and the like name none and
  drop all of the person's. A snapshot can't say which session ended: it drops all made before the last sign-out.
  The standard way to do this is OpenID Connect Back-Channel Logout 1.0 (kipitid POSTs a signed logout token naming
  `sub` and `sid` to each client's `backchannel_logout_uri`). It isn't built: kipit apps already pull the event log.
  It is the route for generic clients (#7), which don't.
- **Avatars** (decided, #31; built, #139). Pictures in S3, as kipitfit's, and optional: without it everyone has a
  generated one.
- **Language is kipitid's for every app** (decided, #31): an app shows it and links to kipitid to change it.
- **Visibility can be an app's own** (decided, #31; not built, #142): kipitid's is the default, an app may let its
  people set another there.
- **Registration** (decided, #31). A world may be open (`KIPITID_REGISTRATION_ENABLED`), invite-only by default.
- **An app's own ban** (decided, #31). An app's admin may ban someone from that app alone, as today.
- **Blocks** (decided, #31; not built, #141): before a world is opened to strangers, hold in every app.

Plan for:

- **Signing keys** (done). RS256 keys made on first start, sealed in SQLite with the age key `KIPITID_SECRET_KEY` (as
  kipitiny's secrets), so in the backup; `kipitid keys rotate` adds one that signs at once, the old one stays in the
  JWKS until its tokens expire, and every key still verifies ID tokens sent back to sign out. Rotating
  `KIPITID_SECRET_KEY` itself (re-sealing the keys) is not built.
- **Client secret rotation** (done). A client accepts two secrets during a rotation.
- **Unverified emails.** `users.email_verified_at` is set by an emailed invite accepted, a sign-up's emailed link
  opened, a changed email's link opened and a provider's verified email at sign-up; the first admin, copied invite
  links, and sign-ups and changed emails on a server without email stay unverified (`email_verified: false`).
- **OIDC conformance.** Config OP passes (`conformance/run.sh`, weekly). **Known deviation, decided (#7):** every
  client sends PKCE S256, confidential ones included, though OIDC Core doesn't ask it of them (RFC 9700 recommends it).
  So Basic OP isn't run: all its modules but one send no PKCE, and kipitid refuses their authorization requests. An app
  that can't do PKCE can't sign in with kipitid; an exception per client would be considered only if someone needs such
  an app. Known gaps Basic OP would flag besides: `ui_locales` is ignored; a replayed code doesn't revoke the tokens of
  its first exchange (they last 10 minutes); no `form_post`; access tokens are typed `JWT`, not RFC 9068's `at+jwt` (op
  signs every JWT so), so APIs tell them from ID tokens by `client_id` and the missing `nonce`/`azp`.
- **`amr` and `acr`** (done). Sessions record how they signed in; `provider.Methods` puts it in `amr`, and `acr` is
  `kipitid:mfa` or `kipitid:password` from it. `acr_values` isn't honoured: an app that needs a second factor checks
  the claim, or its client is `mfa` and kipitid asks for one before giving it a code.
- **The sign-in page resumes an app's request** only from the sign-in form: signing up or accepting an invite
  started from an app ends on kipitid's account page, and the person goes back to the app (already signed in, it
  returns at once).
- **Version skew.** `/api/v1` stays compatible; apps ignore event types they do not know; kipitid supports apps one
  minor version behind.
- **Testing connected mode.** `client/clienttest` ships a fake kipitid (OIDC + changes API, `NewKipitid`; built) so
  apps' journeys test connected mode without running kipitid; one end-to-end suite in the kipitid repo runs the real
  binaries together.
- **The audit log is kept a year**, then deleted (`accounts.Options.AuditRetention`, `KIPITID_AUDIT_RETENTION_DAYS`):
  it holds addresses and devices, so not for ever by default, but deleting is for good, so long enough to look into an
  old incident. An account keeps its last sign-in, which the people page shows. Pruning runs with an event, once a day:
  no timer, and an app that sleeps wakes to nothing.
- **An IdP is a target.** Rate limits and lockout on every sign-in path (the second step included), an audit log.
  Done: admins must have a second factor (passkey or authenticator app) before any admin route answers
  (`mfa_setup_required`), and admin actions (bans, groups, password links) need it passed within the last 15 minutes
  (`step_up_required`, then `POST /api/me/mfa`): a stolen admin session is good for minutes, not until it ends. A
  hoster can drop the first rule (`KIPITID_ADMIN_MFA=false`, `accounts.Options.AdminMFAOptional` in an app), never the
  second: whoever has a second factor passes it. It is an environment setting, not a button: a stolen admin session
  must not turn it off. Kipitid's setting says whether an admin without a second factor is an admin for the apps (the
  `groups` claim), each app's whether its own admin pages take one, so the stricter of the two holds and turning one
  off never weakens the other. An app can't tell "has none" from "wasn't asked", and needn't: kipitid asks everyone
  who has one. Known limit: someone who adds a second factor at kipitid keeps the app sessions from before it. TOTP
  secrets are sealed with `KIPITID_SECRET_KEY`, as the signing keys (no key, no authenticator apps). Still open: an
  admin can't reset the second factors of someone who lost them (they disable the app with their password; passkeys
  alone, they need a recovery path).
- **Phase 0 renames routes.** Moving friends to `/api/social/*` changes kipitrek's and kipitfit's API, so their route
  and end-to-end tests change with it; or `socialhttp` takes each app's current paths.
- **kipitfit's friendships table** stores pairs (`user_a < user_b`), kipitrek's requester/addressee: `socialtest`
  shows in phase 0 whether one `Repo` interface fits both.
