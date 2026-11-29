<p align="center"><img src="logo.svg" alt="" width="96"></p>

<h1 align="center">kipitid</h1>

<p align="center">
  <b>One account for every kipit-labs app.</b><br>
  Sign in once, keep the same friends in kipitrek, kipitfit and the apps that come next.
</p>

<p align="center">
  <a href="docs/design.md">Design</a>
</p>

kipitid will be an OpenID Connect provider that holds what the apps of one deployment share: who people are and who
their friends are. Each app keeps its own data.

**Status: phase 1, accounts.** The server runs: accounts, invites, sessions, password resets, bans, admins and an
audit log. OpenID Connect, passkeys, outside providers and the friends sync come next. See
[docs/design.md](docs/design.md).

## The server

One Go binary with the React app embedded, on SQLite. Clean architecture: `internal/domain` (entities, ports, errors),
`internal/usecase/auth` (every rule of accounts and admin), `internal/infrastructure` (SQLite with bun and goose
migrations, bcrypt, SMTP), `internal/delivery/http` (routes, cookies, CSRF, rate limits), wired in `cmd/kipitid`; the
app is `web/app/`.

### Quick start

```sh
docker compose up --build          # kipitid on :8080, Mailpit on :8025 catching its email
docker compose logs kipitid        # the setup token, to create the admin account
```

Open http://localhost:8080, create the admin with the setup token, then invite people from Admin › Invites. Without
Docker: `make dev-mail`, `make dev-api` and `make dev-web` (Vite on :5173, setup token `dev-setup-token`).

The image is `ghcr.io/kipit-labs/kipitid`, distroless, running as a non-root user with its database in `/data`.

### Configuration

| Variable | Default | What |
|---|---|---|
| `KIPITID_ADDR` | `:8080` | listen address |
| `KIPITID_DATA_DIR` | `/data` | the SQLite database (`kipitid.db`) and the key signing known-device cookies (`device.key`); a local disk, never NFS/SMB |
| `KIPITID_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `KIPITID_APP_URL` | `http://localhost:<port>` | the public URL, in the links kipitid hands out |
| `KIPITID_SETUP_TOKEN` | random, logged | the token that creates the first admin; one set here is never logged |
| `KIPITID_REGISTRATION_ENABLED` | `false` | `true` lets anyone sign up; off, only invites let people in |
| `KIPITID_COOKIE_SECURE` | `true` when `KIPITID_APP_URL` is `https://` | Secure `__Host-` cookies and HSTS |
| `KIPITID_REAL_IP_HEADER` | | the header a reverse proxy puts the client IP in; `X-Forwarded-For` recommended (see below) |
| `KIPITID_TRUSTED_PROXIES` | | IPs or CIDRs allowed to set that header, comma separated; required with it |
| `KIPITID_SMTP_HOST` | | the mail server; empty turns email off and admins copy the links by hand |
| `KIPITID_SMTP_PORT` | `587` | 465 is implicit TLS, others require STARTTLS |
| `KIPITID_SMTP_INSECURE` | `false` | `true` sends in the clear to a server without STARTTLS; never needed on localhost |
| `KIPITID_SMTP_USERNAME`, `KIPITID_SMTP_PASSWORD` | | sent only over TLS, or to localhost |
| `KIPITID_SMTP_FROM` | | the sender, e.g. `kipitid <id@example.com>`; required with a host |

Behind a reverse proxy, set `KIPITID_REAL_IP_HEADER` and `KIPITID_TRUSTED_PROXIES` to the proxy's own addresses
(the narrowest range that holds them): without them every client counts as the proxy's IP in the sign-in limits,
sessions and audit log, and kipitid warns in its logs. Prefer `X-Forwarded-For`: kipitid takes its rightmost address
that isn't a trusted proxy, which a client can't forge. A single-value header (`X-Real-IP`, `CF-Connecting-IP`) is
read as is, so the proxy must overwrite it, never pass on the client's. A trusted range wider than a /8 is warned
about at start.

