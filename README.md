<p align="center"><img src="logo.svg" alt="" width="96"></p>

<h1 align="center">kipitid</h1>

<p align="center">
  <b>One account for every kipit-labs app.</b><br>
  Sign in once, and keep the same friends from one app to the next.
</p>

<p align="center">
  <a href="https://kipit-labs.github.io/kipitid/">Website</a> ·
  <a href="https://kipit-labs.github.io/kipitid/demo/">Demo</a> ·
  <a href="docs/design.md">Design</a>
</p>

kipitid is an OpenID Connect provider that holds what the apps of one deployment share: who people are and who their
friends are. Each app keeps its own data.

- **Accounts**: invites, passkeys, authenticator apps (TOTP) with recovery codes, password resets, sign-in through
  outside providers, sessions, bans, groups and an audit log.
- **The kipit apps** (kipitrek, kipitfit, kipitchat, kipitshare and kipitspend) sign in with it and follow its people.
  Friends made in one app are friends in the others that have them. [kipitiny](https://github.com/kipit-labs/kipitiny)
  installs kipitid and links the apps to it.
- **Any other app** that speaks OpenID Connect can sign in with it too: [docs/apps.md](docs/apps.md) has the settings
  for Immich, Jellyfin, Forgejo and Grafana.

[docs/design.md](docs/design.md) explains the choices; what comes next is in the
[issues](https://github.com/kipit-labs/kipitid/issues).

## Screenshots

<table>
  <tr>
    <td width="25%"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/signin-dark.png">
  <img alt="The sign-in page: email and password, a passkey button, and buttons to continue with Authentik or Google" src="docs/screenshots/signin-light.png">
</picture></td>
    <td width="25%"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/security-dark.png">
  <img alt="The account page: a passkey, the authenticator app turned on with 10 recovery codes left, and the devices signed in, each with a sign-out button" src="docs/screenshots/security-light.png">
</picture></td>
    <td width="25%"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/users-dark.png">
  <img alt="The admin's people: each account with its email, the admin and 2FA badges, and one banned with its reason" src="docs/screenshots/users-light.png">
</picture></td>
    <td width="25%"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/audit-dark.png">
  <img alt="The audit log: sign-ins with how they passed, failed sign-ins, a ban, an invite and providers added, each with its time, IP address and device" src="docs/screenshots/audit-light.png">
</picture></td>
  </tr>
  <tr>
    <td align="center"><sub>Password, passkey or a provider</sub></td>
    <td align="center"><sub>Passkeys, authenticator app, sessions</sub></td>
    <td align="center"><sub>People, with their second factor and bans</sub></td>
    <td align="center"><sub>Every security event, audited</sub></td>
  </tr>
</table>

## The server

One Go binary with the React app embedded, on SQLite. Clean architecture: `internal/domain` (entities, ports, errors),
`accounts` (every rule of accounts and admin, a module of its own) with `internal/usecase/auth` (providers,
branding, app groups), `internal/usecase/provider` (the OpenID Connect rules),
`internal/infrastructure` (SQLite with bun and goose migrations, age), `internal/delivery/http` (routes,
cookies, CSRF, rate limits), `internal/delivery/oidc` (the protocol, zitadel's `op`), wired in `cmd/kipitid`; the app
is `web/app/`. The website is `web/app/site/`: `pnpm pages` builds it, and main publishes it.
Its [demo](https://kipit-labs.github.io/kipitid/demo/) is this same server built for WebAssembly (`make demo`), running in
the visitor's tab on an in-memory database with made-up people (`web/app/src/demo`): nothing leaves the browser, and a
reload starts it over. `make e2e-demo` checks it.

### Quick start

```sh
docker compose up --build          # kipitid on :8080, Mailpit on :8025 catching its email
docker compose logs kipitid        # the setup token, to create the admin account
```

Open http://localhost:8080, create the admin with the setup token, then invite people from Access › People. Without
Docker: `make dev-mail`, `make dev-api` and `make dev-web` (Vite on :5173, setup token `dev-setup-token`).

The image is `ghcr.io/kipit-labs/kipitid`, distroless, running as a non-root user with its database in `/data`.

### Configuration

| Variable | Default | What |
|---|---|---|
| `KIPITID_ADDR` | `:8080` | listen address |
| `KIPITID_DATA_DIR` | `/data` | the SQLite database (`kipitid.db`) and the key signing known-device cookies (`device.key`); a local disk, never NFS/SMB |
| `KIPITID_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `KIPITID_APP_URL` | `http://localhost:<port>` | the public URL, in the links kipitid hands out; its host is the passkeys' relying party ID and its origin the only one they answer: at an IP address, passkeys are off (logged at start). Passkeys are bound to it: changing the host strands them |
| `KIPITID_SETUP_TOKEN` | random, logged | the token that creates the first admin; one set here is never logged |
| `KIPITID_REGISTRATION_ENABLED` | `false` | `true` lets anyone sign up; off, only invites let people in. With email on, a sign-up gets a link by email and the account exists once it is opened, its email verified. Before opening a world to strangers, update every app to a version that knows blocks: an older one goes on showing two blocked people each other's public posts |
| `KIPITID_PASSWORDS` | `true` | `false` makes kipitid passkey-only: accounts are made with a passkey (which brings recovery codes), sign in with one, and a lost one comes back with the reset link (*Lost your passkey?*); password sign-in, change and reset answer `passwords_off`. Passwords already set are kept, unused. Needs passkeys (`KIPITID_APP_URL` on a host name): kipitid refuses to start without them. Changes confirmed by a password take a second factor passed in the last 15 minutes |
| `KIPITID_AUDIT_RETENTION_DAYS` | `365` | how many days the audit log is kept; older events are deleted for good, once a day, but each account's last sign-in. `0` keeps it for ever |
| `KIPITID_ADMIN_MFA` | `true` | `false` lets admins without a second factor use the admin pages, and be admins in the apps; admins with one still pass it ([second factors](#second-factors)). Logged at start. Weaker: the password of an admin without one is then all an attacker needs |
| `KIPITID_COOKIE_SECURE` | `true` when `KIPITID_APP_URL` is `https://` | Secure `__Host-` cookies and HSTS |
| `KIPITID_REAL_IP_HEADER` | | the header a reverse proxy puts the client IP in; `X-Forwarded-For` recommended (see below) |
| `KIPITID_TRUSTED_PROXIES` | | IPs or CIDRs allowed to set that header, comma separated; required with it |
| `KIPITID_SMTP_HOST` | | the mail server; empty turns email off and admins copy the links by hand |
| `KIPITID_SMTP_PORT` | `587` | 465 is implicit TLS, others require STARTTLS |
| `KIPITID_SMTP_INSECURE` | `false` | `true` sends in the clear to a server without STARTTLS; never needed on localhost |
| `KIPITID_SMTP_USERNAME`, `KIPITID_SMTP_PASSWORD` | | sent only over TLS, or to localhost |
| `KIPITID_SMTP_FROM` | | the sender, e.g. `kipitid <id@example.com>`; required with a host |
| `KIPITID_S3_ENDPOINT` | | an S3-compatible server (RustFS, MinIO, R2, AWS…), e.g. `http://rustfs:9000`: people can then have a [picture](#pictures). Empty turns pictures off |
| `KIPITID_S3_BUCKET`, `KIPITID_S3_REGION` | `kipitid`, `us-east-1` | the bucket, which kipitid doesn't create; keep it private |
| `KIPITID_S3_ACCESS_KEY_ID`, `KIPITID_S3_SECRET_ACCESS_KEY` | | required with an endpoint; they need to put, get and delete objects under `pictures/`, nothing else |
| `KIPITID_CLIENTS` | | the apps signing in through kipitid, JSON (see [Apps](#apps-openid-connect)); admins can add more in the panel |
| `KIPITID_SECRET_KEY` | | an age secret key (`AGE-SECRET-KEY-1…`, uppercase as age prints it), or the same key's 32 bytes as 64 hex characters (all lowercase or all uppercase, e.g. `openssl rand -hex 32`); both forms are one key, so either replaces the other. Wrong lengths, other characters, mixed case and all zeros stop kipitid at start. It seals the token signing keys and the authenticator apps' secrets in the database; required with clients and turns OpenID Connect on (without it, no app signs in through kipitid), for authenticator apps (without it only passkeys are second factors) and for [sign-in providers](#sign-in-providers) (their client secrets). Keep it: a lost key strands them |
| `KIPITID_PROVISION_SECRET` | | at least 32 characters (`openssl rand -hex 32`), with `KIPITID_SECRET_KEY`: turns on the [provision API](#provisioning-apps), by which kipitiny links its apps to kipitid. Unset, its routes answer 404 |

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
- **Sign-ups:** 10 an hour per network, with or without mail (`too_many_attempts`): only the sign-ups made count;
  a refused one (a typo, or without mail a taken username) uses no slot, its failure counting as a sign-in's.
- The email counts start over after its last sign-in, reset or password change; each lock refusal is audited (`locked`).
- Forgot-password answers 204 at once and sends in the background, so neither its timing nor a mail error tells
  whether the account exists. Reset and invite links carry their token in the fragment (`#token=`), which never
  reaches a server log or a `Referer`, and the app removes it from the address bar.
- Sessions end after 30 days, or 7 days unused. Invites stop working once their maker is no longer an admin.

### Second factors

- **Authenticator app (TOTP, RFC 6238):** SHA-1, 6 digits, 30-second steps, one step of drift either way; each code
  works once. Turning it on takes the password, then a code from the app (scanned from a QR code or typed as a key),
  and shows 10 recovery codes once (`xxxx-xxxx-xxxx-xxxx`, about 80 bits, only their SHA-256 kept, each working once). Turning it off takes a
  code (or a recovery code) or the password. New recovery codes: turn the app off and on again. The app's secret is
  stored sealed with `KIPITID_SECRET_KEY` (age), so a database backup alone gives no codes away. **Without that key,
  authenticator apps are off** (`totp_needs_key`), and passkeys are the only second factor; with a key that no longer
  opens a secret (lost or changed), its codes stop working (logged) while recovery codes still sign in.
- **Passkeys (WebAuthn):** several per account, each named; adding or removing one takes the password. The device
  must check who holds it (user verification), so a passkey signs in alone (discoverable, no email typed) and also
  passes as the second step. A passkey added to an account with no recovery codes brings 10, shown once, as the
  authenticator app's (the same format, hashing and locks), so a lost passkey can be got over. Recovery codes last
  while the account has a second factor: turning the app off keeps them for its passkeys, removing the last passkey
  with the app off ends them.
- **Lost passkey:** the reset link (*Forgot your password?*, or an admin's) can add a passkey instead of a new
  password. It is the first step only, as for a password: an account with a second factor gives a code too (the
  app's or a recovery code, counted as at the second step), and without one left it answers `403
  recovery_needs_admin`. The new passkey signs out every other session, signs in, and is audited
  (`passkey_recovered`).
- **Lost everything** (passkeys and recovery codes): an admin emails a **recovery link** (the people page's menu,
  step-up as every admin action, audited `recovery_link`). It goes to the account's address alone, never to the
  admin, so another admin may get one; it works once, for 24 hours. Opened, it removes the account's passkeys,
  authenticator app and recovery codes (`second_factors_removed`), then adds a passkey or sets a new password, with
  no code asked. Without email (`400 recovery_needs_email`), or for the last admin, the server prints one:
  `kipitid recovery-link <email>` (`docker compose exec kipitid /kipitid recovery-link ana@example.com`). Whoever has
  a shell there owns the database anyway.
- **Changing the second factors** (adding, renaming or removing one, turning the app off with the password) takes,
  once the account has one, a second factor passed within the last 15 minutes too (`step_up_required`, then
  `POST /api/me/mfa`), so a stolen session and password can't swap one in. The first factor added signs out the other
  sessions, as a new password does; it counts as passed in this session.
- **Second step:** a right password on an account with a second factor answers `202 {mfa: [...]}` and no session:
  what can finish it, `totp` (when the server can check the app's codes), `recovery` (while recovery codes are left)
  and `passkey` (when passkeys are on); with none, `403 mfa_unavailable`. The sign-in waits 5 minutes for the second
  factor, in an HttpOnly `kipitid_mfa` cookie (so it is bound to that browser), one per account at a time. Wrong codes count like wrong passwords: 5 in 15 minutes from one network lock the second step of
  that account there, and 20 in an hour from anywhere lock it for every browser but the account's known devices
  (`mfa_locked`), so whoever has the password can't lock the owner out; a new password (changed or reset) doesn't
  clear them. Every enrolment, rename, removal, use of a recovery code, failure, step-up, right password waiting for
  its second factor (`sign_in_pending`) and copied passkey refused (`passkey_cloned`) is audited.
- **Sessions remember how they signed in** (RFC 8176 `amr`): `pwd`, then `otp` (app or recovery code) or `hwk` / `swk`
  (a passkey kept on one device / synced), and `mfa` once a second factor passed, with the time it last did.
- **Admins:** the `/api/admin/*` routes answer `403 mfa_setup_required` to an admin without a second factor, and
  `403 step_up_required` when theirs last passed more than 15 minutes ago: `POST /api/me/mfa` passes it again. The app
  asks for both on the admin pages; the setup ends there, so the first admin adds a second factor first.
  `KIPITID_ADMIN_MFA=false` lets in admins without a second factor; those with one still pass it, within the same 15
  minutes. It is a setting of the server's only, so a stolen admin session can't turn it off. In the apps, **both
  settings count, the stricter wins**: kipitid's says whether an admin without a second factor is an admin for the
  apps at all, the app's own (`accounts.Options.AdminMFAOptional`) whether its admin pages take one.

#### New account's passkey

On a passkey-only server (`KIPITID_PASSWORDS=false`), setup, sign-up (or its emailed link) and an invite make the
account with a passkey instead of a password: the browser first asks `POST /api/auth/new-account/options`, makes the
passkey, then sends `{ceremony, passkeyName, credential}` in place of `password`. The account takes the ID the passkey
holds; it comes signed in with a second factor passed (`amr` `hwk`/`swk` and `mfa`), and its `recoveryCodes`, shown
once. A password there answers `403 passwords_off`; a refused passkey `passkey_refused`, leaving an emailed link to try
again. Passkeys work this way with passwords on too.

### Branding

System › Branding names the server and picks its theme, starting from a preset (Nord, Forest, Paper…) or from
scratch; each field left empty is kipitid's own. The whole UI shows the theme while it is edited, until it is saved or
the page left. Every page has the saved one (from `/api/auth/state`, signed in or not), and the emails have the name.

- **Name:** up to 40 characters, on one line. It replaces `kipitid` on every page, in the tab title and in the
  emails' subject and body (the sender's display name stays `KIPITID_SMTP_FROM`'s).
- **Logo:** a PNG or JPEG of at most 256 KB and 1024×1024 pixels, never an SVG. The server decodes it, shrinks it to
  512 pixels a side at most and encodes it again as a PNG, which drops its metadata and anything that only looked
  like an image; that PNG is all it keeps and serves.
- **Accents:** a `#rrggbb` colour for the light theme and one for the dark, for buttons, links and focus rings. Each
  must reach WCAG AA (4.5:1) in its theme: the light one against white (the page, and the buttons' text), the dark one
  against `#171717` (the cards; the page and the buttons' text are darker). One colour can't do both themes, so each
  applies to its own only: a theme without one keeps kipitid's rose. A colour goes into the page as a checked value,
  never as CSS.
- **Tint:** a `#rrggbb` colour mixed lightly into backgrounds, surfaces and borders, in both themes.
- **Corners** (`radius`: `none`, `small`, `medium`, `large`, `full`), **font** (`geist`, `system`, `serif`, `mono`)
  and **density** (`comfortable`, `compact`): one of the choices each, refused otherwise (`invalid_theme`).
- Every change is audited (`branding_changed`).

### Shared theme

"Use this server's theme", on each kipit app in Sign-in › Manage apps, has that app take the theme above: accents, tint, corners,
font and density, never the name or the logo, so people can still tell the apps apart. It is off until an admin turns it
on, works for the apps of `KIPITID_CLIENTS` too, and is audited (`client_updated`). A change reaches the app within
5 minutes, its next [sync](#syncing-people-friendships-and-blocks). An app whose version doesn't read the theme shows no
change, and an app with a theme of its own keeps it.

### Apps using each other

A kipit app may ask another for something as a person signed in to it, once an admin lets it: "Use other apps", on each
kipit app in Sign-in › Manage apps, says for each of the others *Nothing*, *See*, *See and change* or *Everything*. It is *Nothing* until an admin
says otherwise, works for the apps of `KIPITID_CLIENTS` too (one taken out of it and put back finds what it had), and is audited (`client_updated`). The app then does no more
there than the person could themselves, and only until that sign-in at kipitid ends.
[Passes](#passes) say how.

**What you trust it with:** whoever takes over an app's server can act, in the apps you let it use, as the people signed
in to it at that time. Give each app only what it needs. *Everything* is for kipitworld alone, which shows the other apps in
one: it may then do there all the person could, but for their account (signing in, second factors, sessions, leaving) and the
admin pages, in the apps that take it.

### Pictures

With `KIPITID_S3_ENDPOINT` set, people add, change and remove a picture on their account page, and every app shows it.
Without it nobody is offered one, and everyone has the avatar generated from their id.

- **What is kept**: never the file sent. The browser cuts the photo to its middle square and shrinks it; kipitid takes a
  PNG or JPEG of at most 1 MB and 1024×1024 pixels, checked before it decodes the image, and encodes it again as a JPEG
  of 256×256 pixels at most. That drops the metadata, such as where the photo was taken.
- **Who sees it**: like the name, everyone signed in to an app of the world, whatever the visibility, someone blocked
  included. Kipit apps serve it themselves, to signed-in people only. An `oidc` app allowed the `profile` scope gets a
  secret address in the `picture` claim, new with each picture, which opens for whoever has it. Nobody gets an address
  in the bucket.
- **Deleting**: a picture replaced or removed, or whose account is deleted, stops being served at once and leaves the
  bucket within a minute, or once the bucket answers again. A browser or an app that loaded it may keep its copy;
  a browser asks for the secret address again after a minute.
- **Moderating**: an admin sees people's pictures on the *People* page, and can remove one from the person's details
  (audited, `picture_removed`): the secret address stops with it. They aren't told, and can add another; ban who
  shouldn't.
- **Turning it off later** (no endpoint): the generated avatars come back everywhere. The pictures stay in the bucket;
  empty it yourself. The database's backup doesn't hold them.

### Sign-in providers

People can sign in to kipitid through an OpenID Connect provider (Google, Authentik, Pocket ID…), kipitid being its
client. An admin adds one on the admin pages (*Providers*), picking Google, Microsoft Entra ID, Authentik, Keycloak
(each with a step-by-step guide to registering kipitid there) or any other: a name for its button, the issuer URL
(`https://`, or `http://` on localhost), the client ID and secret it gave kipitid (registered there with the redirect
URI `<KIPITID_APP_URL>/api/auth/external/callback`), and what it does for someone no account is linked to:

- **Link only** (default): they are refused (`external_not_linked`). They need an account, made by an invite or a
  sign-up, and link the provider from their account page. An invite can be accepted with a provider instead of a
  password.
- **Create accounts**: their first sign-in makes them an account, from the email the provider says is verified
  (`email_verified`), optionally only for listed email domains. Never by linking to an existing account with that
  email (`external_email_taken`): its owner signs in and links the provider instead. The account takes the
  provider's `preferred_username` as its [username](#api) when it is a valid one no account has had. **The email domains are what
  keeps strangers out**: with none listed, anyone the provider signs in gets an account (fine for a family's own
  Authentik, not for Google). List the domains you own, or keep the provider link-only.

How it holds:

- An identity is the provider's (issuer, subject), linked to one account. Its email is shown, never trusted.
- The flow is the code flow with PKCE `S256`, `state` and `nonce` (go-oidc and `golang.org/x/oauth2`), the ID token
  checked (signature, issuer, audience, expiry, nonce) and the response's `iss` checked when the provider says it
  sends one (RFC 9207). The state is bound to the browser that started it by an HttpOnly cookie (`kipitid_external`,
  `__Host-` over HTTPS) and works once, for 10 minutes. The page to come back to is a path on kipitid only: no
  scheme, `//`, `\` or control character.
- The client secret is sealed with `KIPITID_SECRET_KEY`: without the key, adding a provider answers
  `providers_need_key`. Removing a provider leaves its identities, dormant (adding the same issuer again wakes them),
  and is refused when an account would be left with no way to sign in (`provider_in_use`). For a provider that can't
  be trusted for now, an admin turns its **sign-in off** instead: no sign-in, link, invite or confirm through it starts
  or ends (`provider_sign_in_off`), its button goes, and its identities stay linked until it is turned back on.
- **Linking** takes the signed-in session, the password (or, without one, [a confirm](#confirming-without-a-password))
  and, when the account has a second
  factor, one passed within 15 minutes (`step_up_required`), as changing a second factor does; the session must still
  be signed in when the provider sends the browser back. Unlinking takes the same, and never the last way to sign in
  (`last_sign_in`): an account keeps a password, a passkey or another identity. It signs the account out everywhere
  else, so whoever was in through the identity is out.
- **A provider's sign-in is not kipitid's second factor:** the session's `amr` is `["ext"]`. An account with a second
  factor (every admin has one) still passes it after the provider (`["ext","otp","mfa"]`), so an admin's rights never
  come from a provider alone.
- An app's `prompt=login` or `max_age` that the browser's session doesn't meet sends it to the provider with
  `prompt=login` and `max_age=0` (kipitid decides, from the app's request, never the browser), and the provider's
  `auth_time` must be no older than the start of the flow (a minute of clock skew): `external_not_fresh` otherwise.
  Without them, the session counts from the provider's `auth_time`; a provider that doesn't send one counts as
  signed in 30 days ago, so no app's `max_age` takes it for recent.
- Starting a sign-in counts against the network like a passkey ceremony; every provider added or removed, sign-in
  through one turned off or on, identity linked or unlinked, sign-in through a provider (`sign_in`, detail `ext <provider>`) and refusal
  (`external_refused`, detail `<provider>: <code>`) is audited.
- An account made by a provider has no password: it signs in with the provider. *Forgot your password?* (or an
  admin's password link) gives it one; that email says which providers the account signs in with, and the account
  page lists them, so a password nobody asked for doesn't go unseen.

#### Confirming without a password

What takes the password (linking, unlinking, adding a passkey or an authenticator app, setting a password, deleting
the account) takes, from an account without one, a confirm instead: a fresh sign-in (`prompt=login`, checked
`auth_time`) at one of the account's own identities, recorded on the session and good for 15 minutes
(`confirm_required` otherwise). The step-up card offers *Confirm with <provider>*; signing in there as someone else
is `external_not_yours`. It is audited as `step_up`, detail `ext <provider>`. It never touches the password lock.

### API

JSON over `/api`, signed in by the `kipitid_session` cookie (`__Host-kipitid_session` over HTTPS; HttpOnly,
SameSite=Lax; only its SHA-256 is stored).
Changes need `Content-Type: application/json` and are refused from another site (`Origin`, `Sec-Fetch-Site`). Errors
are `{error, code, params?}`; every `code` has an `en` and `fr` translation in `web/app/src/locales`.

| Route | Who | Answer |
|---|---|---|
| `GET /api/health` | anyone | 204 |
| `GET /api/auth/state` | anyone | `{setupRequired, registrationOpen, emailEnabled, passkeys, passwordsOff?, world, branding, pictures, mfa?, providers?, user?}`: `branding`, the instance's [branding](#branding); `passkeys` when they work here; `passwordsOff` on a passkey-only server; `world` when a `kipit` client is configured (the account page shows unit and visibility only then); `pictures` when people can have [one](#pictures); `mfa`, the methods a sign-in from this browser waits for; `providers`, `[{id, name}]` to sign in with |
| `POST /api/auth/setup` | anyone, once | `{setupToken, email, name, username, password}` → the admin, signed in. Or, instead of `password`, a [new account's passkey](#new-accounts-passkey), and the user comes with `recoveryCodes` (shown once) |
| `POST /api/auth/new-account/options` | anyone | `{label, name}` → `{ceremony, options}`: a ceremony making a passkey for the account the next request makes (setup, sign-up, its emailed link, an invite); `label` is how the device lists it (the email; the name, else `kipitid`, when empty) |
| `POST /api/auth/login` | anyone | `{email, password}` → the user, signed in, or `202 {mfa}`: the [second step](#second-factors); locks under [sign-in protection](#sign-in-protection) |
| `POST /api/auth/mfa` | the browser on its second step | `{code}` or `{ceremony, credential}` → the user, signed in |
| `POST /api/auth/mfa/options` | the browser on its second step | `{}` → `{ceremony, options}`: a passkey ceremony for the account's passkeys |
| `POST /api/auth/passkey/options` | anyone | `{}` → `{ceremony, options}`: a ceremony for any passkey of this site |
| `POST /api/auth/passkey` | anyone | `{ceremony, credential}` → the user, signed in |
| `POST /api/auth/register` | anyone, when registration is on | `{email, name, username, password}` (or a [new account's passkey](#new-accounts-passkey)) → the user, signed in. With email on, `202 {verify: true}` whatever the address instead (no password when passwords are off: the link makes the passkey): a link to `/verify-email#token=` goes out, in the page's `language` or else the browser's (`Accept-Language`), in English when there are no emails in it (it works once, for a day; a new sign-up replaces it), or, to an address with an account, an email saying so; 5 per network per 15 minutes |
| `POST /api/auth/register/verify` | anyone with a link | `{token}` (and a [new account's passkey](#new-accounts-passkey) when passwords are off) → the user, signed in, its email verified; `invalid_signup` for a link used, replaced or expired |
| `POST /api/auth/logout` | anyone | 204; drops a sign-in waiting for its second step too |
| `POST /api/auth/password/forgot` | anyone, when email is on | `{email}` → 204, the same whether the account exists or not |
| `POST /api/auth/recover/options` | anyone with a reset link | `{token}` → `{ceremony, options, code, email?}`: a ceremony to add a passkey with the link; `code` says the account's second factor must pass too, `email` that it has no address yet, so `/recover` needs one |
| `POST /api/auth/recover` | anyone with a reset link | `{token, code, email?, ceremony, name, credential}` → the user (with `recoveryCodes`, shown once, when the account had none), signed in with the new passkey, every other session signed out; the recovery codes come when the account had none |
| `POST /api/auth/password/reset` | anyone with a link | `{token, password, email?}` → the user, signed in, every other session signed out; with a second factor `202 {mfa}`, and the new password is set (and the sessions signed out) once it passes. An account with no address (an app's, [after leaving kipitid](#leaving-kipitid)) gives one in `email`: `email_required` without, and the link stays good |
| `POST /api/invites/preview` | anyone with a link | `{token}` → `{email}`: whom the invite is for, shown before the account is made; `invalid_invite` for any invite it can't accept (unknown, used, expired, revoked), `email_taken` once the email has an account. A wrong token counts as a failed sign-in for the network ([sign-in protection](#sign-in-protection)); each opening is audited (`invite_opened`) |
| `POST /api/invites/accept` | anyone with a link | `{token, name, username, password}` (or a [new account's passkey](#new-accounts-passkey)) → the user, signed in; `username_taken` leaves the invite to try another |
| `POST /api/auth/external/{id}/start` | anyone | `{page}` → `{url}`: the provider's page to send the browser to; back on `page` (a path, `/` by default) once done. When `page` resumes an app's request (`?authRequest=`) wanting a more recent sign-in than the browser's session, the provider is asked again |
| `POST /api/auth/external/{id}/invite` | anyone with a link | `{token, name, username}` → `{url}`: accepts the invite with the provider instead of a password |
| `GET /api/auth/external/callback` | the browser back from the provider | 303: signed in, to `page` (or on to the app's request); to `page` with the cookie of the [second step](#second-factors) when the account has a second factor; to `page?external_error=<code>` when refused |
| `GET` / `PATCH /api/me` | signed in | the user (`emailVerifiedAt` once the email is verified, `username` once picked); `{name?, language?, unit?, visibility?}` |
| `GET /api/me/picture?v={picture}` | signed in | their [picture](#pictures) of that version (the user's `picture`), a JPEG |
| `PUT` / `DELETE /api/me/picture` | signed in | an image file as the body → the user, with a new `picture`: `invalid_picture`, `picture_too_large`, `pictures_off`; removes it |
| `GET /api/pictures/{token}` | anyone with the address | the picture the `picture` claim names |
| `DELETE /api/me` | signed in | `{password}` → 204; never the last admin |
| `PUT /api/me/password` | signed in | `{currentPassword, password}` → 204, the other sessions signed out |
| `PUT /api/me/username` | signed in | `{username}` → the user. Every new account is made with one (setup, sign-up, invite); accounts from before pick theirs here. 3 to 32 lowercase ASCII letters, digits, `.`, `-`, `_`, a letter or digit at each end, no two punctuation marks in a row; typed upper case is folded (`invalid_username`). A short list (`admin`, `root`, `kipitid`, `support`…) is `username_reserved`. A name stays with the account that held it, after a rename or its deletion too: `username_taken` for anyone else. Audited (`username_changed`, old → new) |
| `PUT /api/me/email` | signed in | `{email, password}` (no password when the account has none: confirmed at a provider or by its second factor lately, which an account with one always needs) → with email on `202 {verify: true}`: a link to `/confirm-email#token=` goes to the new address and nothing changes until it is opened (it works once, for an hour; asking again, a restart, or ending the account's other sessions drops it). With email off, the user, changed at once, `emailVerifiedAt` gone. `email_taken` once the password passed; each email sent or address found taken counts against the network, 5 per 15 minutes with the other emails. Audited (`email_changed`, old → new) |
| `POST /api/me/email/confirm` | signed in to the account that asked, when email is on | `{token}` → the user, its new email verified; the old address is told, and reset links sent there stop working. `invalid_email_change` for any other link or account |
| `GET /api/me/sessions` | signed in | `[{id, userAgent, ip, createdAt, lastUsedAt, current}]` |
| `DELETE /api/me/sessions` | signed in | 204: signs out every other session, and the apps sign the user out of every app session made before it (`user.sessions_revoked`), even with no other kipitid session left |
| `GET /api/me/apps` | signed in | `[{id, name, scopes, grantedAt, skipsConsent}]`: the apps allowed, newest first |
| `DELETE /api/me/apps/{id}` | signed in | 204: removes the grant, so the app's next sign-in asks again |
| `GET /api/me/back/{id}` | signed in | `{name, url}`: the way back to app `id` from the account page, `url` the first of its `postLogoutRedirectURIs`; `404 not_found` for an app that isn't one, has none, or is `restricted` to groups the user isn't in |
| `GET /api/me/open-apps` | signed in | `[{id, name, url, logo?}]`, by name: the [Apps page](#the-apps-page)'s, those the user may sign in to that have a page to open |
| `GET /api/me/open-apps/{id}/logo` | signed in | the logo an admin gave the app, `image/png`; kept for good by browsers at `?v=<logo>`; `404 no_logo` without one, or for an app the user may not sign in to |
| `DELETE /api/me/sessions/{id}` | signed in | 204: signs out one, not the current |
| `GET /api/me/mfa` | signed in | `{totp, recoveryCodes, passkeys: [{id, name, synced, createdAt, lastUsedAt?}]}` (`recoveryCodes`: how many are left) |
| `POST /api/me/mfa` | signed in | `{code}` or `{ceremony, credential}` → 204: the step-up admin actions and factor changes need |
| `POST /api/me/mfa/options` | signed in | `{}` → `{ceremony, options}` for the step-up |
| `POST /api/me/totp` | signed in | `{password}` → `{secret, uri}`: the app's key and its `otpauth://` URI, for 10 minutes |
| `PUT /api/me/totp` | signed in | `{code}` → `{recoveryCodes}`, shown once |
| `DELETE /api/me/totp` | signed in | `{code}` or `{password}` → 204 |
| `POST /api/me/passkeys/options` | signed in | `{password}` → `{ceremony, options}` to create a passkey |
| `POST /api/me/passkeys` | signed in | `{ceremony, name, credential}` → 201, the passkey, with `recoveryCodes` (shown once) when the account had none |
| `PATCH /api/me/passkeys/{id}` | signed in | `{name}` → 204 |
| `DELETE /api/me/passkeys/{id}` | signed in | `{password}` → 204 |
| `GET /api/me/identities` | signed in | `{password, identities: [{id, issuer, provider, email, createdAt, lastUsedAt?}]}`: whether the account has a password, and its linked identities |
| `POST /api/me/identities` | signed in | `{provider, password}` → `{url}`: links the identity the browser signs in with there, back on `/` |
| `POST /api/me/confirm` | signed in | `{provider}` → `{url}`: a [confirm](#confirming-without-a-password) at the provider, which sends the browser back to `/` |
| `DELETE /api/me/identities/{id}` | signed in | `{password}` → 204; never the last way to sign in |
| `GET /api/admin/users` | admin | every user, with groups, ban, `mfa` (has a second factor), `atProvider` (an app's account signed in by its home provider: its second factor is there), `pending` (no password, passkey or provider yet: it needs a link from an admin), `bannedAtProvider` (banned by kipitid, apart from the app's own ban in `bannedAt`) and `lastSignInAt` (from the audit log; absent if never) |
| `POST /api/admin/users/{id}/recovery-link` | admin | `{}` → 204: a recovery link, valid 24 h, emailed to the user alone (admins too, not banned users); without email `400 recovery_needs_email`. `403 at_provider` for an app's account its home provider signs in: its second factor is there |
| `POST /api/admin/users/{id}/password-link` | admin | `{}` → `{link?, emailSent}`: a link valid 24 h, emailed to the user when email is on and they have an address (and then not returned); not for admins or banned users, nor (`403 at_provider`) for an app's account its home provider signs in: its password is there |
| `PUT` / `DELETE /api/admin/users/{id}/ban` | admin | `{reason}` → 204: bans and signs out everywhere / lifts it |
| `DELETE /api/admin/users/{id}` | admin | 204: deletes the account through the app's `Repo.DeleteUser`, as `DELETE /api/me` does (`account_deleted`, the admin as actor); `self` for the admin's own, `last_admin` for the last admin. In an app connected to kipitid, an account kipitid signs in leaves the app only, as on its own: it stays at kipitid, and may come back by signing in (ban it to keep it out) |
| `GET /api/admin/users/{id}/picture?v={picture}` | admin | their [picture](#pictures) of that version, a JPEG; `no_picture` |
| `DELETE /api/admin/users/{id}/picture` | admin | 204: removes it, in every app; they may add another. `no_picture` |
| `GET /api/admin/users/{id}/sessions` | admin | where the user is signed in, as `GET /api/me/sessions` (`current` always false); `self` for the admin's own |
| `DELETE /api/admin/users/{id}/sessions`, `DELETE …/sessions/{sid}` | admin | 204: signs the user out everywhere (`sessions_revoked` in the log) / of one browser (`session_revoked`, the admin as actor), without a ban: they may sign in again |
| `PUT /api/admin/branding` | admin | `{name, accent, accentDark, tint, radius, font, density}` → the [branding](#branding) saved (the logo stays); `invalid_brand_name`, `invalid_accent`, `accent_unreadable`, `invalid_theme` |
| `PUT /api/admin/branding/logo` | admin | the image file as the body → the branding, with `logo`, the new logo's hash; `invalid_logo` for anything but a PNG or JPEG, `logo_too_large` |
| `DELETE /api/admin/branding/logo` | admin | → the branding, back to kipitid's logo |
| `GET /api/branding/logo` | anyone | the logo, `image/png`; kept for good by browsers at `?v=<logo>` (the hash in the state), `no-cache` otherwise; `404 no_logo` without one |
| `GET /api/admin/groups` | admin | the groups an admin may put people in: `admin`, the shared groups, then each app's `<client>:<name>` for the names its client declares (`groups`) |
| `GET` / `POST /api/admin/shared-groups` | admin | the groups that belong to no app, `[{name, members, apps, createdAt}]` (`apps`: the names of those letting it in) / `{name}` → 204: written as a client's `id`, not `admin` (`invalid_shared_group`); `409 group_taken` |
| `DELETE /api/admin/shared-groups/{name}` | admin | 204: takes everyone out of it; `409 group_used` while an app lets it in |
| `GET` / `POST /api/admin/clients` | admin | the apps, `[{id, name, profile, url, redirectURIs, postLogoutRedirectURIs, groups, skipConsent, mfa, restricted, allowedGroups, public, poke, env, provisioned, noBlocks, theme, calls, logo?, secrets, createdAt?}]`, those of `KIPITID_CLIENTS` first (`env`, read-only but for `theme`, `calls` and `logo`; `calls` is `[{app, write}]`) / `{id, name, url, redirectURIs, postLogoutRedirectURIs, groups, skipConsent, mfa, restricted, allowedGroups, public}` → 201 `{client, secret}`: an `oidc` app, its secret shown this once (kipitid keeps its SHA-256); `public` is set here for good, and such an app has no secret (`""`, and `public_client` from `…/secret`). The same rules as `KIPITID_CLIENTS`; `client_taken` for an id in use, `oidc_off` without `KIPITID_SECRET_KEY` |
| `PUT` / `DELETE /api/admin/clients/{id}` | admin | an app of the panel: `{name, redirectURIs, …}` (all but the id) → the app / 204, deleted with its grants and sign-ins in progress; `env_client` for one of `KIPITID_CLIENTS` |
| `PUT /api/admin/clients/{id}/theme` | admin | `{on}` → 204: whether a `kipit` app, one of `KIPITID_CLIENTS` too, takes [this server's theme](#shared-theme); `400` for any other app |
| `PUT /api/admin/clients/{id}/calls/{app}` | admin | `{access}` (`none`, `read`, `write`, which reads too, or `full`) → 204: what a `kipit` app may do in another one ([passes](#passes)); `400 invalid_call` for itself or any other app |
| `PUT` / `DELETE /api/admin/clients/{id}/logo` | admin | the image file as the body → 204: the logo of any app, one of `KIPITID_CLIENTS` too, kept as the [instance's](#branding) is (`invalid_logo`, `logo_too_large`) / removes it |
| `POST /api/admin/clients/{id}/secret` | admin | `{}` → `{secret}`: a new secret, shown once; the last one keeps working until `DELETE /api/admin/clients/{id}/old-secret` (204) |
| `PUT` / `DELETE /api/admin/users/{id}/groups/{group}` | admin | 204: adds to or removes from one of those groups (`unknown_group` for another); an app's group it no longer declares can still be removed |
| `GET` / `POST /api/admin/invites` | admin | pending invites / `{email, send}` → the invite with `{link, emailSent, emailed}`, valid 7 days; accepting an `emailed` one verifies the email |
| `DELETE /api/admin/invites/{id}` | admin | 204 |
| `GET /api/admin/audit?kind=&email=&actor=&ip=&from=&to=&q=&before=` | admin | 100 security events, newest first, that match every filter given: `kind` a comma-separated list of kinds; `email`, `actor` whatever their case; `ip` its source, an IPv6 address's whole /64; `from`, `to` RFC 3339 times, both included; `q` text (100 characters at most) in the email, actor, detail, IP or user agent. `before` an event ID gives the page after it. A filter that can't be used is `400 invalid_filter` |
| `GET` / `POST /api/admin/providers` | admin | `[{id, name, issuer, clientId, policy, domains, signInOff, createdAt}]` / `{name, issuer, clientId, clientSecret, policy, domains}` → 201, the provider (the issuer's discovery must answer) |
| `DELETE /api/admin/providers/{id}` | admin | 204 |
| `PUT` / `DELETE /api/admin/providers/{id}/sign-in-off` | admin | 204: sign-in through the provider turned off / back on |

Every `admin` route also needs the admin's second factor within 15 minutes ([second factors](#second-factors)).
Passkey ceremonies and provider sign-ins starting count against the network (30 in 15 minutes), as the server keeps each in memory until it
ends. Admins are the members of the `admin` group, admin of kipitid and every app; an app's own groups
(`<client>:admin`, `<client>:editor`…) come with [OpenID Connect](#apps-openid-connect), from the names its client
declares. An admin can also make groups that belong to no app (`family`), on the admin pages' *Groups*, for
[`restricted`](#apps-openid-connect) apps to let in; they are in no token.

## Apps (OpenID Connect)

kipitid is an OpenID Connect provider for the apps listed in `KIPITID_CLIENTS`, those admins add in the panel
(`oidc` apps, on the admin pages' *Apps*: the client ID, name, redirect URIs, groups and switches; the secret is shown
once, and *New secret* keeps the old one working until *Retire the old secret*) and the kipit apps that
are [provisioned](#provisioning-apps) by kipitiny (listed there too, their poke URL editable): the authorization code flow with
PKCE, for confidential clients and public ones (no secret). It is on once `KIPITID_SECRET_KEY` is set. The issuer is
`KIPITID_APP_URL`; apps find everything else at
`<issuer>/.well-known/openid-configuration`. [docs/apps.md](docs/apps.md) connects Immich, Jellyfin, Forgejo and
Grafana.

```sh
kipitid secret-key                 # prints a new KIPITID_SECRET_KEY (or: age-keygen | grep AGE-SECRET-KEY)
kipitid secret-key --hex           # the same, as 64 hex characters (or: openssl rand -hex 32)
openssl rand -base64 32            # a client secret
```

```sh
KIPITID_APP_URL=https://id.example.com
KIPITID_SECRET_KEY=AGE-SECRET-KEY-1…
KIPITID_CLIENTS='[{"id": "kipitrek", "profile": "kipit", "secrets": ["…"],
  "redirectURIs": ["https://trek.example.com/api/auth/oidc/callback"],
  "postLogoutRedirectURIs": ["https://trek.example.com/"],
  "poke": "http://trek:8080/api/kipitid/poke"},
 {"id": "grafana", "profile": "oidc", "secrets": ["…"],
  "redirectURIs": ["https://grafana.example.com/login/generic_oauth"]}]'
```

| Field | What |
|---|---|
| `id` | the `client_id`: lowercase letters, digits, `-`, `_`; it names the app's groups (`<id>:<name>`) |
| `profile` | `kipit` (a first-party kipit app: the `kipit` scope, [`/api/v1`](#the-apps-sync-apiv1), `poke`) or `oidc` (any app: sign-in only); missing is `kipit`, with a warning at start, until 1.0, from which kipitid refuses to start without it |
| `secrets` | the client secret, at least 32 characters; two during a rotation (add the new one, switch the app, remove the old one); none for a `public` app |
| `redirectURIs` | where codes go, matched exactly: `https`, or `http` on localhost; a `public` app's may also be its own scheme, a reversed domain (`com.example.app:/callback`), and its loopback ones match on any port (RFC 8252) |
| `postLogoutRedirectURIs` | where signing out may send the browser back to, same rules |
| `name` | optional: what the consent screen and the account page call the app, up to 80 characters; the `id` when missing |
| `url` | optional: the page the app opens on from the [Apps page](#the-apps-page), `http` or `https`; the first web page of `postLogoutRedirectURIs` when missing |
| `skipConsent` | optional, `oidc` only: `true` records the grant at sign-in without the consent screen (logged at start); still listed on the account page and revocable, and the next sign-in records it again |
| `groups` | optional: the names of the app's groups, up to 20, as `id` is written: `["admin", "editor"]` lets admins put people in `<id>:admin` and `<id>:editor`, which the app sees in the `groups` claim |
| `restricted` | optional: `true` signs in only admins and members of one of the app's groups or of `allowedGroups`; anyone else gets a kipitid page saying they have no access (`/no-access`), from which they try again once let in or use another account, and the app nothing (`access_denied` with `prompt=none`), logged as `app_refused`. A `kipit` app's [sync](#the-apps-sync-apiv1) then holds only those people. Someone who loses access is signed out of a kipit app; any other keeps the sessions it made itself |
| `allowedGroups` | optional: the shared groups a `restricted` app lets in, up to 20 |
| `mfa` | optional: `true` gives the app codes only from a session that passed kipitid's second factor (`amr` holds `mfa`; a provider's sign-in alone doesn't count), for apps that don't check `acr` or `amr` themselves. A session without one goes to kipitid's second-factor page (`/second-factor`): a passkey or a code, or, for an account without a second factor, setting one up there; then on to the app. `prompt=none` hears `interaction_required` |
| `public` | optional, `oidc` only: `true` for an app that can't keep a secret (a phone's, or a single-page app): no `secrets`, it exchanges its code with `client_id` and the PKCE verifier alone (`token_endpoint_auth_method` `none`) |
| `poke` | optional, `kipit` only: where kipitid POSTs an empty body after each change of people ([sync](#the-apps-sync-apiv1)); `http` or `https`, on the project network or public. An app is poked at start, when it appears, and after each change |

A broken list stops kipitid at start. Unknown fields are refused, so a misspelled one doesn't silently drop a setting.

The app's side (kipitrek, kipitfit): issuer `https://id.example.com`, client id `kipitrek`, its secret, scopes
`openid profile email groups` (what the [`client` module](#the-client-module) asks for), and the redirect URI above.
Any other app (`oidc`) asks for the same.

The `kipit` scope adds one claim, `kipitid_unit`, for a `kipit` app that wants the unit at sign-in; it is dropped from
an `oidc` app's requests. The `client` module doesn't ask for it: the kipit apps get the unit through the
[sync](#the-apps-sync-apiv1), and another OpenID Connect provider may refuse a sign-in naming a scope it doesn't know
(RFC 6749's `invalid_scope`).

The profile decides what an app may do, and only the operator sets it: in `KIPITID_CLIENTS`, or through the provision
API; an app added in the panel is `oidc`. The kipit parts follow from the clients, those of both,
as they change: with at least one `kipit` client, `/api/v1` is served and discovery carries the `kipit` scope and
`kipitid_changes_endpoint`; with none, kipitid is a plain OpenID Connect provider, without either.

### The Apps page

Signed in, kipitid opens on the person's apps (`/`): a tile for each app they may sign in to, from `KIPITID_CLIENTS` and
the panel alike, with its logo, name and address. A `restricted` app shows only to those it lets in, so to every
admin. The account page is `/account`.

- **Where a tile goes:** the app's `url`, else the first `http(s)` one of its `postLogoutRedirectURIs`, which a kipit
  app linked by kipitiny always has. An app with neither has no tile.
- **Its logo:** the one an admin gives it in *Manage apps* (click the app's logo there), else a kipit app's own (known
  by its `id`, `kipitfit` or `kipitfit-2`, or its name), else the first letter of its name.

### Provisioning apps

kipitiny links the apps it runs to the kipitid on the same server, with nothing to copy: it holds
`KIPITID_PROVISION_SECRET` (whoever sets kipitid's environment could set `KIPITID_CLIENTS` as well, so it adds no
trust) and makes each app's client over the provision API, then gives the app its issuer, client ID and secret.

- `POST /api/provision/clients` with `Authorization: Bearer <KIPITID_PROVISION_SECRET>` and JSON `{profile, clientId,
  name, appUrl}` for a `kipit` app, or `{profile: "oidc", clientId, name, redirectURIs, postLogoutRedirectURIs}` for any
  other: `201 {clientId, clientSecret}`, the secret shown this once. `clientId` is a wish: taken (in `KIPITID_CLIENTS`
  or the panel), it gets `clientId-2`… up to `-20`, then `409 client_taken`.
- A `kipit` client's URLs all come from `appUrl` (`https://<host>`, or `http` on localhost, with no path:
  `400 invalid_app_url` otherwise): redirect URI `<appUrl>/api/auth/oidc/callback`, post-logout one `<appUrl>/`, poke
  `<appUrl>/api/kipitid/poke` (an admin can point it at an internal address in the panel).
- `restricted` and `allowedGroups` in that JSON say who may sign in (everyone without them; `400 unknown_shared_group`
  for a group that isn't there), and `PUT /api/provision/clients/{id}/access` with `{restricted, allowedGroups}` changes
  it, for a client the API made. `GET /api/provision/groups` lists the shared groups' names to pick from; making them
  and choosing who is in them is for kipitid's admins.
- `GET /api/provision/clients/{id}`: the app as the panel shows it (no secret), `404` once gone.
- `DELETE /api/provision/clients/{id}`: `204`, also when already gone; only a client the API made
  (`403 not_provisioned` for one of `KIPITID_CLIENTS` or the panel).

A wrong or missing secret is `401 provision_refused` and in the audit log; wrong secrets count against the address, 30
in 10 minutes, then `429`. Made or deleted, the client is `client_created` / `client_deleted` (actor `provisioner`,
detail `<id>: provisioned for <host>`); a kipit app is poked at once and turns the kipit parts on if it is the first,
deleting the last one turns them off. The panel lists provisioned apps with a *Provisioned* badge; an admin may change
or delete them there too.

- **Flow:** `response_type=code` only, with PKCE `S256` (required of every client, one with a secret too: an app that
  can't do PKCE can't sign in with kipitid), `state` and `nonce`; the secret goes as HTTP Basic or
  in the form, a `public` app sends its `client_id` alone. No implicit or hybrid flow, no `response_mode` but `query`. The authorization response carries `iss`
  (RFC 9207). Codes work once, for a minute; a code tried with a wrong secret or verifier is spent. `prompt=login` and
  `max_age` are honoured (a signed-in user signs in again, through the second step when the account has one), and `prompt=none` answers `login_required` (or
  `consent_required`, `interaction_required` for an `mfa` app, `access_denied` for a `restricted` one) instead of showing a page; `prompt=consent` shows the consent screen even with a grant. Only `grant_type=authorization_code` and
  `refresh_token` are served.
- **Sign-in:** a signed-out browser goes to kipitid's sign-in page, then back to the app; a signed-in one goes straight
  back. An `oidc` app first goes through the consent screen (`/consent`): it names the app and the host its code goes
  to, and lists what the app would know. Allowed, the grant (person, app, scopes) is kept, so the next sign-ins go
  straight back until the app asks for more scopes, says `prompt=consent`, or the person removes it under "Apps you
  allowed" on their account page; refused, the app hears `access_denied`. `kipit` apps have no consent screen. A banned user, or a session that ended, never completes a sign-in,
  nor gets tokens for a code given before: a code is refused (`invalid_grant`) once the kipitid session it was given
  under has ended (signed out, revoked from the sessions list or with the others, expired). Only a sign-out landing in
  the milliseconds between that check and the token response still gets tokens; an app applying that
  `user.sessions_revoked` before storing its session keeps one of that `sid` (a race, not something to aim at). A sign-in request belongs to the browser that started it (a
  `kipitid_oidc` cookie, `__Host-` over HTTPS, lasting 30 minutes): another browser opening its link gets nothing.
- **Tokens:** ID token and access token (a JWT) last 10 minutes, signed RS256. An ended kipitid session doesn't cut
  them short: APIs check an access token without asking kipitid, and one from a refresh token must outlive its
  session's expiry, so `userinfo` answers for those 10 minutes too (while the user may sign in). The ID token holds the claims, so `userinfo` is optional; it takes the access
  token in the `Authorization` header (or the form), never in the URL. Both tokens are typed `JWT` (op can't set
  RFC 9068's `at+jwt`): an API taking access tokens must check `aud` and `client_id`, and an app reading an ID token
  checks `aud`, `azp` and `nonce`, which access tokens lack.
- **Refresh tokens:** an `oidc` app asking for `offline_access` (the consent screen says "Stay connected when you're
  away") gets a refresh token with its code; `kipit` apps keep their own sessions and get none. Each use at the token
  endpoint (`grant_type=refresh_token`, the app's secret, or its `client_id` alone when `public`) gives new tokens for
  the same sign-in (`sub`, `sid`, `amr`, `auth_time`) and the next refresh token; the used one is spent. A spent one
  coming back was copied: its whole family ends (`refresh_reused` in the audit log). A refresh token lasts 7 days
  unused, never more than 30 days from the sign-in, and is stored as SHA-256 only. Its family ends when the person
  signs out of kipitid from the session it came from (or another session signs out every other one: a new password,
  a first second factor...), removes the app from their account page, is banned or deleted, when the app loses them
  (`restricted`), and when the app is deleted; a code whose session signed out during its exchange gets none. Its
  session running out (unused) ends nothing: that is what `offline_access` is for. The app ends one itself at `revocation_endpoint` (`/oidc/revoke`, RFC
  7009, with its secret), when its user signs out of it.
- **Signing out:** the app sends the browser to `end_session_endpoint` with `id_token_hint` (its ID token) and a
  registered `post_logout_redirect_uri`; kipitid ends the browser's session, signing it out of kipitid. Without a hint
  that is an ID token of a configured app (its `azp`) naming the signed-in user, nothing is signed out: a link, or an
  API holding an access token, can't sign people out. With an expired ID token, kipitid asks the user first
  (`/sign-out`).
- **The account page:** the profile (name, language, unit, visibility) is edited there only, for every app. An app
  links to it as `<issuer>/account?from=<client_id>` (a path kipitid doesn't have ends on the account page too, its query kept): past the
  sign-in, the page shows "Back to <app>", a link to the first of the app's `postLogoutRedirectURIs`. The link never
  goes where the URL says, only to a page the operator registered for that app, so `from` is no open redirect; an
  app without one, or one the person may not sign in to (`restricted`), gets no link.
- **Limits:** an address makes 60 sign-in requests per 10 minutes, and 30 token or revocation requests with a wrong
  client secret per 10 minutes (then `429`: a code refused to an app that gave its secret doesn't count, or anyone could
  block its sign-ins with bogus codes); past 10,000 sign-in requests waiting, apps hear `temporarily_unavailable`. `state` and `nonce` take up to
  512 bytes, bodies 64 KB.
- **Audit:** refused token requests of configured apps (`token_refused`), sign-outs from an app (`app_signed_out`),
  grants (`consent_granted`, detail `<client>: <scopes>`, `, skipped` with `skipConsent`) and their removal
  (`consent_revoked`), apps added, changed (detail: what), given a new secret or deleted in the panel
  (`client_created`, `client_updated`, `client_secret_rotated`, `client_deleted`), sign-ins a restricted app refused (`app_refused`, detail the app), refresh tokens
  coming back once used (`refresh_reused`, detail the app), key rotations.

| Claim | Scope | What |
|---|---|---|
| `sub` | `openid` | the user id: stable, never reused; key local users on it |
| `email`, `email_verified` | `email` | `email_verified` is `true` once kipitid knows the email reaches its owner: an invite sent by email and accepted, a sign-up's emailed link opened, or a provider's verified email making the account. A copied invite link and the first admin's setup verify nothing. Link accounts by email only when it is `true` |
| `name`, `preferred_username`, `locale`, `picture` | `profile` | `picture`, for an `oidc` app only, is the address of the person's [picture](#pictures); `preferred_username` is the person's username (lower case, theirs for good, but it changes when they rename themselves: key on `sub`), `locale` `en` or `fr`; each absent until picked |
| `groups` | `groups` | `admin` (admin everywhere) and the app's own `<client>:…` groups, never another app's. `admin` and `<client>:admin` only when the sign-in passed a second factor (`amr` holds `mfa`): an admin who signs in without one is a member in the apps. With `KIPITID_ADMIN_MFA=false`, an admin who has no second factor is an admin there too |
| `kipitid_unit` | `kipit` | `kg` or `lb` |
| `amr`, `auth_time` | | how and when the user signed in, RFC 8176: `pwd`, `otp` (authenticator app or recovery code), `hwk` / `swk` (a passkey on one device / synced), `mfa` once a second factor passed, `ext` for a [sign-in provider](#sign-in-providers) (not registered in RFC 8176); e.g. `["pwd","otp","mfa"]`, `["hwk","mfa"]`, `["ext"]` |
| `acr` | | `kipitid:mfa` when `amr` holds `mfa`, `kipitid:external` for a provider's sign-in without it, else `kipitid:password`; `acr_values` in the request is ignored, so an app wanting a second factor checks `acr` (or `amr`) and refuses |
| `sid` | | the kipitid session that signed in (its id, as in the account's sessions list; not a secret): ID tokens only. Keep it with the app's session: a `user.sessions_revoked` naming it ends that session's sign-ins |

The standard scopes give only standard claims, so any OpenID Connect app can sign in with kipitid.

| Route | What |
|---|---|
| `GET /.well-known/openid-configuration` | discovery |
| `GET`/`POST /oidc/authorize` | authorization endpoint |
| `GET /oidc/login?id=` | where it sends the browser: completes the request when signed in, else the sign-in page (`/?authRequest=`, with `&login=1` to sign in again) |
| `GET /oidc/consent?id=` | the consent screen's data, `{app, host, scopes}`, to the signed-in browser that made the request |
| `POST /oidc/consent` | the consent screen's answer, from kipitid's own page only (`Origin`): form `id` (and `deny=1` to refuse); `{redirect}`, back to `/oidc/login` or, refused, to the app with `access_denied` |
| `POST /oidc/token` | token endpoint |
| `GET`/`POST /oidc/userinfo` | userinfo, with the access token in the `Authorization` header |
| `GET`/`POST /oidc/end_session` | sign-out; the web app's `/sign-out` posts it back with `confirm=1` |
| `GET /oidc/keys` | JWKS |
| `POST /api/provision/clients` | [provisioning](#provisioning-apps), bearer `KIPITID_PROVISION_SECRET`: `{profile, clientId, name, appUrl}` (kipit) or `{…, redirectURIs, postLogoutRedirectURIs}` (oidc) → 201 `{clientId, clientSecret}` |
| `GET` / `DELETE /api/provision/clients/{id}` | the same: a provisioned app / delete it (204) |
| `PUT /api/provision/clients/{id}/access` | the same: `{restricted, allowedGroups}`, who may sign in to it → the app |
| `GET /api/provision/groups` | the same: the shared groups' names |

**Signing keys** are made on first start, stored in the database sealed with `KIPITID_SECRET_KEY` (so they are in
its backup; keep the secret key apart from it, and safe: without it the keys can't be opened). `kipitid keys rotate`
(`docker compose exec kipitid /kipitid keys rotate`) adds a key that signs from the next token, without a restart; the
old one stays in the JWKS for 11 minutes, until what it signed has expired. A lost or changed secret key stops
kipitid at start: rotate, and the new key signs. Rotating the secret key itself isn't supported yet.

## The apps' sync (`/api/v1`)

kipitid holds the people of the world, their friendships, their blocks and the spaces they share; each app keeps a copy, from an event log it pulls.
Apps find it by `kipitid_changes_endpoint` in the discovery document (`<issuer>/api/v1/changes`): another provider
has none, nor has a kipitid without a `kipit` client, and an app pointed at it only signs people in.

Every route takes the app's client credentials, HTTP Basic `client_id:secret` (the secrets of `KIPITID_CLIENTS`, or of
an app made in the panel or provisioned, compared as SHA-256 in constant time), of a `kipit` client: an `oidc` client's right secret is `403 first_party_only`
(not counted below), a wrong secret `401 invalid_client`. Wrong secrets count against the address, 10 in 15 minutes, then
`429`, in a limiter of the apps' own: only failures count, so an app's own requests, however many at once, never
lock it out, nor the people signing in from its address. A request with no credentials guesses nothing and isn't
counted. JSON in
and out, `Cache-Control: no-store`; the types are the `client` module's (`client/api.go`).

| Route | Body | Answer |
|---|---|---|
| `GET /api/v1/snapshot?with=blocks&spaces=1` | | `{epoch, cursor, users, friendships, blocks, deleted, spaces?, deletedSpaces?}`: everyone (for a `restricted` app, who may sign in to it), as of `cursor`, and every subject ever deleted |
| `GET /api/v1/changes?after={cursor}&with=blocks&spaces=1` | | `{epoch, cursor, more, events}`, 500 at most; `410 cursor_gone` when kipitid no longer has that cursor |
| `GET /api/v1/users/{subject}/picture/{version}` | | the person's [picture](#pictures), a JPEG; `version` is their `picture` in the sync, new with each one. `404 no_picture` once it isn't theirs |
| `GET /api/v1/theme` | | `{accent, accentDark, tint, radius, font, density}`, the [theme](#shared-theme) the app takes, without its empty fields; `{}` when it takes none |
| `GET /api/v1/apps` | | `[{id, name, url, write}]`: the apps an admin lets this one use |
| `POST /api/v1/passes` | `{subject, sid, app, write}` | `{token, url, expiresAt}`: a [pass](#passes) to act in `app` as `subject` |
| `POST /api/v1/friendships` | `{from, to}` | `{relation}`: `from` asks `to`, or accepts `to`'s request |
| `POST /api/v1/friendships/accept` | `{from, to}` | 204: `from` accepts `to`'s request; 404 without one |
| `DELETE /api/v1/friendships` | `{from, to}` | 204: unfriends, cancels or declines; 404 without a friendship |
| `PUT /api/v1/blocks` | `{from, to}` | 204: `from` blocks `to`, whose friendship or request with them ends; again changes nothing |
| `DELETE /api/v1/blocks` | `{from, to}` | 204: `from` unblocks `to`, and the request `to` sent meanwhile goes; 404 without a block |
| `POST /api/v1/import/friendships` | `{friendships: [{requester, addressee, accepted}], blocks?: [{blocker, blocked}], done?: [subject], linked?: subject}`, 5000 friendships and blocks at most (`400 import_too_large`) | `{merged}`: how many changed, all in one transaction; pairs with an unknown or banned user are skipped, and so are pairs both of whose users this app named `done` before, unless one is `linked`; `done` is recorded with it |
| `POST /api/v1/spaces` | `{from, name, kind, starts?, ends?, members?: [{subject, role}]}` | `{id}`: `from` makes a [space](#shared-spaces), owns it and adds friends |
| `PATCH /api/v1/spaces/{id}` | `{from, name?, kind?, starts?, ends?, archived?}` | 204: `from` changes what is given; `""` for both days takes the dates off |
| `DELETE /api/v1/spaces/{id}` | `{from}` | 204: `from` deletes it, for every app; each keeps what it has in it |
| `PUT /api/v1/spaces/{id}/members` | `{from, to, role}` | 204: `from` adds their friend `to`, or changes `to`'s role |
| `DELETE /api/v1/spaces/{id}/members` | `{from, to}` | 204: `from` takes `to` out, or leaves (`to` is `from`) |

`from`, `to`, `requester` and `addressee` are subjects (the `sub` of the ID token).

**Imports happen once per user and app.** `done` names the users whose friendships the request completes: kipitid
records them for that app (by its client id, `friendship_imports`) and holds their friendships from then on, so the
app importing its copy again (a first sync retried after its snapshot failed, an app restored from an old backup)
brings back nothing removed since. `linked` is the user the app just linked to an account of its own: that user's
pairs merge though recorded, those friendships being new to kipitid. Another app's first import still merges its
pairs: a friendship removed in one app can come back from another app's copy, the merge as documented. Acting as an unknown
user is `404 unknown_user`, as a banned one `403 user_banned`; befriending or
blocking oneself `400 self_friend` or `self_block`, asking someone one blocked to be friends `400 unblock_first`.

**Imported blocks** add to kipitid's, and a block of any app wins over a friendship of any other. They are added even
for users named `done` before, or banned: a stale block is one its owner can lift, a lost one goes unnoticed.

> **Trust:** an app asserts which user acts. A `kipit` app's secret can act as any user on friendships, blocks and spaces. In
> another app it acts only where an admin let it, and as someone whose kipitid session it can name: those who signed in to it, as
> long as it keeps session ids (`sid`) to itself ([passes](#passes)). Nothing else: the profile is edited on kipitid's [account page](#apps-openid-connect) only. Only the operator makes an app `kipit`; any other app (`oidc`) never reaches `/api/v1`.

### Passes

A pass is how one kipit app calls another, server to server, as a person. `POST /api/v1/passes` names the person
(`subject`), the kipitid session they signed in to the caller from (`sid`, the ID token's) and the other app. kipitid
checks all of it each time: an admin let the caller do it (`403 call_refused`, the same for an app that doesn't exist);
the session is theirs, less than 30 days old and not signed out, and they are neither banned nor deleted (`session_over`: the app offers to
sign in again; a session unused at kipitid for 7 days still counts here until kipitid is opened); they may sign in to both apps
(`no_access`), with a second factor if the other one wants it (`mfa_required`).

The token is a JWT signed with kipitid's published keys, good for 5 minutes and for that app alone:
`{iss: "<issuer>/passes", aud: "<app's client id>", sub, client_id: "<caller>", write, jti, iat, exp}`, with the `typ`
`kipitid-pass+jwt`. Its issuer isn't kipitid's own, so nothing that reads ID or access tokens takes it, `/oidc/userinfo`
and `/oidc/end_session` included; an ID token is no pass either. A sign-out, a ban or an admin's change reaches the other
app within those 5 minutes. Passes aren't in the audit log: the app that is called records what was changed, and by which app.

**A full pass** (`full` in the request, refused unless the admin let the caller do *Everything*) is for an app that is the
others' screens. It also says `{full: true, sid, email, name, preferred_username?}`, as the person's own sign-in would: the app
called may be one they never opened, and they join it from that, with no sign-in there. An app takes them as the person signed in only if it says so
(`accountshttp.Options.Pass`).

**What apps learn of people:** `{subject, name, username?, language, unit, visibility, banned, sessionsRevokedAt?}` of everyone in
the world, never an email (the signed-in user's own comes in their ID token) nor a ban's reason. `sessionsRevokedAt` is
the user's last `user.sessions_revoked`: a snapshot carries what the events would have, so an app that takes one signs
out the banned and what was signed in before it, and misses no sign-out. It doesn't say which session ended, so the
app ends all of that person's sessions made before it.

**Blocks** go only to an app that says it knows them, with `with=blocks` (the `client` module does since v0.6.0). Its
`epoch` depends on it, so an app that comes to know them takes a snapshot, which has those made before. To an app that
doesn't, `blocks` is missing, and kipitid keeps back the friend requests from people their addressee blocked, which it
would show. Such an app goes on showing the two each other's public posts: kipitid warns of it in its log and on the
admin's Apps page. An `oidc` app never hears of blocks.

**Spaces** go only to an app that says it knows them, with `spaces=1` (the `client` module does once the app calls
`CopySpaces`), and its `epoch` depends on it too. It isn't one more `with`: a kipitid older than spaces compares that to
`blocks` alone, and would take the blocks away. The rules are the [`social` module's](#shared-spaces), with their codes; a role
too low is `403 forbidden_role`, and to someone who isn't in it a space is `404 not_found`. A `restricted` app gets a space with
only the members who may sign in to it, maybe no owner among them; with none, the space is its `id` and an empty `members`,
so that the app lets nobody in from before.

**A `restricted` app** is told only of the people who may sign in to it and the friendships and blocks between them, deletions
aside (an id). Its `epoch` also says who they are: when that changes (someone put in or taken out of a group, the app's
groups, `restricted` itself), the app is poked, sees a new `epoch` and takes a snapshot. Someone who lost access is
missing from it: the app ends their sessions and keeps what it has of them. An app that was open before keeps the
profiles it already copied.

**Events**, oldest first, each with its time `at` and the row as it is now (`user`, `friendship`, `block` or `space`; none once it is gone, a later event
says so). An app ignores a kind it doesn't know.

| Kind | When | The app |
|---|---|---|
| `user.upserted` | an account is made (a provider's sign-in included), or its name, username, language, unit or visibility changes, or its ban is lifted | makes or updates its row for that person, signed in there yet or not, `banned` included |
| `user.deleted` | an account is deleted | deletes the user and their data. kipitid keeps the subject forever, and a snapshot names it in `deleted`: an app deletes those, never a user only missing from a snapshot (kipitid may be empty or restored from an old backup), whose sessions it ends instead |
| `user.banned` | an account is banned | updates its row (`banned`), ends their sessions and refuses them while banned |
| `user.sessions_revoked` | a kipitid session ends on purpose: a sign-out (from kipitid or an app) or one session signed out from the sessions list, with that session's id in `sid`; signing out other sessions, a new password, a first second factor, unlinking a provider, without one, even when no kipitid session was left to end (an app session outlives the one it signed in from running out): each of these signs the user out of every app session made before it, the current browser's included | with `sid`, ends their sessions signed in from that kipitid session (the ID token's `sid`), and those that recorded none; without, all of their sessions made before `at` |
| `friendship.upserted` | a request, or its acceptance | writes `{requester, addressee, accepted, createdAt, acceptedAt?}` |
| `friendship.deleted` | unfriended, cancelled, declined, or one side deleted | deletes the pair, either way round |
| `block.upserted` | `subject` blocked `other` (their friendship's `friendship.deleted` comes just before) | writes `{blocker, blocked, createdAt}`, and hides each from the other |
| `block.deleted` | unblocked, or one side deleted | deletes the block, that way round only |
| `space.upserted` | a space is made, changed or archived, someone joins or leaves it, or changes role (`spaceId`; no `subject`) | writes the `space`, whole: `{id, name, kind, starts?, ends?, archivedAt?, members: [{subject, role}]}`, who joined first first. Whoever isn't in `members` is let in no more |
| `space.deleted` | an owner deleted it, or its last member's account was | keeps what it has in it, as a space of its own. kipitid keeps the id forever, and a snapshot names it in `deletedSpaces`; a space only missing from a snapshot stays as it is |

An event is written in the same transaction as the change it records (SQLite triggers on `users`, `friendships`, `blocks` and `spaces`,
the store's sign-out methods for sessions), so there is no change without its event. A session that runs out (unused
7 days, or 30 days old) ends no app session.

**Cursors and epochs.** Each event's `seq` is a time in microseconds, kept strictly increasing. An app starts from a
snapshot, then asks for the changes after its `cursor` (at once again while `more`), and keeps `epoch` and `cursor`.
Events are kept 30 days (the newest always; kipitid prunes them hourly, pulled or not, and an app's pull never
writes); an older cursor is `410`, and the app takes a snapshot again. A cursor
naming no event kipitid keeps is `410` too, for that app alone: no app can make every other app start over. The
`epoch` is new with the database and whenever the operator says so: after restoring a backup, run
`kipitid epoch new` (`docker compose exec kipitid /kipitid epoch new`), and every app sees the new `epoch` on its
next pull and takes a snapshot. Seqs being times, a restored kipitid never hands out a seq an app already holds, so
an app whose cursor is newer than the restored log hears `410` even before that.

**Pokes.** After each change kipitid POSTs an empty body to the `poke` URL of every app that has one, and once at
start: the app answers at once and pulls. Each app has a queue of one (a poke says only "pull", so one waiting is as
good as many), so a slow app delays nobody else; a poke gets 5 seconds and is never retried, redirects aren't followed,
and the app pulls on its own every 5 minutes and at start, so a lost poke only delays. A poke carries nothing, so it
needs no signature. **SSRF:** poke URLs come from the admin's `KIPITID_CLIENTS` only, never from a request, and must
be `http(s)`; they are meant for the project network (`http://trek:8080/...`), server to server.

## The `client` module

```sh
go get github.com/kipit-labs/kipitid/client
```

An app signing in with kipitid, or with any OpenID Connect provider for sign-in only, and keeping its copy of
kipitid's people and friendships. Go 1.25 or later; it pulls in go-oidc, `golang.org/x/oauth2` and the `social`
module (standard library only), nothing else.

| Package | What |
|---|---|
| `client` | `New(Config, App)`; `Start` and `Callback`, the handlers of the code flow on `StartPath` (`/api/auth/oidc/start`) and `CallbackPath` (`/api/auth/oidc/callback`); `SignOutURL`; `HoldLink`, `PendingLink`, `ClaimLink`, `DropLink`; `IsKipitid`, `Puller`, `Friends` and the writes ([sync](#syncing-people-and-friendships)); the JSON of `/api/v1` (`api.go`); `HoldLink`, `PendingLink`, `ClaimLink`, `DropLink` for linking an existing account |
| `clienttest` | `New(t, id, secret)`: a fake provider on `httptest` (code flow, PKCE, RS256 ID tokens, sign-out), for an app's journeys; `NewKipitid(t, id, secret)`: the same with kipitid's `/api/v1` ([below](#testing-connected-mode)) |

```go
c := client.New(client.Config{Issuer: "https://id.example.com", ClientID: "kipitfit", ClientSecret: secret,
	AppURL: "https://fit.example.com", SecureCookies: true}, app)
mux.HandleFunc("GET "+client.StartPath, c.Start)       // ?next=/page to come back to, ?prompt=login to sign in afresh
mux.HandleFunc("GET "+client.CallbackPath, c.Callback)
```

- **The flow:** PKCE `S256`, `state` and `nonce`, kept in a `kipitid_flow` cookie of the browser that started it
  (`__Host-kipitid_flow` with secure cookies, so a sibling subdomain can't plant one; 10 minutes, used once), so the app stores nothing between the two steps and a link with someone else's code signs no
  one in. The callback checks `iss` (RFC 9207: a response naming another issuer, or none when the provider says it
  sends one, is refused), redeems the code and verifies the ID token (signature, issuer, audience, expiry, nonce).
  Scopes: `openid profile email groups`.
- **The app** implements `App`: `SignIn(w, r, Identity)` finds the user by `Identity.Subject` or creates them, sets
  their admin rights to `Identity.Admin` (the `groups` claim holds `admin` or `<client id>:admin`), and starts its
  session; the browser then lands on `next`. `Failed(w, r, err)` answers a sign-in that didn't finish: `err` wraps
  `ErrUnavailable`, `ErrExpired` or `ErrRefused` (each a `*client.Error` with a `Code` in `client.Codes` to
  translate), or is what `SignIn` returned. `Identity.EmailVerified` is kipitid's `email_verified`: never link an
  existing account by an unverified email. `Identity.Username` is the person's username (`preferred_username`), ""
  until they pick one; it changes when they rename themselves.
- **Signing out:** the app keeps `Identity.IDToken` and `Identity.SID` (the kipitid session, the `sid` claim) with
  its session. Its sign-out ends that session, then
  sends the browser to `SignOutURL(ctx, idToken)`: kipitid's `end_session_endpoint` with `id_token_hint`, `client_id`
  and `post_logout_redirect_uri` `AppURL + "/"`. It is `""` without an ID token or an endpoint.
- **At kipitid:** the app's client has `redirectURIs` `[AppURL + "/api/auth/oidc/callback"]` and
  `postLogoutRedirectURIs` `[AppURL + "/"]`.
- The provider is discovered on first use, and again after a failure, so an app starts while kipitid is down.
- **Confirming a change:** `?prompt=login` on `StartPath` makes kipitid ask for the sign-in again, second factor
  included, even with a session there; `Identity.AuthTime` (`auth_time`) says when the person last proved who they
  are, so an app without passwords can require a recent one (kipitfit's account deletion).
- An admin's groups reach the app only from a sign-in with a second factor (kipitid's rule): `Identity.Admin` is
  false for an admin signed in with a password alone. `Identity.MFA` says a second factor passed (the `amr` claim
  holds `mfa`; `KIPITID_ADMIN_MFA=false` drops the rule for admins without one); the `accounts` module's admin check takes it (`accounts.Identity.MFA`).
- **Linking an existing account:** a first sign-in whose email is an account the app made before kipitid must not
  be linked by that email unless `Identity.EmailVerified`. The app holds the sign-in instead, `HoldLink(w, r, id)`, and shows its
  link step on `LinkPath` (`/api/auth/oidc/link`), which asks for that account's password. The held sign-in lives in
  the app's memory for 5 minutes, found by a `kipitid_link` cookie of that browser (`__Host-kipitid_link` with secure
  cookies; HttpOnly, Lax): `PendingLink(r)` reads it (the email to show), `ClaimLink(r)` hands it to one request at a
  time, whose `release(true)` ends it (linked) or `release(false)` gives it back (a wrong password), and `DropLink`
  ends it (the person chose not to link). The password check, its limits and the link itself are the app's. Held in
  memory: one replica of the app.

### Syncing people, friendships and blocks

`c.IsKipitid(ctx)` says whether the issuer is kipitid (its discovery has `kipitid_changes_endpoint`): then people,
friendships and blocks come from it; otherwise the app keeps its own. Connected:

```go
puller := c.Puller(people, store) // people: the app's client.People; store: its social.Repo
mux.HandleFunc("POST "+client.PokePath, puller.Poke) // /api/kipitid/poke, the client's poke URL at kipitid
go puller.Run(ctx, func(err error) { log.Warn("kipitid sync", "err", err) })
```

- **The app implements `client.People`:** `UpsertUser` (a row for every person of the world, signed in there yet or
  not, by `User.Subject`; it keeps `User.Banned`, which comes with `user.banned` and goes with the `user.upserted` of a
  lifted ban, and refuses a banned user's sessions), `DeleteUser` (the user and their data, as the app's own account deletion), `RevokeSessions(ctx,
  subject, sid, before)` (ends the sessions made before `before`: on `user.banned` and `user.sessions_revoked`, at the
  event's time, and in a snapshot for a banned user or one with `sessionsRevokedAt`; with a `sid`, from a sign-out of
  one kipitid session, only those whose `Identity.SID` was it, and those that kept none), `UserID` (the app's id of a subject, which its `social.Repo` takes;
  `social.ErrNotFound` for none), `Subject` (the reverse: the subject of the app's user, `social.ErrNotFound` for one
  of its own not linked yet), `Subjects` (every subject it has, so a snapshot deletes the ones kipitid names
  deleted), `Cursor` / `SetCursor` (kept in the app's storage). Friendships and blocks are written through the app's
  `social.Repo`, so its feeds stay plain SQL joins; connected, the sync is the only writer of those tables. An app that
  notifies of a request when `CreateFriendship` stores it asks `social.Service.Blocked` first: the addressee may have
  blocked who asks.
- **`Run`** syncs at start, on each poke (`Poke` answers 202 at once) and every 5 minutes (`PullInterval`), until its
  context ends. Anyone may poke, so pokes pull once a second at most (`PokeEvery`): one too soon waits for the rest
  of the second, and the pokes meanwhile add nothing; a failed sync goes to the callback and is tried again on the next poke or tick. `Sync` is one pull,
  one at a time.
- **A sync** takes a snapshot when the app has no cursor, when kipitid's `epoch` changed, or when kipitid answers
  `410`. It deletes the users the snapshot names in `deleted`, never one only missing from it (kipitid may be empty,
  or restored from an old backup): that one is kept and signed out, and `Puller.Log` (`slog.Default()` unless set)
  warns of it. Friendships and blocks between the snapshot's users that it doesn't hold are removed (a kipitid older than blocks sends
  no `blocks`: the app keeps its own); those with someone not in
  it, waiting for the import or missing, stay. Then it applies the changes after the cursor and saves it
  after each page, so a failure resumes from there; applying a change twice is harmless. Kinds it doesn't know are
  skipped. The client trusts kipitid no further than it must: it sends the app's secret only to a
  `kipitid_changes_endpoint` on the issuer's own scheme and host, reads 64 MiB of an answer at most, and stops with
  an error when a page says `more` without moving the cursor.
- **The theme:** after each sync, `puller.Theme()` is the [theme](#shared-theme) an admin has the app take, the zero
  `Theme` for none. An app with a theme of its own ignores it; the others put it in their `/api/auth/state` and its CSS
  (kipitidy's `themeCSS`) in a `<style>`. When kipitid doesn't answer, the last one stays, in memory.
- **Calling another app** ([passes](#passes)): `CallableApps(ctx)` lists those an admin let this one use, `Pass(ctx,
  PassRequest{Subject, SID, App, Write, Full})` gives a bearer token for one and its `URL`, the same while it is good (`ForgetPass` ends that: the app refused it, or the person signed out). Keep it on
  the server: it never goes to a browser. Refused, it is an `*APIError` with the codes above. The app called reads it with
  `VerifyPass(ctx, token)`: `PassClaims{Subject, Caller, Write}`, or `ErrRefused`. It takes passes on routes made for
  them only, finds its user by `Subject`, refuses one banned, and applies its own rules as for any request of theirs,
  never an admin's rights. `clienttest` has `Allow`, for an app that calls, and `PassFrom`, for one that is called.
  `VerifyFullPass(ctx, token)` is the `Identity` a [full pass](#passes) is for, and refuses any other: for `accountshttp.Options.Pass` only.
- **The writes**, as the acting user's subject: `AddFriend(ctx, from, to)` (a `social.Relation`), `AcceptFriend`,
  `RemoveFriend`, `Block`, `Unblock`, `ImportFriendships(ctx, ImportRequest)` (it
  returns how many kipitid merged). The app applies the result from the sync, like any change. kipitid's refusals come back
  as `social.ErrSelfFriend`, `social.ErrSelfBlock`, `social.ErrUnblockFirst`, wrapped `social.ErrNotFound` / `social.ErrConflict`, or an `*APIError` with its `Status`
  and `Code` (`user_banned`…). An app calls them through the helpers below, by its own user ids.

#### Friends and import

The app's handlers take a `socialhttp.Service` (`social` v0.4.0); `main` picks it from the config:

```go
svc := social.NewService(store, time.Now) // reads, CanView, Interactions: the app's own copy either way
var friends socialhttp.Service = svc      // alone, or with another provider
if connected {                            // c.IsKipitid(ctx)
	friends = puller.Friends(svc) // *client.Friends: social.Service with its friend and block writes sent to kipitid
}
socialhttp.Mount(mux, friends, opts)
```

- **`Puller.Friends(svc)`** embeds `svc` and replaces only `AddFriend`, `RemoveFriend`, `Block` and `Unblock`: they map the app's ids to
  subjects (`People.Subject`; signed out is `social.ErrUnauthorized`, a user without a subject `social.ErrNotFound`),
  call kipitid, then **pull** (`Sync`) before returning. The UI refetches right after a click, before kipitid's poke
  arrives, and finds the change in the copy; the sync stays its only writer, so nothing is applied twice or out of
  order. A block kipitid didn't take fails, and the UI says so. A pull that fails after kipitid took the write doesn't fail the write: it goes to `Puller.Log`, and the next
  poke or tick brings it.
- **The profile** (name, language, unit, visibility) is edited on kipitid's account page only: the app links its
  users there (`<issuer>/account?from=<client_id>`, which links back to the app) and gets the change from the sync. An
  app may let them choose a visibility of its own ([below](#a-visibility-per-app)).
- **Import.** The very first sync (no cursor saved yet) pushes the friendships and blocks between the app's linked users
  (`Subjects`) to kipitid before its snapshot, which would otherwise drop them; kipitid merges (accepted wins over
  pending, pending both ways is accepted). Friends with someone not linked stay in the app. When the app links an
  existing user to their subject later (its link step), it calls **`Puller.Linked(ctx, userID)`**, which pushes
  that user's friendships and blocks with linked users, those the others made of them included, and pulls; it says how many kipitid merged. More than 5000
  go in parts of 5000, each merged on its own: a retry after a failed part merges nothing twice. The last part
  names the users it covered `done` (all those linked for the first sync, the user for `Linked`, sent as `linked`
  too), so kipitid imports each user's friendships from the app once: a retried first sync, or one after the app lost
  its cursor, brings back nothing removed since. A second app's first import can still bring back a friendship
  removed in the first one: that's the merge.
- **`Linked` failing fails the link.** When `Linked` returns an error, the app's link step must fail too (not link
  the user) and be retried: otherwise the user's old friendships stay in the app but not at kipitid, where nobody
  can remove them, and no later sync imports them. Retrying is safe: each part merges on its own, merging again
  changes nothing, and the user is recorded `done` only with the last part, so a retry sends them all again.

#### Spaces from kipitid

An app where people share things (money, papers, a trip) can take kipitid's [spaces](#shared-spaces), so one made in any app is
in every app, with the same people:

```go
puller.CopySpaces(store) // before puller.Run
acts := puller.Spaces()  // *client.Spaces: spaces.Service's methods, sent to kipitid and pulled before they return
```

- **`client.SpaceCopy`**, which the store implements: `PutSpace` (the space and exactly its members, by the app's user ids),
  `EmptySpace` (nobody the app knows is in it any more: let nobody in, keep the content) and `UnlinkSpace` (deleted at
  kipitid: the app keeps its content as a space of its own). The ids are kipitid's: an app with spaces of its own keeps
  kipitid's in a column beside them.
- An app without `CopySpaces` is sent none. Once it calls it, its next sync is a snapshot, with the spaces made before.
- An app's own spaces from before aren't imported: connecting one is a choice its owner makes, in the app.
- kipitid's refusals come back as the errors of `spaces.Errors`, `social.ErrNotFound`, or an `*APIError`. A kipitid older than
  spaces answers every write `social.ErrNotFound`.

#### A visibility per app

`User.Visibility` is what the person set at kipitid, for every app. An app with posts may let them choose another for
itself, with `AppVisibility` of [`@kipit-labs/social`](#the-kipit-labssocial-package): "Same as kipitid" (the default),
or its own. kipitid isn't told, and its account page says an app can have its own. The app keeps, beside its
`users.visibility`, which stays the value in force that its queries read:

- `kipitid_visibility`: the last one synced, NULL until the first sync after the account is linked;
- `visibility_from` (`kipitid`): whose choice `visibility` is. `kipitid`: it follows kipitid. `link`: the account kept its
  own when it was linked, and nobody picked it here since. `app`: the person picked it here;
- `link_visibility`: kipitid's for the person the sync had made, from the link until it is settled, NULL otherwise.

Nobody's posts may show to more people than before unless they ask. A stricter choice at kipitid also applies to an
account that only kept its own at the link, and a wider one never does, not even after a stricter one. What the person
picked in the app holds whatever kipitid says. `UpsertUser` writes:

```sql
UPDATE users SET kipitid_visibility = @v,
  -- The first sync after a link: an account that shows its posts otherwise doesn't start following.
  visibility_from = CASE WHEN visibility_from = 'kipitid' AND kipitid_visibility IS NULL AND visibility <> @v
    THEN 'link' ELSE visibility_from END,
  visibility = CASE
    WHEN visibility_from = 'app' THEN visibility
    WHEN visibility_from = 'kipitid' AND kipitid_visibility IS NOT NULL THEN @v
    -- The stricter of the two.
    WHEN 'private' IN (visibility, @v) THEN 'private'
    WHEN 'friends' IN (visibility, @v) THEN 'friends'
    ELSE 'public' END
```

A `@v` the app doesn't know is `private`.

An account that takes the place of a person the sync had made gets no event for it: without `link_visibility`, someone
private at kipitid would stay public in the app until they next edit their profile. `HandOver` keeps the person's
`kipitid_visibility` there, read in the transaction that deletes them, and `SettleLink` takes it as the first sync when
no sync wrote one since. In one transaction, with the account's row locked:

```sql
-- Unless link_visibility is NULL. @v is link_visibility, and SET is the statement's above.
UPDATE users SET … WHERE id = @id AND kipitid_visibility IS NULL;
UPDATE users SET link_visibility = NULL WHERE id = @id; -- and the link is owed no more
```

It may be out of date at the link, not once a whole sync ended after it: any change since has then reached the account.
So the app's `Linked` must call `Puller.Sync` after `Puller.Linked`, which pulls only when it merged something, and fail
when it fails: a stale value would make the account follow kipitid, and the change behind it widen what it shows.

| When | `visibility` | `kipitid_visibility` | `visibility_from` |
|---|---|---|---|
| the app upgrades to this, the account synced already | as it is | the same | `kipitid` |
| the app upgrades, the account isn't linked or its first sync is still awaited | as it is | NULL | `kipitid` |
| the sync makes a person | kipitid's | kipitid's | `kipitid` |
| an existing account is linked | as it is | NULL; the one of the person the sync had made goes to `link_visibility` | as it is |
| the link is settled, no sync having written it since | as a first sync of `link_visibility` | `link_visibility`, NULL without one | as a first sync |
| its first sync, kipitid's the same | as it is | kipitid's | `kipitid` |
| its first sync, kipitid's another | the stricter | kipitid's | `link` |
| a later sync | by `visibility_from`: `kipitid`, kipitid's; `link`, the stricter; `app`, as it is | kipitid's | as it is |
| the person picks one here, the one in force included | that one | as it is | `app` |
| they pick "Same as kipitid" (offered once it isn't NULL) | `kipitid_visibility` | as it is | `kipitid` |
| the account is unlinked, or the app leaves kipitid | as it is | NULL, `link_visibility` too: coming back is a first sync again | as it is |
| they leave the app and stay a person of kipitid's world | `kipitid_visibility`, `private` for NULL | as it is | `kipitid` |

Two more for an app where someone shows in another's post (kipitrek's hikes with tagged friends). Linking moves the tags
of the person the sync made onto the account: cap each at that person's visibility, or an account that shows wider shows
those posts to more people. Friends made at kipitid do become the account's, and see what it shows its friends.

#### Testing connected mode

`clienttest.NewKipitid(t, id, secret)` is the fake provider (`*clienttest.Provider` embedded: `SignIn`, `URL`…) whose
discovery names `kipitid_changes_endpoint`, so `IsKipitid` is true, serving `/api/v1` on a world the test sets up:
`SetUser(client.User)` (`user.upserted`, or `user.banned` when it bans them; with a `Picture`, `clienttest.Picture(version)` is what its route answers), `DeleteUser` (their friendships and blocks, a
tombstone in `deleted`, `user.deleted`), `SignOutEverywhere` (`sessionsRevokedAt`, `user.sessions_revoked`), `SignOut(subject, sid)` (the same, naming
one kipitid session: give `clienttest.User` that `SID` to sign in with),
`SetTheme(client.Theme)` (what `GET /api/v1/theme` answers), `Befriend(requester, addressee, accepted)`, `Block(blocker, blocked)`, `Unblock`, `NewEpoch` (kipitid restored: the app snapshots), and `User`,
`Friendships`, `Blocks` to check what the app wrote. `ActOnSpaces(func(*spaces.Service) error)` acts on spaces as another app would, and `Spaces` are kipitid's. The writes and the import run `social.Service` over `socialtest.Fake` and
kipitid's checks (`unknown_user`, `user_banned`, the profile's fields, `import_too_large`). Every change is an event;
pages are 500. It pokes only when the test calls `Poke()` (a POST to `PokeURL`), so the test decides when the app
pulls; `Now` sets the events' clock (`time.Now` by default, which the app compares its sessions to).

### Serving the routes: `accountshttp`

`accountshttp.Mount` serves the account routes kipitid serves (bodies and answers in [API](#api)) on the app's
`Service[U]`, with the session cookie, the CSRF check, the per-network limiters and the error statuses; `Protect`
puts the app's own routes behind the same session check. Standard library only.

```go
mux := http.NewServeMux()
srv := accountshttp.Mount(mux, svc, accountshttp.Options[User]{
	Cookie: "kipitfit",          // kipitfit_session, _device, _mfa, _external; required
	Secure: cfg.HTTPS,           // __Host- cookies
	Log:    log,
	WriteError: writeError,      // the app's error JSON; accountshttp.WriteError when nil
	State:  func(ctx context.Context, st accounts.State[User]) any { return st }, // GET /api/auth/state's body
	UpdateMe: func(ctx context.Context, me User, decode func(any) error) (User, error) {
		var p struct{ Unit *string `json:"unit"` } // PATCH /api/me, the app's own fields; nil serves none
		if err := decode(&p); err != nil {
			return me, err
		}
		// …
	},
	Public:   []string{"GET /api/health", "GET /api/auth/oidc/start", "GET /api/auth/oidc/callback"},
	LocalOff: cfg.LocalOff, PasswordsOff: !cfg.Passwords, MailOff: mailer == nil, PasskeysOff: webauthn == nil,
	ProvidersOff: true,          // no outside providers (kipitid's admin adds them)
	Home:   home,                // accountshttp.Home over the client module's HoldLink/PendingLink/ClaimLink/DropLink/SignOutURL
})
mux.HandleFunc("GET /api/workouts", func(w http.ResponseWriter, r *http.Request) {
	me, _, _ := srv.User(r) // signed in: Protect let it through
	// …
})
handler := accountshttp.RealIP(accountshttp.Proxies{Header: cfg.RealIPHeader, Trusted: cfg.TrustedProxies,
	HeaderSetting: "KIPITFIT_REAL_IP_HEADER", TrustedSetting: "KIPITFIT_TRUSTED_PROXIES"}, log)(srv.Protect(mux))
```

- `Protect` wraps the whole mux: `Cache-Control: no-store`, a mutation from another origin is `cross_origin`, the
  client's IP and user agent go into `accounts.WithClient`, then every route needs a session unless public
  (`accountshttp.Public(pattern)` when mounted, or `Options.Public`), and every route under `/api/admin`, the app's
  too, however registered (method or not, host or not, a sub-mux), an admin past their second factor
  (`AdminAccess`), before the handler runs. A route nobody registered answers `signed_out` signed
  out. Bodies are JSON only (`invalid_body` otherwise). `srv.User(r)` is the user and session in a handler.
- The client's IP is `RemoteAddr` after `RealIP`, which reads `Proxies.Header` only from a peer in
  `Proxies.Trusted` (for `X-Forwarded-For`, the rightmost hop that isn't a trusted proxy). A peer that isn't an IP
  (empty, a Unix socket) fails every route closed (`internal`, 500): behind a proxy on a Unix socket, reach the app
  over TCP instead (the proxy on loopback, in `Trusted`, sending the header).
- The app's `U` goes out whole: to the person (sign-ins, `/api/me`, `/api/auth/state`) and to admins
  (`/api/admin/users`). Mark every private field `json:"-"`, and check it in the app's tests:
  `accountstest.NoSecrets(t, u, "APIKey")` fails on `PasswordHash`, `TOTPSecret` or the fields named, by JSON key
  or by value (fill them in `u`).
- Sign-ins and password, code or passkey checks: 10 failures per network (IPv6 /64) per 15 minutes; reset mails 5;
  ceremonies and provider starts 30 (`too_many_attempts`). `accountshttp.NewLimiter(max, window)` is the same limiter
  for the app's own routes.
- `accountshttp.WriteError` answers `{error, code, params}` with the status of the error's kind (400, 401, 403, 404,
  409, 429; 500 logged for an uncoded error). `accountshttp.Codes` are its own codes, to translate beside
  `accounts.Codes`.
- The home provider: the app's sign-in callback (the `client` module) calls `srv.SignInHome(w, r, identity)`, which
  sets the session's cookies (or the second step's, answered by `GET /api/auth/state`). `accounts.ErrLinkRequired`
  comes back: hold the sign-in (`HoldLink`) and send the browser to the link page, served by the `LinkPath` routes.
  Map `client.Identity.MFA` into `accounts.Identity.MFA`: it is how the provider's admins reach the admin routes.
  `GET /api/auth/oidc/link` answers `{email, passkey}`: `passkey` is whether the account can link with one of its
  passkeys (it has one, the app takes them), local login off too. `POST /api/auth/logout` of a session the home
  provider signed in answers `200 {redirect}`, its `Home.SignOutURL`, for the browser to sign out there too (204 when
  the provider can't be reached, logged, and for every other session).
- **Screens in another app** (kipitworld): `Options.Pass` reads a [full pass](#passes), with the `client` module's `VerifyFullPass`
  (its `ErrRefused` is `accounts.ErrSignedOut`, the rest `accounts.ErrProviderUnavailable`). A request with one as its bearer, and no session
  cookie, is then the person's on every route of the app's own but the public ones, those under `/api/admin`, and `Options.NoPass`. Of this
  package's, only `GET` and `PATCH /api/me` take one; the others answer `403 no_pass`. Only connected to kipitid: the first pass joins
  the person its sync made, by the rules of `SignInHome` (one not synced yet is `provider_unavailable`): an account made here with their email is `link_required`, until its owner signs in to the app itself, and one with a
  second factor of its own is `pass_second_factor`. With a pass nobody is an admin, and `srv.User`'s session has no `ID`: an app that keeps
  something by session (a push subscription) puts that route in `NoPass`. Someone who leaves the app is back, with an empty account, at the next pass. List the routes in a test with `srv.TakesPass(pattern)`.
- **An MCP server** (AI agents connect by signing in, no token to copy): `accounts.Options.Agents` (the store, passing
  `accountstest.RunAgents`), `AgentScopes` and `AgentDocument: accountshttp.AgentDocument(appURL)`; `Options.Agents` is
  the app's MCP handler, served at `/mcp` to agents' tokens alone, `accountshttp.AgentUser[User](ctx)` telling whose
  and with which scopes. Send `accountshttp.AgentPaths` (`/mcp` and the OAuth metadata, outside `/api/`) to the same
  handler, and show `ConnectAgent` at `/connect-agent`.
- **The audit log is kept a year** (`accounts.Options.AuditRetention`, `accounts.DefaultAuditRetention`): older events
  are deleted for good, once a day as one is recorded, but the last sign-in of each account, which the members' list
  shows (`Repo.PruneAudit`). `accounts.KeepAudit` keeps it for ever; under a day is refused at start.
- **Something open for a session** (a WebSocket, a call): `accounts.Options.OnSessionsEnded(ctx, userID)` is called once
  sessions of an account ended here: signed out by them or an admin, password or ways in changed, banned, deleted. Ask
  `CheckSession(ctx, token)` of each one open, then and now and then: it refuses whom `Authenticate` does, but isn't a
  use, so it neither keeps an idle session alive nor records an address. What kipitid ends (its ban, its sign-out)
  comes with the app's sync: check there too.
- `accounts.Options.ProviderCallback` is `accountshttp.CallbackPath` for outside providers.
- `accounts.Options.AccountPage` is the path of the account page when it isn't `/`: linking a provider, or confirming at one, ends there.
- `Options.Routes()` lists what is served; a route an option turns off answers as an unknown one.

| Routes | Signed out | Left out by |
|---|---|---|
| `GET /api/auth/state`, `POST /api/auth/logout`, `POST /api/auth/mfa` | yes | |
| `POST /api/auth/setup`, `/register`, `/api/invites/preview`, `/api/invites/accept` | yes | `LocalOff` |
| `POST /api/auth/login`, `/password/reset` | yes | `LocalOff`, `PasswordsOff` |
| `POST /api/auth/register/verify`, `/password/forgot` | yes | `LocalOff`, `MailOff` |
| `POST /api/auth/passkey`, `/passkey/options`, `/new-account/options`, `/recover/options`, `/recover` | yes | `LocalOff`, `PasskeysOff` |
| `POST /api/auth/mfa/options` | yes | `PasskeysOff` |
| `POST /api/auth/external/{id}/start`, `GET /api/auth/external/callback` | yes | `ProvidersOff` |
| `POST /api/auth/external/{id}/invite` | yes | `LocalOff`, `ProvidersOff` |
| `GET`/`DELETE /api/auth/oidc/link`, `POST /api/auth/oidc/link/passkey/options`, `/passkey` | yes | no `Home`; passkeys: `PasskeysOff` |
| `POST /api/auth/oidc/link` | yes | no `Home`, `PasswordsOff` |
| `GET`/`DELETE /api/me`, `PUT /api/me/username`, `GET`/`DELETE /api/me/sessions`, `DELETE /api/me/sessions/{id}` | 401 | |
| `PATCH /api/me` | 401 | no `UpdateMe` |
| `PUT /api/me/password` | 401 | `LocalOff`, `PasswordsOff` |
| `PUT /api/me/email` | 401 | `LocalOff` |
| `POST /api/me/email/confirm` | 401 | `LocalOff`, `MailOff` |
| `GET`/`POST /api/me/mfa`, `POST`/`PUT`/`DELETE /api/me/totp` | 401 | |
| `POST /api/me/mfa/options`, `POST /api/me/passkeys/options`, `POST /api/me/passkeys`, `PATCH`/`DELETE /api/me/passkeys/{id}` | 401 | `PasskeysOff` |
| `POST /api/me/confirm`, `GET`/`POST /api/me/identities`, `DELETE /api/me/identities/{id}` | 401 | `ProvidersOff` |
| `GET /api/admin/users`, `DELETE /api/admin/users/{id}`, `PUT`/`DELETE /api/admin/users/{id}/ban`, `GET`/`DELETE /api/admin/users/{id}/sessions`, `DELETE …/sessions/{sid}`, `GET /api/admin/groups`, `PUT`/`DELETE /api/admin/users/{id}/groups/{group}`, `GET /api/admin/audit` | 401, members 403 | |
| `POST /api/admin/users/{id}/password-link`, `GET`/`POST /api/admin/invites`, `DELETE /api/admin/invites/{id}` | 401, members 403 | `LocalOff` |
| `POST /api/admin/users/{id}/recovery-link` | 401, members 403 | `MailOff` |

## The `social` module

```sh
go get github.com/kipit-labs/kipitid/social
```

Standard library only, Go 1.22 or later.

| Package | What |
|---|---|
| `social` | `Visibility`, `Relation`, `CanView`, `EffectiveVisibility`; `Service` (friend requests, blocks, profiles, who sees what) over the app's `Repo`; `Interactions` (kudos, comments) over its `InteractionRepo` |
| `socialtest` | `Run` and `RunInteractions`, the contract every adapter passes; `RunBlocked`, the one every app's reads pass; `VisibilityCases` for feed SQL tests (`InFeed()` keeps a feed's); `Fake`, an in-memory store |
| `socialhttp` | `Mount`: `/api/social/*`, on a `Service` (a `*social.Service`, or kipitid's `client.Friends` when connected); `MountItems`: kudos and comments under an app's item route; `Routes`, `ItemRoutes(pattern)` |
| `social/spaces` | `Service`: the shared spaces' rules (below) over the app's `Repo`; `Space`, `Member`, `Kind`, `Role`; `Errors`, whose codes the app translates |
| `social/spaces/spacestest` | `Run`, the contract every store of spaces passes; `Fake`, an in-memory one on a `social.Repo` |

The JSON types and error codes are all in `social/wire.go`, which the UI generates its TypeScript from.

A `Person`'s `Joined` says whether they signed in to the app yet: the app's store fills it (`false` for a person of the
world who never did, and the UI says "not on <app> yet"); left `nil`, the JSON leaves `joined` out and the UI shows
them as joined. kipitid's own store leaves it `nil`: everyone there has an account. `socialtest.Run` checks it when the
fixture's `NewNotJoined` adds such people; `Fake.SetJoined` sets it.

A `Person`'s `Picture` is the version of their picture, `client.User.Picture` from the sync, which the store keeps in a
column and fills everywhere it makes a `Person`; "" shows the generated avatar. `Options.Picture` serves it, from kipitid:
`puller.Picture`. Leave it nil without kipitid. An app that shows people but doesn't `Mount` these routes serves
`Options.ServePicture` alone, at `socialhttp.PictureRoute`.

```go
svc := social.NewService(store, time.Now)
socialhttp.Mount(mux, svc, socialhttp.Options{CurrentUser: currentUser, WriteError: writeError, Picture: puller.Picture})
socialhttp.MountItems(mux, "/api/hikes/{id}", social.NewInteractions(svc, store), hikeItem, opts)
```

| Route | Signed out | Answer |
|---|---|---|
| `GET /api/social/connections` | 401 | `{friends, incoming, outgoing}` |
| `GET /api/social/people/{id}` | public profiles only | `{user, visibility, relation, canView}` |
| `GET /api/social/people/{id}/picture?v={version}` | 401 | their picture, a JPEG the browser keeps; 404 for any other version than theirs |
| `PUT /api/social/friends/{id}` | 401 | `{relation}`: sends a request, or accepts theirs |
| `DELETE /api/social/friends/{id}` | 401 | 204: unfriends, cancels or declines |
| `GET /api/social/blocks` | 401 | `[person]`: who they blocked, newest first |
| `PUT`/`DELETE /api/social/blocks/{id}` | 401 | 204: blocks, ending any friendship or request; unblocks |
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

### Blocks

A block goes one way and hides both from each other, in every read of the app. `Service.Relation` is `RelationBlocked`
for who blocked and `RelationHidden` for the other (JSON never says it: `none`), and `VisibleTo`, `CanView` and
`CanViewItem` show neither anything of the other. The app does the rest:

- **Its SQL.** Lists, feeds, counts and search leave out both ways round what a blocked person owns:
  `NOT EXISTS (SELECT 1 FROM blocks WHERE (blocker_id = :a AND blocked_id = :b) OR (blocker_id = :b AND blocked_id = :a))`.
- **What reaches out.** Before one person notifies, mentions or adds another, ask `Service.Blocked(ctx, a, b)`. A friend
  request to someone who blocked its sender is stored, and must not notify.
- **The proof.** List the app's reads of other people in a `socialtest.BlockedFixture` (each list, page, count,
  notification and MCP tool) and call `socialtest.RunBlocked`: who blocked finds nothing of the other, and the person
  blocked gets the very answer they get of someone private who isn't their friend.

An app that shows people to nobody (kipitshare) stores no blocks: its `Repo` answers there are none.

### Shared spaces

A space is a couple's, a flat's, a trip's or another: a name, a kind, a first and a last day or none, and 50 members at
most. What an app keeps in it (money, papers, a plan) is the app's.

| Role | May |
|---|---|
| `viewer` | read, and leave |
| `editor` | also change the dates, and what the app keeps in it |
| `owner` | also rename it, change its kind, archive it, delete it, add and take out members, and give them roles |

- An owner adds **their own friends** (`not_friend`). Someone blocked, either way, is no friend, and the answer is the one
  about any stranger. A friendship or block that comes later leaves both in the space.
- A space keeps an owner: the last one makes someone else one before leaving or stepping down (`last_space_owner`). When
  their account is deleted, the editor who joined first becomes owner, else the viewer who did; with nobody left, the space
  goes (`Space.Without`, which the store's account deletion calls).
- To someone who isn't in it, a space doesn't exist (`ErrNotFound`); a member's role that is too low is `forbidden_role`,
  of the kind `social.ErrForbidden`: 403.
- Archiving folds it away and can be undone. It locks nothing.

## The `accounts` module

```sh
go get github.com/kipit-labs/kipitid/accounts
```

The account rules kipitid itself runs on, for an app's own accounts too (#74): the first admin with the setup token,
sign-up (invites, open registration, email verification), password sign-in, sessions and the sessions list, password
reset and change, [changing the email](#changing-the-email), bans, admins, deleting an account with the last-admin rule, passkeys, authenticator apps and
recovery codes, passwordless instances, recovery links, the audit log, and signing in at a provider (kipitid's outside
providers, an app's home provider). Go 1.26 or later; the rules and routes use the standard library only. Its UI is
[`@kipit-labs/accounts`](#the-kipit-labsaccounts-package).

| Package | What |
|---|---|
| `accounts` | `Service[U]` over the app's `Repo[U]`, where `U` is the app's user type, which embeds `Account`; the ports the app fills: `Hasher`, `Mailer`, `WebAuthn`, `Secrets` (sealing TOTP secrets), with the packages below or its own |
| `accountshttp` | `Mount`: the account routes and the session check for the app's own (`Protect`), on the module's `Service[U]` ([below](#serving-the-routes-accountshttp)) |
| `accountstest` | `Run`, the contract every adapter passes, and `RunKipitid` for an app's `Kipitid[U]` storage; `Fake`, an in-memory store; `Kipitid`, a fake kipitid world; fakes of the ports and a clock |
| `security` | `NewBcryptHasher(cost)`, a `Hasher` (0 is bcrypt's default); `NewSecrets(key)`, a `Secrets` (AES-256-GCM); `DeviceKey(secret, app)`, a `DeviceKey` for an app that stores none. Built with `golang.org/x/crypto/bcrypt` |
| `passkeys` | `New(appURL, name)`, a `WebAuthn`; `passkeystest.Authenticator`, a software passkey for tests. Built with go-webauthn |
| `smtp` | `New(Config)`, a `Mailer`; `smtptest`, a server for tests. Standard library only |

The last three are the adapters every kipit app needs. An app builds, and ships, only those it imports: one without
passkeys has no go-webauthn in its binary.

- **What is sealed or stored stays readable:** `security` opens the TOTP secrets, checks the passwords and `passkeys`
  reads the credentials that kipitfit, kipitrek, kipitchat, kipitshare and kipitspend stored with their own copies of
  these packages; tests hold values made by them. Losing or changing `NewSecrets`' key makes every authenticator app
  unusable (recovery codes and passkeys still work).
- **`smtp.Config.Security`** is `StartTLS` (587; refused when the server doesn't offer it), `TLS` (465), `None` (clear
  text, no password) or `Auto`: TLS on port 465, else STARTTLS, and a server that offers none gets nothing unless it is
  on this machine or `Insecure` is set. The password never travels in clear text, but to this machine. An email takes
  30 seconds at most.

```go
type User struct {
	accounts.Account
	Unit string // the app's own settings
}

svc := accounts.New[User](store, accounts.Options[User]{
	Account: func(u *User) *accounts.Account { return &u.Account },
	Hasher:  security.NewBcryptHasher(0), Mailer: mailer, Name: "kipitfit", AppURL: cfg.AppURL, Registration: cfg.Registration,
	Log: log,
})
```

Run one replica, and set `DeviceKey`: second steps, passkey ceremonies, TOTP setups, the setup token and, without
`DeviceKey`, the key signing device cookies live in memory. A store must keep the last-admin conditions atomic under
concurrent writes (one statement, SERIALIZABLE, or row locks: READ COMMITTED with a separate count is not enough), and
fill every field through every getter; `accountstest.Run` checks both. `New` panics without `Account`, `Hasher` or
`Name`. Every sign-in needs `accounts.WithClient` with the request's IP (`ErrNoClient` otherwise), and an app's own
way in (`NewSession`) is for accounts without a second factor: `StartSecondStep` for the others. Every way in and
every token check needs it too (setup, sign-up, invites, resets, recovery, passkeys, providers, `SignInHome`).
`State[U]`, `/api/me` and the admin's users list send the whole `U`: mark private fields `json:"-"`, and check with
`accountstest.NoSecrets`.

Admins are the `admin` group in `Account.Groups`; `Options.Groups` lists the groups an admin may give (admin alone by
default), `ReservedUsernames` adds the app's own names to the generic reserved ones. Emails, errors and the startup log name the app from `Options`
(`Name`, `Brand`, `Pitch`, `KeyName`, `RecoveryCommand`, `SetupTokenName`), never kipitid. A sign-in that finds a
second factor returns `*accounts.SecondStep`, never a session. Errors are `*accounts.Error` with a stable `Code`, all
listed in `accounts.Codes`, under the kinds `ErrNotFound`, `ErrConflict`, `ErrInvalid`, `ErrUnauthorized`,
`ErrForbidden` and `ErrLimited`; each code needs a translation in the app.

### Changing the email

`ChangeEmail` takes what any change to how the account signs in takes (the password, a recent second factor when it has
one), then mails a link to the new address; `ConfirmEmail`, signed in to the same account, makes the change and tells
the old address. Without a `Mailer` the change is made at once and the address is unverified. An account the home
provider signs in is refused (`at_provider`): its email is the provider's, and follows it at the next sign-in, unless
another account here has it.

From 0.3.0 an app adds:

1. `SetEmail` in its store (`UserRepo`): the email and its verified date, the account's reset links deleted in the same
   transaction, `ErrConflict` when another account has the email. No migration: the change waiting for its link is in
   memory, one replica as for the rest.
2. The page `/confirm-email` (`ConfirmEmail` of `@kipit-labs/accounts` 0.5.0), routed whether signed in or not: it shows
   the sign-in itself. An app composing its own account page adds `EmailSection`; `AccountPage` has it.
3. A translation of `invalid_email_change`, and of the audit kind `email_changed` where it shows its log.
4. Whatever of its own keeps the account's email (a copy in another table, a mailing list) read from the account.

### Signing in at a provider

The app runs the protocol (an app's home provider with the `client` module; kipitid's outside providers through the
`Federation` port) and hands the module an `accounts.Identity`: subject, email and whether the provider verified it,
name, `AuthTime`, whether the provider said admin and whether a second factor passed there (`MFA`, the home
provider's only), the ID token and SID. The module never takes an `amr` or an admin it didn't verify: a provider's sign-in is `ext`, its admin lasts for that session only (`Session.Admin`).

```go
svc := accounts.New[User](store, accounts.Options[User]{
	// …
	Home:     &accounts.Provider{Name: "kipitid", Issuer: cfg.KipitidURL},
	LocalOff: cfg.LocalOff, // the home provider is the only way in
	Kipitid:  world,        // accounts.Kipitid[User]: the app's synced kipitid people
})

u, token, err := svc.SignInHome(ctx, id) // after the client module verified the ID token
```

- `SignInHome` makes the account on the first sign-in (a person kipitid's sync brought joins with their email), or
  returns `*SecondStep`. An account made here with that email is `link_required`: `LinkHome` (its password) or
  `LinkHomeWithPasskey` (`LinkHomeOptions` first; the passkey alone with passwords off) hands it over, counted by
  the sign-in locks, and its password, passkeys, second factors and sessions go. A banned account is refused
  (`banned`), one linked already or meanwhile is `link_expired`.
- With `Kipitid`, kipitid's ban (`banned`) and sign-out everywhere (`sign_in_revoked`) refuse sign-ins and end the
  sessions signed in before them. A linked account owes kipitid a link (`Account.LinkOwed`, paid by `Linked`)
  before any session starts; `FinishLinks` pays those still owed, after a sync. An account the home provider makes
  while it isn't kipitid (no `Kipitid`), or links then, owes one too, so should the provider become kipitid, its sync never widens
  who sees the account's items before kipitid took them.
- `LocalOff` turns off the password, its change, passkey sign-in, setup token, sign-up, invites and resets
  (`local_login_off`).
- An account the home provider signs in is the provider's. It sets no password and never unlinks its home identity
  (`at_provider`), whatever password it had here. No admin here changes its admin, nor makes it a password or recovery
  link (`at_provider`): the provider's groups make it admin or not at
  each sign-in, the last admin too, and its older sessions follow. Deleting it, or changing its passkeys and second
  factors, needs a session whose sign-in at the provider (`AuthTime`; none said counts as long ago) is within
  `ReauthWindow` (10 minutes), whatever password or second factor it has: `reauth_required` otherwise. A sign-in
  waiting for its second factor is refused if kipitid banned the person or signed them out everywhere meanwhile.
- Its admin rights come through the provider's second factor: `Identity.MFA` (the ID token's `amr` holds `mfa`)
  makes the session pass `AdminAccess` for `AdminMFAWindow` (15 minutes) after `AuthTime`, then
  `reauth_required` (sign in at the provider again); without it, `provider_mfa_required` (the provider must ask for
  a second factor). With `Options.AdminMFAOptional`, a session without it is admin too: kipitid asks for the second
  factor of whoever has one, and says no one without is an admin unless its own `KIPITID_ADMIN_MFA` is `false`. It adds no second factor here (TOTP, passkeys: `at_provider`) and can't step up here; a local
  admin who links is admin the same way from then on.
- Storage: `IdentityRepo[U]` (`LinkFirstIdentity` links one identity per provider in the write itself, `LinkOwedIdentity` also
  marks the account owing kipitid a link, `JoinUser`,
  `SetProviderAdmin` with no last-admin condition, for the admin rows the provider made only (marked; an admin of the
  app's own stays one, and the app's, whatever it says): the last-admin condition of `SetGroup` and `DeleteUser` keeps
  one admin of the app's own, any admin for one of the provider's) and sessions
  keep `IDToken`, `SID` and `Admin`; `accountstest.Run` needs `Fixture.Issuer`, a provider the store has, takes
  the ids it names accounts and sessions with from `Fixture.NewID` (a store keyed by uuid: `uuid.NewString`), and
  `accountstest.RunKipitid` checks the app's `Kipitid[U]` storage, its `Fixture.Repo` being the Repo the app hands
  the service, leave path included (`DeleteUser` of the last linked admin, twice at once too, is refused).
- Outside providers (kipitid's): `StartExternal`, `StartExternalInvite`, `StartLink`, `StartConfirm` and
  `FinishExternal`, with `Options.Providers`, `Federation`, `ProviderCallback` and the `NeedsFresh` hook;
  `Identities` and `Unlink` for the account page.

### Leaving kipitid

An app takes itself off kipitid and keeps its people with one explicit step, `LeaveKipitid`. It asks kipitid nothing,
so it works once kipitid is gone. The app gives it a command, run in its container:

```go
link, err := svc.LeaveKipitid(ctx, email) // `myapp leave-kipitid ana@example.com`, the app still configured for kipitid
```

1. Back up the app's database and stop the app. (One left running lets nobody in from kipitid once the step is done, not
   even a sign-in already under way.)
2. Run the command in a container of its own, with the email of the person who will be admin:
   `docker compose run --rm <app> leave-kipitid ana@example.com`. They must have signed in to this app before.
3. Take kipitid out of the app's settings and start it. Started with kipitid still configured, it connects again:
   nothing is lost, run the command again.
4. Open the link (valid 24 h) and choose a password. Lost it? Before step 3, run the command again; after, the app's
   recovery command (`CommandRecoveryLink`) gives one.
5. On the people page, everyone marked *Pending* has no way in yet: *Password link* makes theirs. Someone who never
   signed in here has no address, so the admin copies them the link, and they type their email with it (unverified).
   With email on, the others can also use *Forgot your password?* themselves.

What it does, in one transaction:

- Everyone keeps their account, id and data. Whoever kipitid signed in is signed out, their agents disconnected.
- The person named is an admin of the app's own. Kipitid's other admins become members; the app's own admins stay.
- People banned at kipitid are banned in the app. An admin can lift it.
- Who each person was at kipitid is kept, under `accounts.LeftIssuer(issuer)`, which signs no one in.

**Coming back:** configure the same kipitid (same address) again and restart. `InitAuth` reconnects the app before its
first sync: people who set no password or passkey since sign in as before; the others are asked to link their account,
with that password or passkey, even if they changed their email here. Nobody gets a second account they can't link.

What an app wires:

- `Kipitid[U]`'s `Leave`, `Left` and `Rejoin` on its storage, checked by `accountstest.RunKipitid` (`KipitidFixture.Pull`,
  `Connected` and `Ban`). After `Leave` the sync's cursor is gone, so the app starts without kipitid.
- `Leave` answers `accounts.ErrNotOnKipitid`, changing nothing, when the app has no one from that issuer: it never
  connected, or is set up with another address.
- Its sync returns `accounts.ErrLeftKipitid`, writing nothing, while `Left`. The `client` module's `Puller` has no
  transaction of its own, so each write checks it in the write's: `UpsertUser`, `DeleteUser`, `RevokeSessions`,
  `SetCursor`, and the sync's friendships. The app's own friend changes keep working.
- The app's own queries leave the kept identities out (`accounts.IsLeftIssuer`): they are no way to sign in, and
  deleting an account that has no other deletes it for good.
- `ListUsers` lists people who never signed in while the app runs without kipitid.
- `InitAuth` runs before the first sync, and never from the command, which would reconnect the app.
- What it copied from kipitid (friends) becomes its own data.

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
| `ConnectionsList` | the viewer's requests, friends and sent requests, then the people they blocked |
| `BlockButton` `{person, relation, size?}`, `BlockedList` | block after a confirmation, or unblock; the people the viewer blocked (nothing while there are none). `ProfileHeader` and `ConnectionsList` have them already |
| `ProfileHeader` `{profile, meta?, actions?, headingLevel?}` | avatar, name (an `h2` unless `headingLevel` says), friend action, Block, why the posts are hidden |
| `VisibilityPicker` `{value, onChange, of, legend?, disabled?, describe?}` | only me / friends / everyone, `describe="all"` to describe each option; saving is the app's |
| `AppVisibility` `{value, kipitid, own, kept?, onChange, disabled?}` | who sees the person's posts in this app: "Same as kipitid", or the app's own choice (`onChange(null)` follows kipitid). `own` is any `visibility_from` but `kipitid`, `kept` is `link`: it then says kipitid can still make it stricter, and offers to keep it for good; saving is the app's. Show it only when connected to kipitid |
| `KudosButton` `{path, kudos, kudoed}` | the item's kudos toggle, its owner's too; counts come from the app's item |
| `CommentsPanel` `{path, ownerId, id?, plain?, className?}` | the item's comments and a box to add one (Enter sends); `plain` drops the card and title for the app's own container, where a `className` height keeps the box below a scrolling thread |
| `useNotJoined` | `(person) => "Not on <appName> yet"` when `person.joined === false`, else `undefined`: `ConnectionsList` and `ProfileHeader` show it, the app's own pickers of people too (`PersonRow`'s `meta`) |
| `usePicture` | `(person) => src`: where a person's picture is, for the app's own `PersonAvatar` and `PersonRow`; `undefined` without one. The package's components show it already |
| `useConnections`, `useProfile(id)`, `useAddFriend`, `useRemoveFriend`, `useBlocks`, `useBlock`, `useUnblock`, `useKudos(path)`, `useComments(path)`, `usePostComment(path)`, `useDeleteComment(path)` | the hooks behind them; `socialKeys` for invalidating |
| `ApiError`, `useErrorMessage` | the app's error JSON (`{error, code, params}`) and its message: the `social` catalog's, else the app's `errors.<code>` |
| `Person`, `Profile`, `Connections`, `Comment`, `Counts`, `Visibility`, `Relation`, `MaxComment` | the JSON, generated from the Go structs |

A friendship change or a block invalidates `socialKeys.all` (`["social"]`): every query of the package, and any of the app's own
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

## The `@kipit-labs/accounts` package

The account UI on the `accountshttp` routes, in `web/accounts/`: the signed-out pages, the account page, the admin's
members and invites, as React components and TanStack Query hooks, with an `en`/`fr` catalog. kipitid's own UI is
built on it. No router: the app routes, and hands the package its `navigate` and its paths.

```sh
pnpm add @kipit-labs/accounts @kipit-labs/kipitidy @tanstack/react-query i18next react-i18next sonner
```

```css
/* after tailwindcss and kipitidy's theme */
@import "@kipit-labs/accounts/accounts.css";
```

```tsx
import { AccountsProvider, accountsNamespace, accountsResources } from "@kipit-labs/accounts";

for (const [lng, bundle] of Object.entries(accountsResources)) i18n.addResourceBundle(lng, accountsNamespace, bundle);

<AccountsProvider
  appName="kipitfit" // {{app}} in the strings: "Welcome back to kipitfit."
  logo={<Logo />} // over the signed-out pages' card; the name alone without
  navigate={(href, o) => navigate(href, o)} // react-router's: links change page without a reload
  paths={{ forgotPassword: "/forgot", audit: (email) => `/admin/audit?email=${encodeURIComponent(email)}` }} // where they aren't the defaults
  fetcher={(url, init) => api(url, init)} // optional: the app's request function, throwing its own error class
  home={{ name: "kipitid", start: "/api/auth/oidc/start", account: "https://id.example.com/" }} // the home provider
  providers={false} // accountshttp.Options.ProvidersOff: no linked providers
  usernames={false} // accounts.Options.Usernames off
  onLanguage={(lng) => setLanguage(lng)} // the language picked on the account page, once saved
  agentScopes={{ read: t("agents.read"), write: t("agents.write") }} // accountshttp.Options.Agents: what each scope lets an AI agent do
  picture={(u) => u.picture && `/api/social/people/${u.id}/picture?v=${u.picture}`} // where an account's picture is, for the account page and the admin's people; without it, the generated avatar
  afterSignIn={() => null} // optional: a page to load once signed in, instead of staying in the app
>
```

**What the app provides**: a `QueryClientProvider` around it, i18next with the package's bundle added, kipitidy's
`TooltipProvider` and its `Toaster` mounted (errors and confirmations are sonner toasts), a route per page below, and
the server's `accountshttp` routes under `/api`. `paths` defaults to `/` (sign-in, and `home`,
where a sign-in, a sign-up and the setup land), `/register` and `/forgot-password`; without `audit`, a member's sheet has no link to the audit log.

**What the server says** comes from `GET /api/auth/state`, read once under `["auth"]`:

- what it turned off (`localOff`, `passwordsOff`, `emailEnabled`, `passkeys`, `registrationOpen`, `providers`), left
  out of the pages: no form when the home provider is the only way in, no password when passwords are off, an admin
  link to copy when there is no mail. A signed-out page the server turned off (`Setup` once set up, `Register` while
  sign-up is closed, `VerifyEmail` too, the others when only the home provider signs in) shows `Unavailable`
  instead of its form: "Not available here", with the home provider's sign-in when there is one.
- `atProvider`: the account signs in at the home provider alone, so the account page links to its account there
  instead of a password and second factors (the `atProvider` prop overrides it).
- `atKipitid`: that home provider is kipitid (`accounts.Options.Kipitid`), which keeps the account's name, language and
  friends for every app. So `ProfileSection` shows the name and language with a link to `home.account`, instead of
  fields the app would refuse to save, and leaving the app says they stay (`account.leaveKeepsKipitid`, after your
  own `leave*` texts: don't repeat it there). `useAtKipitid` says it for the app's own fields kipitid keeps.
- `adminAccess`: why this admin's session can't act as admin yet, as `AdminAccess` says. `AdminGate` follows it:
  `mfa_setup_required` adds a second factor, `step_up_required` confirms it's them, `reauth_required` and
  `provider_mfa_required` give a button to `home.start?prompt=login`, back to the page.

| Export | What |
|---|---|
| `SignIn`, `SecondStep` `{methods}`, `Setup`, `Register`, `VerifyEmail`, `AcceptInvite`, `ForgotPassword`, `ResetPassword` | the signed-out pages, one per route of the app's; `ResetPassword` also adds a passkey from a recovery link, and asks an account with no email for one |
| `ConfirmEmail` | the page of the link mailed to an account's new address, at `/confirm-email`, for the signed in and the signed out alike: it shows the sign-in first when there is none |
| `LinkAccount` | the link step: the home provider signed in someone with the email of an account made here (`link_required`); they link it with its password or one of its passkeys (`GET /api/auth/oidc/link` says whether it has one), or cancel. The page the app's callback sends a held sign-in to (the client module's `HoldLink`) |
| `Unavailable` | the signed-out pages' "not available here", for the app's own |
| `NewRecoveryCodes` | the recovery codes a sign-in's new passkey brought, over the page, before the sign-in goes on: mount it once |
| `AccountPage` `{before?, profile?, aside?, children?, usernameWarning?}` | the account page, one row per setting, changed in a dialog: profile, username, email, password, passkeys, authenticator app and recovery codes, linked providers, sessions, connected AI agents (with `agentScopes`), deletion |
| `ProfileSection`, `UsernameSection`, `EmailSection`, `PasswordSection`, `SecondFactors`, `Passkeys`, `AuthenticatorApp`, `RecoveryCodes`, `LinkedProviders`, `Sessions`, `Agents`, `DeleteAccount`, `AtProvider`, `StepUp`, `HomeSignInAgain` | its sections, for a page of the app's own |
| `ConnectAgent` | the page at `/connect-agent`, signed in, where an AI agent asks to connect (an app with an MCP server): signed out, show the sign-in there, which comes back |
| `AdminGate` | the admin pages' gate, as the state's `adminAccess` says, or as an admin request refused |
| `Members` | the admin's people in groups, admins, members and banned (search, who is pending, ban, admin and groups, password and recovery links, details) with the invites nobody used yet and the dialog that makes one; it takes `details={(user) => …}`, what the app adds to someone's details |
| `Shell`, `Form`, `ProofForm`, `ProviderButtons`, `OrDivider`, `Switch`, `PasswordInput`, `UsernameInput`, `Setting`, `ListState` | the pieces, for the app's own signed-out pages and settings |
| `useAuthState`, `useAtProvider`, `useAtKipitid`, `useMe`, `useSetMe`, `useUpdateMe`, `useSignOut` (on to the home provider's sign-out when the server answers a `redirect`), `useMFA`, `useIdentities`, `useStepUp`, `useApi`, `useFormat`, `useErrorMessage`, `useErrorToast` | the hooks behind them; `accountsKeys` for invalidating |
| `ApiError`, `isHttpError`, `codeOf`, `noteStepUp`, `noteSignedOut`, `describeUserAgent`, `isAdmin` | helpers for the app's global error handler, so its own requests do what the package's do |
| `Account`, `State`, `Invite`, `SessionView`, `MFAState`, … and every `Code*` | the JSON and error codes, generated from `accounts/wire.go` and `accountshttp/wire.go` |

**The slots**: the app's own account fields go in `AccountPage`'s slots: `profile` under name and language (a
`Setting` row per field, saved with `useUpdateMe` to the app's `UpdateMe` hook), `aside` under the ways to sign in,
`children` above the deletion, `before` over the title; `usernameWarning` is a text under the username. `useMe<User>()` and
`useUpdateMe<User>()` take the app's user type:

```tsx
function Units() {
  const me = useMe<User>();
  const update = useUpdateMe<User>(useErrorToast()(t("saveFailed")));
  return (
    <Setting label={t("unit")}>
      <Segmented value={me.unit} onValueChange={(unit) => update.mutate({ unit })}>…</Segmented>
    </Setting>
  );
}

<AccountPage profile={<Units />} aside={<Strava />} />
```

The page is made of kipitidy's `SettingsGroup` and `SettingRow`: a slot built with them looks like the rest. Any other
child of `profile` gets a row's padding and line. A section placed on a page of the app's own is a card by itself.

**Strings** are in the `accounts` namespace (`accountsNamespace`); to reword one, add the same key there after the
package's bundle (`addResourceBundle(lng, accountsNamespace, mine, true, true)`). An error shows the app's
`errors.<code>` (default namespace) when it has one, else the package's, else the server's message.

**Requests**: `fetcher` gets the full URL (`/api/...`); without it, the package fetches with the session cookie and
throws its `ApiError`. Either way it reads a failed request by its `status`, `code` and `params`. Its queries use the
keys `["auth"]`, `["mfa"]`, `["identities"]`, `["sessions"]` and `["admin", ...]`. Its mutations show their own toasts
(`meta: { error: false }` for an app whose cache shows them). Without the app's help, the package handles two
answers itself:

- **Signed out**: a 401 or `signed_out` (the session expired, or the second step waited too long) refetches
  `["auth"]`, so the app, which shows its sign-in when the state has no user, falls back to it. `noteSignedOut(qc, err)`
  does the same for the app's own requests.
- **Confirm it's you**: `step_up_required`, `confirm_required`, `reauth_required` or `provider_mfa_required` sets
  `["stepUp"]`, so `AdminGate` asks for it. `noteStepUp(qc, err)` does the same for the app's own admin pages.

Peers: kipitidy 0.24 or later (`SettingsGroup`, `SettingRow`), React 19, TanStack Query 5, i18next 26 and react-i18next 17, sonner 2.

Development, in `web/accounts/`: `pnpm install`, then `pnpm typecheck`, `pnpm lint`, `pnpm test`, `pnpm build`.
`pnpm types` regenerates `src/types.gen.ts` and `src/http.gen.ts` from the Go structs (tygo); CI fails when they are
stale (`pnpm types:check`). kipitid's `web/app` takes it from `web/accounts` (`file:../accounts`), not from npm:
`make ui-deps` builds it and installs it there.

Releases: a PR titled `chore(release): accounts-ui X.Y.Z` bumping `version` in `web/accounts/package.json`; merging it
tags `accounts-ui/vX.Y.Z`, publishes to npm and creates the GitHub release (`.github/workflows/release-accounts-ui.yml`).
The first version is published by hand: until then, the workflow tags nothing.

## Development

`make test`, `make cover` (race detector, coverage floors), `make lint` (golangci-lint, pinned; oxlint, tsc and vitest
for the app), `make e2e` (Playwright in Docker), each for the server and the `social`, `client` and `accounts` modules. `make docker` builds the
image. `make e2e` serves kipitid on port 8093 and its test app on 8094; `E2E_PORT=8193 make e2e` moves both (8193,
8194), for runs side by side. `conformance/run.sh` runs the OpenID Foundation's Config OP tests against this
checkout in Docker (ports 8443 and 8444), as `.github/workflows/conformance.yml` does weekly.
Basic OP isn't run: its tests send no PKCE, which kipitid requires ([design](docs/design.md), Gaps).

### Releases

The server's version is in `VERSION`. A release is a PR titled `chore(release): X.Y.Z` that changes only that file;
merging it tags the commit `X.Y.Z`, publishes `ghcr.io/kipit-labs/kipitid:X.Y.Z` and `:latest` for amd64 and arm64,
and creates the GitHub release (`.github/workflows/release.yml`). The version must be above the last plain `X.Y.Z`
tag; the modules' `social/vX.Y.Z`, `client/vX.Y.Z` and `accounts/vX.Y.Z` tags and the packages' `social-ui/vX.Y.Z` and `accounts-ui/vX.Y.Z` don't count. The
binary logs its version at start (`kipitid listening ... version=X.Y.Z`); a local `make build` or `make docker` takes
it from `VERSION`. The required `version` check (`.github/workflows/release-pr.yml`) fails a PR that changes `VERSION`,
`web/social/package.json`'s or `web/accounts/package.json`'s version, without the release title.

## License

[MIT](LICENSE)
