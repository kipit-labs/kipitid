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
| Existing worlds | a client without `profile` is `kipit`, with a warning at start, until 1.0; required from 1.0 |
| "family", "homelab" templates | not code: setup recipes in the docs, on the generic features (groups, restricted clients) |
| Custom claims, mappers, attribute store | no: standard claims, fixed in code |

## What is kipit-specific today

Read from the code on `main`:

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
| Consent | asked once per user and scopes, remembered, revocable from the account page | none: first-party |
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
| `public` | `oidc` | no `secrets`; PKCE (already required) is the proof; loopback `http` on any port and private-use scheme redirects allowed (RFC 8252) |
| `groups` | all | the names this app's groups may take (`["admin", "editor"]` → `<client>:admin`, `<client>:editor`); an admin grants only these |
| `restricted` | all | `true`: only `admin` and members of one of this app's groups may sign in to it |

### Examples

A plain kipitid for a homelab:

```sh
KIPITID_APP_URL=https://id.example.com
KIPITID_SECRET_KEY=AGE-SECRET-KEY-1…
KIPITID_CLIENTS='[
  {"id": "grafana", "profile": "oidc", "name": "Grafana", "secrets": ["…"],
   "redirectURIs": ["https://grafana.example.com/login/generic_oauth"],
   "groups": ["admin", "editor"], "restricted": true},
  {"id": "immich", "profile": "oidc", "name": "Immich", "secrets": ["…"],
   "redirectURIs": ["https://photos.example.com/auth/login"]}]'
```

No `kipit` client, so no `/api/v1`, no `kipitid_changes_endpoint`, and no unit or visibility on the account page.
Mobile apps' private-use scheme redirects come with public clients (phase 7).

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
| Branding | the instance's name (`KIPITID_NAME`, default `kipitid`) on pages, emails and the consent screen | env | layout and theme (kipitidy); no custom HTML, CSS or script on the sign-in pages |
| Sign-in methods | external providers and their policies (built); passkeys follow `KIPITID_APP_URL` | admin panel | a provider's sign-in never counts as kipitid's second factor; admins need one |
| Registration | invite-only or open (`KIPITID_REGISTRATION_ENABLED`); providers' `create` policy and email domains | env, admin panel | the first account comes from the setup token |
| Scopes and claims | which bundle a client has (its profile) | client JSON | the claims themselves; standard scopes give standard claims only; a client sees `admin` and its own groups, never another app's |
| Consent | by profile | client JSON | an `oidc` client always asks once; nothing turns it off |
| Groups | the names each app's groups take; who is in them; `restricted` | client JSON, admin panel | `admin` and `<client>:admin` only from a sign-in that passed a second factor |
| Clients | `oidc` clients in env or the panel | env, admin panel | code flow, PKCE S256, exact redirect URIs, `iss` in the response, secrets of 32+ characters, generated in the panel |
| Lifetimes | none | code | sessions 7 days unused / 30 days; codes 1 minute; ID and access tokens 10 minutes; refresh tokens 7 days unused / 30 days |
| Rate limits, audit, keys | none | code | as built: per-IP budgets, `audit_events`, RS256 keys sealed with `KIPITID_SECRET_KEY` |

Lifetimes and limits stay constants on purpose: each knob is a way to configure kipitid into something weaker, and
nobody has asked for one.

## Security boundaries

A client that isn't `kipit` can never:

- call `/api/v1`: no snapshot or changes (the names of everyone in the world), no friend or profile writes, no import;
- have a `poke` URL, so kipitid never makes a request it chose (the SSRF rule in the README holds);
- get the `kipit` scope or its claims;
- get tokens for a user who hasn't consented to its scopes, or after the user revoked that consent;
- see another app's groups, or `admin` and `<client>:admin` from a sign-in without a second factor;
- sign in someone outside its groups when it is `restricted`;
- keep a refresh token past a ban, a deletion, a new password, a `user.sessions_revoked` (signing out, signing out
  other sessions, a first second factor, unlinking a provider), a revoked consent or its own deletion;
- sign anyone out without an ID token of its own naming the signed-in user (as built);
- learn any email but the signed-in user's, and only with `email`.

And the trust itself:

- First-party (`kipit`) comes only from `KIPITID_CLIENTS`: from the operator, never from a request or the panel. A
  stolen admin session can make an `oidc` client, which still needs each user's consent and is in the audit log.
- A panel client can't be turned into a `kipit` one: the operator moves it to env.
- The consent screen names the app and the host its redirect URI goes to, so a client named after another app is
  caught at the screen.
- Panel secrets are made by kipitid (32 random bytes), shown once, stored as SHA-256 like every other token. Env
  secrets stay in env as today.