### Sign-in protection

- **Per network:** 10 failed sign-ins from one IP (an IPv6 /64) in 15 minutes lock it out, a success doesn't wipe them.
- **Per email and network:** 5 failures for one email from one network in 15 minutes lock that pair, even with the
  right password, so a guesser can't keep trying and nobody else is locked out by it.
- **Per email:** 20 failures in an hour, from anywhere, lock the email for every browser except the owner's known
  devices: a successful sign-in sets a signed `kipitid_device` cookie (180 days) that lets the right password through
  this lock. Someone hammering an email thus slows down guessers without locking its owner out of their own phone.
- **Current password:** 5 wrong current passwords in 15 minutes (changing the password, deleting the account) lock
  both for that account, so a stolen session can't guess its way to them.
- The email counts start over after its last sign-in, reset or password change; each lock refusal is audited (`locked`).
- Forgot-password answers 204 at once and sends in the background, so neither its timing nor a mail error tells
  whether the account exists. Reset and invite links carry their token in the fragment (`#token=`), which never
  reaches a server log or a `Referer`, and the app removes it from the address bar.
- Sessions end after 30 days, or 7 days unused. Invites stop working once their maker is no longer an admin.

### API

JSON over `/api`, signed in by the `kipitid_session` cookie (`__Host-kipitid_session` over HTTPS; HttpOnly,
SameSite=Lax; only its SHA-256 is stored).
Changes need `Content-Type: application/json` and are refused from another site (`Origin`, `Sec-Fetch-Site`). Errors
are `{error, code, params?}`; every `code` has an `en` and `fr` translation in `web/app/src/locales`.

