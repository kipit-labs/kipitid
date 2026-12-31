# kipitid as a general OpenID Connect provider

kipitid already speaks standard OpenID Connect. This is how it becomes an identity provider for any app (Immich,
Jellyfin, Gitea, Grafana…), like Pocket ID or Authelia, while staying the account server of a kipit world. Issue #7.

Without kipit apps, kipitid is a plain, small, standard IdP: accounts, passkeys, second factors, external providers,
sign-in for any OIDC app. With them, the kipit parts are switched on: the `kipit` scope, the friends graph and its
sync, the `/api/v1` writes, the profile's unit and default visibility. What switches them on is the **`kipit`
profile on a client**, and nothing else.

| Topic | Decision |
|---|---|
| What a template is | a **client profile**: a closed set of named bundles defined in code, picked per client with `"profile"` in the client JSON |
| Profiles | `oidc` (any app: sign-in only, with consent) and `kipit` (a first-party kipit app) |
| Instance-wide kipit features | follow from the clients: on when at least one client is `kipit`; no instance switch |
| Where `kipit` clients come from | `KIPITID_CLIENTS` only (the operator, or kipitiny's `kipit-world` template); never the admin panel |
| Where `oidc` clients come from | `KIPITID_CLIENTS` or the admin panel |
| `firstParty` flag (planned) | replaced by `"profile": "kipit"`: first-party means a kipit app, nothing more |
| Existing worlds | a client without `profile` is `kipit`, with a warning at start, until 1.0; from 1.0 kipitid refuses to start until every client says its profile |
| Skipping consent | per `oidc` client, `skipConsent`, off by default; turning it on in the panel needs the step-up window and is audited; the grant is still recorded and revocable |
| Second factor per client | `"mfa": true`: a sign-in without `mfa` in `amr` goes through kipitid's second step, or enrolment |
| Passwords | on by default; `KIPITID_PASSWORDS=false` makes a passkey-only instance |
| Usernames | every account gets one (`preferred_username`): unique, case-insensitive, changeable, audited, never given to another account |
| Branding | name, logo (PNG or JPEG, re-encoded) and accent colour, in the admin panel |
| "family", "self-hosting" templates | not code: setup recipes in the docs, on the generic features (groups, restricted clients) |
| Custom claims, mappers, attribute store | no: standard claims, fixed in code |

## What is kipit-specific today

Read from the code on `main` before phase 1 (phase 1 since: the first four rows follow the profile):

| Part | Where it is wired | Today |
|---|---|---|
| `kipit` scope, `kipitid_unit` claim | `provider.ScopeKipit`, `Claims` (`usecase/provider/requests.go`); `client.IsScopeAllowed` (`delivery/oidc/models.go`); `SupportedScopes` (`delivery/oidc/oidc.go`) | any client may ask |
| `/api/v1`: changes, snapshot, friend and profile writes, import | `delivery/http/apps.go`, `usecase/people` | **any client's secret** reads everyone (`snapshot`) and acts as any user |
| Pokes | `people.Options.Clients`, every client with `poke` | any client may have one |
| `kipitid_changes_endpoint` in discovery | `delivery/oidc/oidc.go` `discovery` | always |
| No consent screen | implicit: nothing asks | every client |
| Unit and default visibility | `users.unit`, `users.visibility`; `auth/profile.go`; the account page (`Account.tsx`, `VisibilityPicker`) | always shown |
| Event log and friendships | SQLite triggers (`00004_sync.sql`), `friendships` | always written |
| `<client>:admin` groups | `Claims` filters them; `domain.Groups` lets an admin grant `admin` only | `<client>:…` can't be granted yet |

The biggest gap is the second row. Put a Grafana in `KIPITID_CLIENTS` today and its secret can pull every person of the
world and befriend anyone as anyone. design.md's trust note plans to fix this by moving the writes to the user's own
access token. With profiles, an `oidc` client never reaches `/api/v1` at all, so that upgrade is no longer needed
before third-party apps connect. `kipit` clients keep asserting the user, and they can do that because only the
operator makes them `kipit`.

Decoupling costs little: the protocol layer, the session checks, passkeys, MFA, providers and the audit log are
already generic. The kipit parts hang off a few places that look at the client: scopes, `/api/v1` authentication,
pokes, discovery, and one flag for the account page.

## Options weighed

| Option | Verdict | Why |
|---|---|---|
| Config file (Authelia's YAML) | rejected | a second config surface next to the env that kipitiny's compose writes; a parser, a mount and reload rules, for what one JSON field says |
| Env preset (`KIPITID_TEMPLATE=kipit-social`) | rejected | it applies to the whole instance, but trust is per app: a world also hosting Immich would make Immich first-party too, or need the per-client field anyway, and then the preset only repeats what the clients say |
| Feature flags (`KIPITID_FRIENDS`, `KIPITID_SYNC`, `KIPITID_KIPIT_SCOPE`…) | rejected | combinations nobody tests (sync without the writes?), and every flag is a security choice handed to the operator |
| **Per-client profiles** | **chosen** | trust is a property of an app, so it belongs on the app's client; a closed set in code keeps each bundle tested and reviewed as one |
| Admin-panel choice at setup ("what is this kipitid for?") | rejected | state in the database that must agree with the env clients; hard to redo; and first-party trust would come from a web form, so a stolen admin session could grant it |
| User-defined profiles (Authentik blueprints, Keycloak realm exports) | rejected | powerful, and the reason those IdPs are large; kipitid has two bundles to describe |
| Several worlds in one instance (Keycloak realms, Zitadel organisations) | rejected | one kipitid is one world; run a second binary for a second one |
| Per-client claim mapping (Authelia claims policies, Authentik property mappings, Pocket ID custom claims) | rejected | it is the generic attribute store the issue rules out; apps that need a role in a claim of their own manage that role in the app |

So the answer is "a mix", but a small one: a per-client field, plus instance behaviour **derived** from the clients
instead of being configured. The deployment-level "template" the user picks is kipitiny's `kipit-world`, which writes
`"profile": "kipit"` into the clients it generates. That template is where the "kipit social" bundle lives for an operator.

### How the others do it

From their documentation, as of this writing:

| IdP | Config model | Taken | Left |
|---|---|---|---|
| Pocket ID | startup settings in env; app settings in the database, edited in the admin UI (or env with `UI_CONFIG_DISABLED`); clients made in the admin UI, with allowed user groups | clients in the admin panel; restricting a client to groups | custom claims per user and group |
| Authelia | one YAML file; each client has `public`, `consent_mode` (`explicit`, `pre-configured` for a duration, `implicit`, discouraged), `authorization_policy` (`one_factor`/`two_factor`), `claims_policy` | `public`; consent remembered per user, client and scopes | the file; claims policies |
| Authentik | everything in the database; blueprints (YAML, applied from a watched directory) to declare objects; scope mappings as Python expressions | nothing directly; kipitiny's template plays the blueprint's role | expressions, the object model |
| Zitadel | instance › organisation › project › application; roles per project | roles per app, as `<client>:<name>` groups | the hierarchy |
| Keycloak | realms; per-client default and optional client scopes; protocol mappers | a fixed set of allowed scopes per client (the profile) | realms, mappers |

## The model

### Profiles

| | `oidc` | `kipit` |
|---|---|---|
| For | any OIDC app | kipitrek, kipitfit, later kipit apps |
| Scopes | `openid`, `profile`, `email`, `groups`, `offline_access` | `openid`, `profile`, `email`, `groups`, `kipit` |
| Consent | asked once per user and scopes, remembered, revocable from the account page; `skipConsent` records the grant without asking | none: first-party |
| `mfa` (second factor required) | allowed | allowed |
| `/api/v1` | `403 first_party_only` | yes |
| `poke` | refused at start | allowed |
| Public client (no secret) | allowed | refused: `/api/v1` needs a secret |
| Refresh tokens | with `offline_access`, after consent | none: the app keeps its own sessions |
| Made in | `KIPITID_CLIENTS` or the admin panel | `KIPITID_CLIENTS` only |
| Groups in `groups` | `admin` and its own `<client>:…` | the same |

A profile is a Go value in `internal/usecase/provider` (allowed scopes, consent, `/api/v1`, pokes, public, refresh),
and the rest of the code asks the client's profile, never its id. There is no third profile until an app needs one.

### What follows from having a `kipit` client

Decided once at start: `kipit` clients come from env only, so whether any exist is known when the server starts.

- `/api/v1` is mounted, and answers `kipit` clients only.
- Discovery carries `kipitid_changes_endpoint`. A plain kipitid has none, so a kipit app pointed at it signs in
  only, as with any other provider (design.md's three ways to run an app hold).
- `/api/auth/state` says `world: true`; the account page shows unit and default visibility only then.
- Pokes go to `kipit` clients with a `poke` URL (only they can have one).

What stays as it is either way: the `users.unit` and `users.visibility` columns, the `friendships` table, and the
event-log triggers. They cost nothing on a plain instance, and an instance that gains a kipit app later has its data
and log already. No migration either way, and nothing is dropped.

### Fields added to the client JSON

Additive, as design.md promised: unknown fields stay refused.

| Field | Profiles | What |
|---|---|---|
| `profile` | all | `oidc` or `kipit`; missing is `kipit` with a warning until 1.0, then refused at start |
| `name` | all | shown on the consent screen and the account page's list of apps; defaults to `id` |
| `url` | all | where the Apps page opens it; defaults to its first post-logout web page |
| `public` | `oidc` | no `secrets`; PKCE (already required) is the proof; loopback `http` on any port and private-use scheme redirects allowed (RFC 8252) |
| `groups` | all | the names this app's groups may take (`["admin", "editor"]` → `<client>:admin`, `<client>:editor`); an admin grants only these |
| `restricted` | all | `true`: only `admin` and members of one of this app's groups may sign in to it |
| `skipConsent` | `oidc` | `true`: no consent screen; the grant is recorded as if accepted (see [Skipping consent](#skipping-consent)) |
| `mfa` | all | `true`: only a sign-in that passed a second factor gets a code (see [A second factor per client](#a-second-factor-per-client)) |

### Examples

A plain kipitid for the apps you host:

```sh
KIPITID_APP_URL=https://id.example.com
KIPITID_SECRET_KEY=AGE-SECRET-KEY-1…
KIPITID_CLIENTS='[
  {"id": "grafana", "profile": "oidc", "name": "Grafana", "secrets": ["…"],
   "redirectURIs": ["https://grafana.example.com/login/generic_oauth"],
   "groups": ["admin", "editor"], "restricted": true, "mfa": true},
  {"id": "immich", "profile": "oidc", "name": "Immich", "secrets": ["…"],
   "redirectURIs": ["https://photos.example.com/auth/login"]}]'
```

No `kipit` client, so no `/api/v1`, no `kipitid_changes_endpoint`, and no unit or visibility on the account page.
Mobile apps' private-use scheme redirects come with public clients (`"public": true`, no `secrets`).

"kipit social", as kipitiny's `kipit-world` template writes it, with a third-party app in the same world:

```sh
KIPITID_CLIENTS='[
  {"id": "kipitrek", "profile": "kipit", "secrets": ["…"],
   "redirectURIs": ["https://trek.example.com/api/auth/oidc/callback"],
   "postLogoutRedirectURIs": ["https://trek.example.com/"], "poke": "http://trek:8080/api/kipitid/poke"},
  {"id": "kipitfit", "profile": "kipit", "secrets": ["…"],
   "redirectURIs": ["https://fit.example.com/api/auth/oidc/callback"],
   "postLogoutRedirectURIs": ["https://fit.example.com/"], "poke": "http://fit:8080/api/kipitid/poke"},
  {"id": "gitea", "profile": "oidc", "secrets": ["…"],
   "redirectURIs": ["https://git.example.com/user/oauth2/kipitid/callback"]}]'
```

kipitrek and kipitfit sync friends and sign in without a consent screen. Gitea signs in with consent, sees standard
claims and its own groups, and gets `403` on `/api/v1`.

## Customisable, and what stays hard-coded

| Area | Customisable | Where | Hard-coded, for security |
|---|---|---|---|
| Branding | name, logo, accent colour ([Branding](#branding)) | admin panel | layout and theme (kipitidy); raster logos only, re-encoded; no custom HTML, CSS or script on any page |
| Sign-in methods | external providers and their policies (built); passwords on or off (`KIPITID_PASSWORDS`); passkeys follow `KIPITID_APP_URL` | env, admin panel | a provider's sign-in never counts as kipitid's second factor; admins need one |
| Registration | invite-only or open (`KIPITID_REGISTRATION_ENABLED`); providers' `create` policy and email domains | env, admin panel | the first account comes from the setup token |
| Scopes and claims | which bundle a client has (its profile) | client JSON | the claims themselves; standard scopes give standard claims only; a client sees `admin` and its own groups, never another app's |
| Consent | by profile; `skipConsent` per `oidc` client, off by default | client JSON, admin panel | the grant is recorded and revocable whether asked or not |
| Second factor | `mfa` per client | client JSON, admin panel | admins always need one; `admin` and `<client>:admin` only from a sign-in that passed one |
| Groups | the names each app's groups take; who is in them; `restricted` | client JSON, admin panel | a client sees `admin` and its own groups only |
| Usernames | each person picks and changes their own | account page | the rules ([Usernames](#usernames)); a name once held is never given to another account |
| Clients | `oidc` clients in env or the panel | env, admin panel | code flow, PKCE S256, exact redirect URIs, `iss` in the response, secrets of 32+ characters, generated in the panel |
| Lifetimes | none | code | sessions 7 days unused / 30 days; codes 1 minute; ID and access tokens 10 minutes; refresh tokens 7 days unused / 30 days |
| Rate limits, audit, keys | none | code | as built: per-IP budgets, `audit_events`, RS256 keys sealed with `KIPITID_SECRET_KEY` |

Lifetimes and limits stay constants on purpose: each knob is a way to configure kipitid into something weaker, and
nobody has asked for one.

## Decided

The six questions of the first review, as the user answered them on #25.

### A missing profile

A client without `profile` is `kipit`, with a warning at start, until 1.0. From 1.0, kipitid refuses to start until
every client in `KIPITID_CLIENTS` says its profile (`feat!:`, in the release notes). See [Migration](#migration-for-existing-worlds).

### Skipping consent

An `oidc` client may skip the consent screen: `"skipConsent": true` in the client JSON, or a switch on the client's
page in the admin panel. It is off by default.

- In the panel, turning it on takes a second factor passed within the step-up window (`AdminMFAWindow`, as every
  admin route) and is audited (`client_changed`, detail `skipConsent on`). Turning it off is audited too. In env, the
  operator set it; kipitid logs it at start.
- A `kipit` client already has no consent: `skipConsent` there is refused at start, since it would say nothing.
- A skipped consent still records the grant (user, client, scopes, time; `consent_granted`, detail `skipped`), so
  the account page lists the app like any other and the user can revoke it. Revoking ends its refresh tokens; the
  next sign-in to that app records a grant again without asking, which the account page says next to the app.
- `offline_access` with `skipConsent` is allowed: the grant is what refresh tokens hang off, and it is revocable.

### A second factor per client

`"mfa": true` (client JSON or panel), for apps that can't check `amr` or `acr` themselves (Grafana, most of them).

- A sign-in to that app whose session has no `mfa` in `amr` doesn't get a code. kipitid sends the browser to its
  second step: the step-up the admin pages use, a passkey or a code. The request then completes. The session keeps
  the new `amr`, as a step-up does.
- An account without a second factor goes to enrolment (a passkey, or an authenticator app when the server has
  `KIPITID_SECRET_KEY`), then back to the request: the same path as `mfa_setup_required` for admins.
- `prompt=none` without `mfa` answers `interaction_required`. A provider's sign-in (`ext`) counts only once kipitid's
  own second factor passed after it, as for admins.
- The ID token then always says `acr` `kipitid:mfa`, so an app that does check has the same answer.
- Turning `mfa` off in the panel takes the step-up window and is audited, as `skipConsent`.

### Passkey-only instances

`KIPITID_PASSWORDS=false` turns passwords off. Passkeys must be on (`KIPITID_APP_URL` a host name, not an IP), or
kipitid refuses to start. Passwords stay on by default.

- **Setup:** the setup token, an email, a name and a username, then a passkey. A passkey with user verification is
  `["hwk","mfa"]` or `["swk","mfa"]`, so the first admin has their second factor from the start.
- **Recovery codes:** adding the account's first passkey shows 10 recovery codes once, in the authenticator app's
  format and rules (SHA-256 only, each works once, the same locks). They exist only to recover a lost passkey.
- **Invites and sign-up:** accepting an invite, or signing up when registration is open, ends with a username and a
  passkey (or a provider, as today) instead of a password. With mail, sign-up verifies the email first (phase 4).
- **No password reset.** *Forgot your password?* becomes *Lost your passkey?*: an emailed link (the reset link's
  rules: SHA-256 stored, in the fragment, one hour, answered the same whatever the account) that lets the person add
  a passkey. It is the first step only, as a password reset is today. An account with recovery codes then gives one,
  and without one nothing is added. A passkey added that way signs out every other session (`user.sessions_revoked`)
  and is audited.
- **Lost everything** (passkeys and recovery codes): an admin sends a recovery link, step-up and audited. It is
  emailed to the account's address, never shown to the admin. Opening it removes the account's passkeys and
  recovery codes and lets the person enrol again. Without mail, or for the last admin: `kipitid recovery-link <email>`
  on the server prints one. Whoever has a shell there owns the database anyway.
- **Turning passwords off on an existing instance:** password sign-in answers `passwords_off`. Accounts with a
  passkey or a provider are unaffected. Accounts with only a password use *Lost your passkey?*, which for an account
  without a second factor is email only, as a password reset is today. Password hashes are kept unused, so turning
  passwords back on restores them; nothing is deleted.
- What took the password (adding a passkey, linking a provider, deleting the account) takes a passkey step-up
  instead, or the provider confirm that accounts without a password already use.

### Usernames

Every account gets a `username`, sent as `preferred_username` with the `profile` scope.

- **Rules:** 3 to 32 characters: lowercase ASCII letters, digits, `.`, `-` and `_`. It starts and ends with a letter
  or a digit, and has no two punctuation marks in a row. Typed names are folded to lowercase, so `Alice` and `alice`
  are one name. ASCII only means no look-alike letters. A short reserved list (`admin`, `root`, `kipitid`, `system`,
  `support`, `security`…) is refused. `username_taken` when another account holds it.
- **Chosen** at setup, sign-up and invite acceptance (required there), or on the account page. Accounts from before,
  and accounts a provider's `create` makes, have none until the person picks one, unless the provider's own
  `preferred_username` is valid and free, which is then taken. Without one, the claim is absent.
- **Changeable** on the account page, audited (`username_changed`, old and new). It is a `user.upserted` for the kipit
  apps. A name once held stays with its account forever (a `usernames` table, like the tombstones of deleted users),
  free for its owner to take back, never for anyone else. That holds after a deletion too.
- **Apps that key users on it:** OIDC says to key on `sub`, and kipit apps do. An app that keys on the username (the
  Jellyfin SSO plugin, by its README) sees a renamed person as a new user, with a new, empty account there. Because a
  name is never reused, a rename can never hand one person's account in an app to someone else. The account page
  warns before a change and lists the apps the person has granted.

Recipes, in `docs/apps.md` (phase 15; there, Gitea became Forgejo: Gitea sends no PKCE yet, which kipitid requires):

- **Gitea:** Site administration › Authentication sources › OAuth2, provider *OpenID Connect*, auto-discovery URL
  `<issuer>/.well-known/openid-configuration`, scopes `openid profile email groups`, group claim `groups`, admin group
  `gitea:admin`. Redirect URI `https://git.example.com/user/oauth2/<source name>/callback`. In `app.ini`,
  `[oauth2_client]` `USERNAME = preferred_username`, `ENABLE_AUTO_REGISTRATION = true`, and `ACCOUNT_LINKING = login`
  (never `auto` until emails are verified). Gitea keys the link on `sub`, so a rename in kipitid doesn't make a new
  user.
- **Jellyfin** (the SSO plugin): OpenID provider with the issuer, client id and secret, redirect URI
  `https://<jellyfin>/sso/OID/redirect/<provider name>`, `roleClaim` `groups`, `adminRoles` `jellyfin:admin`,
  `roles` `jellyfin:user` with the client `restricted`. The username comes from `preferred_username` (its default).
  The plugin matches users by username, so the recipe says to rename in Jellyfin first when renaming in kipitid.

### Branding

A name, a logo and an accent colour, set in the admin panel (System › Branding), stored in SQLite. They are in the
panel rather than env because a logo is a file, a colour shouldn't need a restart, and the name moves with them. A
kipitid that is never branded says `kipitid` with its rose.

- **Name:** up to 40 characters, plain text. It appears on every page, in emails (subject and body, next to
  `KIPITID_SMTP_FROM`'s own display name) and on the consent screen.
- **Logo:** PNG or JPEG only, no SVG at all, so there is no script to strip. At most 256 KB and 1024×1024. The server
  decodes it with the standard library and re-encodes it as a PNG of at most 512×512, which drops metadata and any
  file that only pretends to be an image. It is served from kipitid's origin at `/api/branding/logo`, `image/png`,
  `nosniff`, cacheable by its hash.
- **Accent:** a `#rrggbb` colour per theme, light and dark, each refused unless text on it and it on its page reach
  WCAG AA (4.5:1). One colour can't reach it against both white and the dark page (it would need a relative luminance
  under 0.18 and over 0.19), so the dark theme has its own, as kipitid's rose has. It goes in as kipitidy's accent
  token: a checked value, never CSS.
- **Sign-in pages** (sign-in, second step, sign-up, invite, *Lost your passkey?*, consent, sign-out) show the logo
  and name above the form and the accent on buttons and links. They come from `/api/auth/state`, a public route, so
  nothing waits for a session. The consent screen shows the instance's branding and the app's `name` and redirect
  host, never a logo of the app's: a client can't dress up as something else.
- Every change is behind `AdminAccess` and audited (`branding_changed`).

## Security boundaries

A client that isn't `kipit` can never:

- call `/api/v1`: no snapshot or changes (the names of everyone in the world), no friend or profile writes, no import;
- have a `poke` URL, so kipitid never makes a request it chose (the SSRF rule in the README holds);
- get the `kipit` scope or its claims;
- get tokens for a user without a grant: one they accepted, or, with `skipConsent`, one recorded at their sign-in
  that they can see and revoke;
- see another app's groups, or `admin` and `<client>:admin` from a sign-in without a second factor (unless
  `KIPITID_ADMIN_MFA=false` and the admin has none);
- get a code from a sign-in without a second factor when it is `mfa`;
- sign in someone outside its groups when it is `restricted`;
- keep a refresh token past a ban, a deletion, a new password, a `user.sessions_revoked` (signing out, signing out
  other sessions, a first second factor, unlinking a provider, a recovered passkey), a revoked grant or its own
  deletion;
- sign anyone out without an ID token of its own naming the signed-in user (as built);
- learn any email but the signed-in user's, and only with `email`;
- show its own logo or wording on kipitid's pages.

And the trust itself:

- First-party (`kipit`) comes only from `KIPITID_CLIENTS`: from the operator, never from a request or the panel. A
  stolen admin session can make an `oidc` client, or skip its consent, only within the step-up window, and each change
  is in the audit log and on the users' account pages.
- A panel client can't be turned into a `kipit` one: the operator moves it to env.
- The consent screen names the app and the host its redirect URI goes to, so a client named after another app is
  caught at the screen.
- Panel secrets are made by kipitid (32 random bytes), shown once, stored as SHA-256 like every other token. Env
  secrets stay in env as today.
- A refresh token is stored as SHA-256 and rotates on every use. A reused one revokes its whole family and is
  audited (`refresh_reused`).
- An admin's recovery link goes to the account's email only, so an admin can't take over an account that has a
  second factor without its mailbox.

## Migration for existing worlds

Nothing to do on upgrade:

- A client without `profile` is `kipit`, which is exactly what every client is today, and kipitid logs
  `client "kipitrek" has no profile: treated as kipit; set "profile": "kipit"`. Existing journeys and fixtures pass
  unchanged.
- kipitiny's `kipit-world` template (phase 6 of design.md, not built yet) writes `"profile": "kipit"` from its first
  version.
- From 1.0, kipitid refuses to start until every client says its profile (`feat!:`, in the release notes).
  Otherwise an implicit `kipit` would stay the default for every Grafana added to env by hand.
- The apps change nothing: their scopes, `/api/v1`, pokes and the `client` module work as before. A kipit app
  connected to a plain kipitid finds no `kipitid_changes_endpoint` and signs in only, as it already does with any
  other provider.
- Existing accounts keep their passwords (passwords stay on by default) and have no username until they pick one;
  the account page asks. `preferred_username` is absent until then.
- No schema change is destructive. New tables (`grants`, `oidc_clients`, `refresh_tokens`, `usernames`,
  `branding`) and new columns (`users.email_verified_at`, `users.username`) are additive.

## Phases

Each one is a PR that ships on its own, with tests in the five layers as AGENTS.md says, README and design.md
updated with it.

1. **Profiles.** `profile` in the client JSON; `poke` and the `kipit` scope only for `kipit`; `/api/v1` mounted
   with a `kipit` client and answering `403 first_party_only` to the others; `kipitid_changes_endpoint` only with one;
   the start-up warning. Closes the `/api/v1` hole. `routeAccess`, `journey_sync_test.go` and a journey of an `oidc`
   client refused. Done: `provider.Profiles`; discovery lists the `kipit` scope only with a `kipit` client too.
2. **Account page follows the world.** `world` in `/api/auth/state`; unit and visibility hidden without it; Playwright
   on both. Done: `auth.Options.World` from `provider.World(clients)`.
3. **Consent.** `grants` (user, client, scopes, time); the web app's consent page before an `oidc` client's code;
   `prompt=consent` honoured, `prompt=none` without a grant answers `consent_required`; "Apps" on the account page
   lists grants and revokes them; `consent_granted` / `consent_revoked` audited. `name` and `skipConsent` in the
   client JSON. Done: `oidc_grants`; the check is in `provider.Complete`, the screen posts to `/oidc/consent` as
   the sign-out's confirmation does.
4. **Verified emails.** `users.email_verified_at`, set when an invite sent by email is accepted, when a sign-up's
   verification link is opened, or when a provider's `create` makes an account from a verified email; an invite
   link copied by hand verifies nothing. `email_verified` tells the truth from then on. Done: the column, emailed
   invites (`invites.emailed`), providers' `create`, and sign-up with email going by a link (`signups`): the
   account is made when it is opened, and an address with an account gets an email saying so, the same answer.
5. **Groups per client.** `groups` and `restricted` in the client JSON; the admin panel grants `<client>:<name>` for the
   declared names (`domain.Groups` grows from the clients); a restricted client's refusal is a page, not a code.
   Done: `provider.Groups(clients)` is what an admin may grant (`GET /api/admin/groups`); the check is in
   `provider.Complete`, before consent, and the page is `/no-access`.
6. **A second factor per client.** `mfa` in the client JSON; the request goes through the second step or enrolment
   and comes back; `interaction_required` for `prompt=none`. Journeys for each path, Playwright for the enrolment one.
   Done: the check is in `provider.Complete`, after the session's freshness and before consent; the page is
   `/second-factor`, which steps up with `/api/me/mfa` or sets a factor up (that passes it) and goes back to
   `/oidc/login`. Sessions of an account with a second factor all pass it at sign-in, so the step-up there only meets
   sessions from before `amr` was kept.
7. **Clients in the admin panel.** `oidc_clients`, `oidc` profile only: create (secret shown once), rotate (two
   secrets), delete (revokes its grants and refresh tokens), the `skipConsent` and `mfa` switches, all audited, behind
   `AdminAccess`. Env clients show read-only; an id taken in env can't be made in the panel. The provider looks
   clients up in env, then the database. Done: the store (`oidc_clients`, secrets as SHA-256), the rules
   (`provider/clients.go`, `provider.CheckClient` shared with `KIPITID_CLIENTS`), `/api/admin/clients` and the
   admin page *Apps*; OpenID Connect is on with `KIPITID_SECRET_KEY`, clients or not. Deleting a client ends its
   refresh tokens (phase 9).
8. **Public clients.** `public` (panel and env), `token_endpoint_auth_method` `none`, RFC 8252 redirects, `oidc` only.
   Done: a public client is op's native type with `AuthMethodNone` (op then insists on the verifier, and matches
   loopback redirects on any port); `provider.CheckClient` lets it use a reversed-domain scheme; set once, when made.
9. **Refresh tokens.** `offline_access` for `oidc` clients with a grant; `refresh_tokens` hashed, rotating, family
   revoked on reuse; revoked by the events listed above; the revocation endpoint (RFC 7009). zitadel's `op` already
   has the grant; `storage.go` stops refusing it. Done: `provider/refresh.go` (the rules, checked at each use: the
   person may still sign in to the app, its grant still holds `offline_access`), `refresh_tokens` ended in the same
   write as the session sign-out, grant, client or user that ends them (`sqlite/events.go` `revoke`), `/oidc/revoke`
   under the token endpoint's limiter.
10. **Usernames.** `users.username` and `usernames`; the rules; asked at setup, sign-up and invite, set and changed on
    the account page; `preferred_username`; `username_changed`; taken from a provider when valid and free. Done
    (10a): migration 00016 (`users.username`, `usernames`, and a `user.upserted` on a rename), the rules in
    `auth.Username`, the claim in the store's write itself (`sqlite/users.go` `claimUsername`), `PUT /api/me/username`
    and the account page's card, `preferred_username`, a provider's `create` taking its own. Then (10b): required at
    setup, sign-up (kept with the emailed sign-up, `signups.username`, migration 00017; taken since, the account
    comes without one) and invite acceptance, with a password or a provider.
11. **Passkey-only: recovery codes and recovery links.** Recovery codes with the first passkey; *Lost your passkey?*;
    the admin's recovery link and `kipitid recovery-link`. Useful with passwords on too. Done (11a): a passkey added
    to an account without recovery codes brings them (`AddRecoveryCodes`, one conditional insert); they last while a
    second factor does (`SetTOTP` off keeps a passkey's, `DeletePasskey` drops them with the last factor, both in the
    write); a recovery code passes without the app. Then (11b): *Lost your passkey?* is the reset link's other way
    (`auth.RecoverWithPasskey`, `/api/auth/recover`), on the reset page; with passwords on it is the same link, so a
    phase 12 page renames it. Then (11c): a recovery link is a reset link marked `recovery` (migration 00018); used, it
    removes the second factors (`RemoveSecondFactors`, one transaction) and asks no code, for a new passkey or a new
    password; the admin's is emailed only (`recovery_needs_email` without email), `kipitid recovery-link` prints one.
12. **Passkey-only: passwords off.** `KIPITID_PASSWORDS=false`; setup, invites and sign-up with a passkey;
    `passwords_off`; password step-ups replaced. Journeys on a passkey-only `wire()`, Playwright on Chromium (virtual
    authenticator). Done: `auth.Options.PasswordsOff`; a new account's passkey is made before the account
    (`NewAccountOptions`, `/api/auth/new-account/options`), which takes the ID it holds, and brings recovery codes;
    password sign-in, change and reset answer `passwords_off` (the hashes stay); a confirmation takes a second factor
    passed within `ConfirmWindow`; the reset link adds a passkey; `wire()` refuses passwords off without passkeys. The
    UI's forms make the passkey, and a sign-in's recovery codes show at the root (`NewRecoveryCodes`). Playwright runs a
    third, passkey-only server whose admin `global-setup.ts` makes in Chromium.
13. **Branding: name and accent.** The `branding` row, the admin page, `/api/auth/state`, the contrast check, emails.
    Done: migration 00019 (`branding`, one row), `auth.SetBranding` (admins; the name and contrast checks; audited),
    `PUT /api/admin/branding`, `branding` in `/api/auth/state`; the emails say the name (`email.render`); the app
    sets the name in its strings (`{{brand}}`), the tab title and the wordmark, the accents on kipitidy's `--primary`
    and `--ring` (kipitidy's `themeCSS`); System › Branding. The accent is one per theme (see [Branding](#branding)).
14. **Branding: logo.** Upload, decode, re-encode, limits, `/api/branding/logo`; the sign-in pages show it. Done:
    migration 00020 (`branding.logo`, `logo_hash`); `auth.SetLogo` checks the size from the header before decoding,
    shrinks (`shrink`, an average of the pixels each one covers) and encodes a PNG, all standard library;
    `PUT`/`DELETE /api/admin/branding/logo`, `GET /api/branding/logo` (public, immutable at its hash); the wordmark on
    every page shows it, and System › Branding uploads it.
15. **Recipes.** `docs/apps.md`: Immich, Jellyfin, Gitea, Grafana, each with the client JSON, the app's settings, and
    how its admin maps to groups. After usernames. Done, with Forgejo in Gitea's place: Gitea sends no PKCE in any
    release (go-gitea/gitea#38202 is open), Forgejo has since 8.0. Each recipe says what the app needs to send PKCE
    (Immich 1.132, Grafana's `use_pkce`). Immich admins stay Immich's (its role claim wants a bare `admin`), and the
    recipes warn where an app links accounts by email (Immich) or username (Jellyfin).
16. **Conformance.** A workflow (schedule and manual, not every PR) runs the OpenID Foundation suite in Docker against
    kipitid with an `oidc` client: Basic OP and Config OP, then the refresh-token tests once phase 9 ships. The known
    gaps in design.md are fixed or declared.
    *Done in part:* `conformance/run.sh` (and `.github/workflows/conformance.yml`, weekly) runs the suite's prebuilt
    images with kipitid behind Caddy for an `https` issuer; Config OP passes. Basic OP stays out: it sends no PKCE, which
    kipitid requires of every client, a declared deviation (design.md, Gaps). The refresh-token tests aren't run either.

Phases 1 and 2 are the "template" itself. Consent (3) must ship before the README invites third-party apps. 4 to 9
follow the issue's list; 10 to 14 are the decisions above; any of them may move earlier.

## Open questions

None left from the first review. New ones go on #7.