- A refresh token is stored as SHA-256 and rotates on every use. A reused one revokes its whole family and is
  audited (`refresh_reused`).

## Migration for existing worlds

Nothing to do on upgrade:

- A client without `profile` is `kipit`, which is exactly what every client is today, and kipitid logs
  `client "kipitrek" has no profile: treated as kipit; set "profile": "kipit"`. Existing journeys and fixtures pass
  unchanged.
- kipitiny's `kipit-world` template (phase 6 of design.md, not built yet) writes `"profile": "kipit"` from its first
  version.
- At 1.0, `profile` is required and a client without one stops kipitid at start (`feat!:`, in the release notes).
  An implicit `kipit` would otherwise remain the default for every Grafana added to env by hand.
- The apps change nothing: their scopes, `/api/v1`, pokes and the `client` module work as before. A kipit app
  connected to a plain kipitid finds no `kipitid_changes_endpoint` and signs in only, as it already does with any
  other provider.
- No schema change is destructive. New tables (`grants`, `oidc_clients`, `refresh_tokens`) and a new
  `users.email_verified_at` column are additive.

## Phases

Each one is a PR that ships on its own, with tests in the five layers as CLAUDE.md says, README and design.md
updated with it.

1. **Profiles.** `profile` in the client JSON; `poke` and the `kipit` scope only for `kipit`; `/api/v1` mounted
   with a `kipit` client and answering `403 first_party_only` to the others; `kipitid_changes_endpoint` only with one;
   the start-up warning. Closes the `/api/v1` hole. `routeAccess`, `journey_sync_test.go` and a journey of an `oidc`
   client refused.
2. **Account page follows the world.** `world` in `/api/auth/state`; unit and visibility hidden without it; Playwright
   on both.
3. **Consent.** `grants` (user, client, scopes, time); the web app's consent page before an `oidc` client's code;
   `prompt=consent` honoured, `prompt=none` without a grant answers `consent_required`; "Apps" on the account page
   lists grants and revokes them; `consent_granted` / `consent_revoked` audited. Needs `name`.
4. **Verified emails.** `users.email_verified_at`, set when an invite sent by email is accepted, when a sign-up's
   verification link is opened, or when a provider's `create` makes an account from a verified email; an invite
   link copied by hand verifies nothing. `email_verified` tells the truth from then on.
5. **Groups per client.** `groups` and `restricted` in the client JSON; the admin panel grants `<client>:<name>` for the
   declared names (`domain.Groups` grows from the clients); a restricted client's refusal is a page, not a code.
6. **Clients in the admin panel.** `oidc_clients`, `oidc` profile only: create (secret shown once), rotate (two
   secrets), delete (revokes its grants and refresh tokens), all audited, behind `AdminAccess`. Env clients show
   read-only; an id taken in env can't be made in the panel. The provider looks clients up in env, then the
   database.
7. **Public clients.** `public` (panel and env), `token_endpoint_auth_method` `none`, RFC 8252 redirects, `oidc` only.
8. **Refresh tokens.** `offline_access` for `oidc` clients after consent; `refresh_tokens` hashed, rotating, family
   revoked on reuse; revoked by the events listed above; the revocation endpoint (RFC 7009). zitadel's `op` already
   has the grant; `storage.go` stops refusing it.
9. **Recipes.** `docs/apps.md`: Immich, Jellyfin, Gitea, Grafana, each with the client JSON, the app's settings, and
   how its admin maps to groups.
10. **Conformance.** A workflow (schedule and manual, not every PR) runs the OpenID Foundation suite in Docker against
    kipitid with an `oidc` client: Basic OP and Config OP, then the refresh-token tests once phase 8 ships. The known
    gaps in design.md are fixed or declared.
11. **Branding.** `KIPITID_NAME`. Small, any time.

Phases 1 and 2 are the "template" itself. Consent (3) must ship before the README invites third-party apps. The rest
follow the issue's list.

## Open questions

1. A missing `profile`: `kipit` with a warning, then required at 1.0. Is the 1.0 break acceptable, or should the
   implicit `kipit` stay forever?
2. Should an admin be able to skip consent for an `oidc` client ("my own apps, don't ask")? Proposed: no.
3. Should a client be able to require a second factor (`"mfa": true`) for apps that can't check `amr` (Grafana)? Proposed:
   later, when someone asks.
4. Passkey-only instances (passwords off), as Pocket ID?
5. `preferred_username`: Gitea and Jellyfin want a username, and kipitid has none. Add one to the account, or have the
   recipes map the email?
6. Branding beyond a name (a logo, an accent colour)?