| Route | Who | Answer |
|---|---|---|
| `GET /api/health` | anyone | 204 |
| `GET /api/auth/state` | anyone | `{setupRequired, registrationOpen, emailEnabled, user?}` |
| `POST /api/auth/setup` | anyone, once | `{setupToken, email, name, password}` → the admin, signed in |
| `POST /api/auth/login` | anyone | `{email, password}` → the user, signed in; locks under [sign-in protection](#sign-in-protection) |
| `POST /api/auth/register` | anyone, when registration is on | `{email, name, password}` → the user, signed in |
| `POST /api/auth/logout` | anyone | 204 |
| `POST /api/auth/password/forgot` | anyone, when email is on | `{email}` → 204, the same whether the account exists or not |
| `POST /api/auth/password/reset` | anyone with a link | `{token, password}` → the user, signed in, every other session signed out |
| `POST /api/invites/accept` | anyone with a link | `{token, name, password}` → the user, signed in |
| `GET` / `PATCH /api/me` | signed in | the user; `{name?, language?, unit?, visibility?}` |
| `DELETE /api/me` | signed in | `{password}` → 204; never the last admin |
| `PUT /api/me/password` | signed in | `{currentPassword, password}` → 204, the other sessions signed out |
| `GET /api/me/sessions` | signed in | `[{id, userAgent, ip, createdAt, lastUsedAt, current}]` |
| `DELETE /api/me/sessions` | signed in | 204: signs out every other session |
| `DELETE /api/me/sessions/{id}` | signed in | 204: signs out one, not the current |
| `GET /api/admin/users` | admin | every user, with groups and ban |
| `POST /api/admin/users/{id}/password-link` | admin | `{}` → `{link?, emailSent}`: a link valid 24 h, emailed to the user when email is on (and then not returned); not for admins or banned users |
| `PUT` / `DELETE /api/admin/users/{id}/ban` | admin | `{reason}` → 204: bans and signs out everywhere / lifts it |
| `PUT` / `DELETE /api/admin/users/{id}/groups/{group}` | admin | 204: adds to or removes from `admin` |
| `GET` / `POST /api/admin/invites` | admin | pending invites / `{email, send}` → the invite with `{link, emailSent}`, valid 7 days |
| `DELETE /api/admin/invites/{id}` | admin | 204 |
| `GET /api/admin/audit?before={id}` | admin | 100 security events, newest first |

Admins are the members of the `admin` group, admin of kipitid and every app; groups like `<client>:admin` come with
OpenID Connect.

## The `social` module

```sh
go get github.com/kipit-labs/kipitid/social
```

Standard library only, Go 1.22 or later.

| Package | What |
|---|---|
| `social` | `Visibility`, `Relation`, `CanView`, `EffectiveVisibility`; `Service` (friend requests, profiles, who sees what) over the app's `Repo`; `Interactions` (kudos, comments) over its `InteractionRepo` |
| `socialtest` | `Run` and `RunInteractions`, the contract every adapter passes; `VisibilityCases` for feed SQL tests (`InFeed()` keeps a feed's); `Fake`, an in-memory store |
| `socialhttp` | `Mount`: `/api/social/*`; `MountItems`: kudos and comments under an app's item route; `Routes`, `ItemRoutes(pattern)` |

The JSON types and error codes are all in `social/wire.go`, which the UI generates its TypeScript from.

```go
svc := social.NewService(store, time.Now)
socialhttp.Mount(mux, svc, socialhttp.Options{CurrentUser: currentUser, WriteError: writeError})
socialhttp.MountItems(mux, "/api/hikes/{id}", social.NewInteractions(svc, store), hikeItem, opts)
```

| Route | Signed out | Answer |
|---|---|---|
| `GET /api/social/connections` | 401 | `{friends, incoming, outgoing}` |
| `GET /api/social/people/{id}` | public profiles only | `{user, visibility, relation, canView}` |
| `PUT /api/social/friends/{id}` | 401 | `{relation}`: sends a request, or accepts theirs |
| `DELETE /api/social/friends/{id}` | 401 | 204: unfriends, cancels or declines |
| `PUT`/`DELETE {item}/kudos` | 401 | 204 |
| `GET {item}/comments` | if the item shows | `[{id, author, body, createdAt}]`, oldest first |
| `POST {item}/comments` | 401 | 201, the comment |
| `DELETE {item}/comments/{commentId}` | 401 | 204, by its author or the item's owner |

A router other than `http.ServeMux` (chi) can mount a mux per route behind its own middleware, and test it registered
each of `socialhttp.Routes` and `socialhttp.ItemRoutes(pattern)`.

### Errors

Make the app's own kinds the module's, so its stores and handlers need no mapping:

```go
var (
	ErrNotFound     = social.ErrNotFound
	ErrConflict     = social.ErrConflict
	ErrUnauthorized = social.ErrUnauthorized
)
```

`WriteError(w, r, err)` then answers by kind:

| Kind | Status | Body |
|---|---|---|
| `*social.Error` (kind `ErrInvalid`) | 400 | its `Code`, `Msg`, `Params`, and `Field` where the app shows one |
| `ErrNotFound` | 404 | |
| `ErrConflict` | 409 | |
| `ErrUnauthorized` | 401 | |

Every code is in `social.Codes`; each needs a translation.

### Feeds

A feed filters visibility in SQL, which `CanView` cannot check. Run the feed query on every case of
`socialtest.VisibilityCases` where `c.InFeed()`: friends' items they share, never the viewer's own. When the app's items
have no visibility of their own (kipitrek's hikes follow their owner's), keep only the cases with `c.Item == ""`.

## The `@kipit-labs/social` package

The friends, kudos and comments UI on those routes, in `web/social/`: React components, TanStack Query hooks and an
`en`/`fr` catalog. No router and no app wording: the app brings its links and its pages around them.

```sh
pnpm add @kipit-labs/social @kipit-labs/kipitidy @tanstack/react-query i18next react-i18next sonner
```

```css
/* after tailwindcss and kipitidy's theme */
@import "@kipit-labs/social/social.css";
```

```tsx
import { SocialProvider, socialNamespace, socialResources } from "@kipit-labs/social";

for (const [lng, bundle] of Object.entries(socialResources)) i18n.addResourceBundle(lng, socialNamespace, bundle);

<SocialProvider
  apiBase="/api/social"
  appName="kipitrek"
  href={(person) => `/u/${person.id}`}
  viewerId={me?.id} // undefined when signed out
  signInHref="/login"
  navigate={navigate} // react-router's: links change page without a reload
  onChange={() => qc.invalidateQueries({ queryKey: ["feed"] })} // after each change: refetch what shows it
  fetcher={(url, init) => api(url, init)} // optional: the app's request function, throwing its own error class
  displayName={(person) => person.name || t("unnamed")} // optional: the name shown for a person
>
```

Inside kipitidy's `TooltipProvider` and with its `Toaster` mounted (errors and confirmations are sonner toasts).

| Export | What |
|---|---|
| `FriendButton` `{person, relation, size?}` | add, accept/decline, cancel, or unfriend after a confirmation |
| `ConnectionsList` | the viewer's requests, friends and sent requests |
| `ProfileHeader` `{profile, meta?, actions?, headingLevel?}` | avatar, name (an `h2` unless `headingLevel` says), friend action, why the posts are hidden |
| `VisibilityPicker` `{value, onChange, of, legend?, disabled?, describe?}` | only me / friends / everyone, `describe="all"` to describe each option; saving is the app's |
| `KudosButton` `{path, kudos, kudoed}` | the item's kudos toggle, its owner's too; counts come from the app's item |
| `CommentsPanel` `{path, ownerId, id?, plain?, className?}` | the item's comments and a box to add one (Enter sends); `plain` drops the card and title for the app's own container, where a `className` height keeps the box below a scrolling thread |
| `useConnections`, `useProfile(id)`, `useAddFriend`, `useRemoveFriend`, `useKudos(path)`, `useComments(path)`, `usePostComment(path)`, `useDeleteComment(path)` | the hooks behind them; `socialKeys` for invalidating |
| `ApiError`, `useErrorMessage` | the app's error JSON (`{error, code, params}`) and its message: the `social` catalog's, else the app's `errors.<code>` |
| `Person`, `Profile`, `Connections`, `Comment`, `Counts`, `Visibility`, `Relation`, `MaxComment` | the JSON, generated from the Go structs |

A friendship change invalidates `socialKeys.all` (`["social"]`): every query of the package, and any of the app's own
under that prefix (a profile's items under `["social", ...]`), refetches; other queries are the app's to refetch in
`onChange`. A comment refetches the item's comments; kudos refetch nothing of the package's.

`fetcher` gets the full URL (`apiBase` included); without it, the package fetches with the session cookie and throws
its `ApiError`. Either way it reads a failed request by its `status`, `code` and `params`, so the app's error class
works in place of `ApiError`, and its own `retry` and error checks see a single class.

`path` is the item's API path, as mounted with `MountItems`: `"/api/hikes/" + hike.id`. To reword a string, add the
same key to the `social` namespace after the package's bundle.

Development, in `web/social/`: `pnpm install`, then `pnpm typecheck`, `pnpm lint`, `pnpm test`, `pnpm build`.
`pnpm types` regenerates `src/types.gen.ts` from the Go structs (tygo); CI fails when it is stale (`pnpm types:check`).

Releases: a PR titled `chore(release): social-ui X.Y.Z` bumping `version` in `web/social/package.json`; merging it
tags `social-ui/vX.Y.Z` (next to the Go module's `social/vX.Y.Z`), publishes to npm and creates the GitHub release
(`.github/workflows/release-social-ui.yml`).

## Development

`make test`, `make cover` (race detector, coverage floors), `make lint` (golangci-lint, pinned; oxlint, tsc and vitest
for the app), `make e2e` (Playwright in Docker), each for the server and the `social` module. `make docker` builds the
image.

## License

[MIT](LICENSE)
