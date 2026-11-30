# Signing in to other apps with kipitid

kipitid is an OpenID Connect provider for any app that speaks it. These recipes connect Immich, Jellyfin, Forgejo
and Grafana: the client to add to kipitid, the app's settings, and how the app's admins come from kipitid's groups.
The [README](../README.md#apps-openid-connect) has the client fields; [generic-oidc.md](generic-oidc.md) the design.

Throughout, kipitid is at `https://id.example.com` (`KIPITID_APP_URL`, the issuer), with `KIPITID_SECRET_KEY` set.

## What every app needs

- **A client.** Add it on the admin pages (*Apps* › *Add an app*, which makes the secret and shows it once) or in
  `KIPITID_CLIENTS` with a secret from `openssl rand -base64 32`. Each recipe gives the client as JSON; the panel has
  the same fields. `profile` is `oidc` for all of them.
- **PKCE with S256.** kipitid refuses any authorization request without it, from every client. Each app below sends
  it (some only from a version on, or with a setting): an app that doesn't can't sign in to kipitid.
- **Redirect URIs matched exactly,** `https` only (`http` on localhost). An app's own scheme (`app.example:/cb`) is
  for public clients only; the Immich recipe goes round it.
- **Discovery** at `https://id.example.com/.well-known/openid-configuration`. An app without discovery takes the
  endpoints one by one: `/oidc/authorize`, `/oidc/token`, `/oidc/userinfo`, `/oidc/keys`, `/oidc/end_session`.
- **Claims** come in the ID token (and userinfo): `sub` (stable, never reused), with `email` `email`,
  `email_verified`; with `profile` `name`, `preferred_username` (the kipitid username); with `groups` `groups`, a JSON
  array.
- **Groups.** A client's `groups` names its groups: `"groups": ["admin", "user"]` on the `jellyfin` client lets an
  admin put people in `jellyfin:admin` and `jellyfin:user` (*People* › a person › *App groups*). An app sees kipitid's
  `admin` and its own groups, never another app's. `admin` and `<client>:admin` come only from a sign-in that passed
  kipitid's second factor: give a client that maps admins `"mfa": true`, so its admins always pass one, or an admin
  signing in without one is a member there.
- **`restricted`** lets in only kipitid's admins and the members of the app's groups; anyone else gets a kipitid page
  saying they have no access.

## Immich

Immich 1.132 or later: it sends PKCE from that version, on its own, when discovery offers S256 (kipitid's does).

```json
{"id": "immich", "profile": "oidc", "name": "Immich", "secrets": ["…"],
 "redirectURIs": ["https://photos.example.com/auth/login", "https://photos.example.com/user-settings",
                  "https://photos.example.com/api/oauth/mobile-redirect"]}
```

In Immich, *Administration* › *Settings* › *Authentication Settings* › *OAuth*:

| Setting | Value |
|---|---|
| Issuer URL | `https://id.example.com` |
| Client ID, Client Secret | `immich`, the secret |
| Token endpoint auth method | either: kipitid takes `client_secret_post` and `client_secret_basic` |
| Scope | `openid email profile` (the default) |
| ID token signing algorithm | `RS256` (the default); the profile signing algorithm stays `none` |
| Storage label claim | `preferred_username` (the default) |
| Role claim | `immich_role` (the default), which kipitid doesn't send: roles stay Immich's own |
| Auto register | on, to make an Immich account at the first sign-in |
| Mobile redirect URI override | on, with `https://photos.example.com/api/oauth/mobile-redirect` |

- **The phone app.** Immich's app wants `app.immich:///oauth-callback`, its own scheme, which kipitid takes only from
  a client without a secret. The override sends kipitid's code to `/api/oauth/mobile-redirect` instead, which hands it
  to the app.
- **Admins** are set in Immich (*Administration* › *Users*). Don't point the role claim at `groups`: Immich makes an
  admin of a value exactly `admin` only, so kipitid's admins would be Immich admins, and every other account would be
  made a plain user at each sign-in, Immich's own admins included.
- **Immich links a sign-in to an existing Immich account with the same email.** On a kipitid where anyone may sign up
  without email (`KIPITID_REGISTRATION_ENABLED=true` and no `KIPITID_SMTP_HOST`), an address is never checked: someone
  could sign up with the email of an Immich account made before kipitid and get into it. Keep registration closed
  (invites only), or turn email on, which verifies each address.

## Jellyfin

With the [SSO plugin](https://github.com/9p4/jellyfin-plugin-sso) (4.x), which always sends PKCE.

```json
{"id": "jellyfin", "profile": "oidc", "name": "Jellyfin", "secrets": ["…"],
 "redirectURIs": ["https://jellyfin.example.com/sso/OID/redirect/kipitid"],
 "groups": ["admin", "user"], "restricted": true, "mfa": true}
```

In Jellyfin, *Dashboard* › *Plugins* › *SSO-Auth*, an OpenID provider named `kipitid` (the name ends the redirect
URI):

| Setting | Value |
|---|---|
| OpenID Endpoint (`OidEndpoint`) | `https://id.example.com` |
| Client ID, Secret | `jellyfin`, the secret |
| Enabled | on |
| Enable Authorization (`EnableAuthorization`) | on |
| Roles | `jellyfin:user` |
| Admin Roles | `jellyfin:admin` |
| Role Claim | `groups` |
| Scopes (`OidScopes`) | `email`, `groups` (the plugin asks `openid profile` itself) |
| Scheme Override | `https`, behind a reverse proxy: the plugin builds the redirect URI from the request it gets |

- **The sign-in button** goes in *Dashboard* › *General* › *Branding* › *Login disclaimer*, as the plugin's README
  shows: a form to `https://jellyfin.example.com/sso/OID/start/kipitid`.
- **Who gets in:** with the client `restricted`, kipitid's admins and whoever is in `jellyfin:user` or
  `jellyfin:admin`. Jellyfin's admins are `jellyfin:admin`. Authorization is set again at each sign-in, so taking
  someone out of the group in kipitid takes their rights away in Jellyfin at their next one.
- **`mfa`:** `jellyfin:admin` comes only from a sign-in that passed a second factor. Without `"mfa": true`, an admin
  signing in with a password alone would be made a plain user.
- **The plugin finds Jellyfin's account by username** (`preferred_username`), not by `sub`:
  - A rename in kipitid makes a new, empty account in Jellyfin. Rename the person in Jellyfin first, then in kipitid.
  - An account made in Jellyfin before the plugin goes to the kipitid account with the same username. kipitid never
    gives a name to two people, but it can't know who held it in Jellyfin: pick the names in kipitid before turning
    the plugin on, or check them against Jellyfin's users. `restricted` keeps anyone not added to a group out.

## Forgejo (and Gitea)

**Forgejo** 8.0 or later sends PKCE for an *OpenID Connect* source on its own. **Gitea** doesn't, in any release so
far (its change, [go-gitea/gitea#38202](https://github.com/go-gitea/gitea/pull/38202), is still open): kipitid
refuses its sign-ins, and these settings work for it once it does.

```json
{"id": "forgejo", "profile": "oidc", "name": "Forgejo", "secrets": ["…"],
 "redirectURIs": ["https://git.example.com/user/oauth2/kipitid/callback"],
 "groups": ["admin"], "mfa": true}
```

In Forgejo, *Site administration* › *Identity & access* › *Authentication sources* › *Add authentication source*:

| Field | Value |
|---|---|
| Authentication type | OAuth2 |
| Authentication name | `kipitid` (it ends the redirect URI) |
| OAuth2 provider | OpenID Connect |
| Client ID (Key), Client Secret | `forgejo`, the secret |
| OpenID Connect Auto Discovery URL | `https://id.example.com/.well-known/openid-configuration` |
| Additional scopes | `email profile groups` |
| Claim name providing group names | `groups` |
| Group claim value for administrator users | `forgejo:admin` |

In `app.ini`:

```ini
[oauth2_client]
ENABLE_AUTO_REGISTRATION = true
USERNAME = preferred_username
ACCOUNT_LINKING = login
```

- Forgejo keys the link on `sub`, so a rename in kipitid doesn't make a new user (Forgejo keeps the name it took).
- `ACCOUNT_LINKING = login` asks for the existing Forgejo account's password before linking it; never `auto`, which
  links by email alone.
- Admins are `forgejo:admin`, with `"mfa": true` so they always come with it. Forgejo sets the admin flag from the
  claim at each sign-in.

## Grafana

Grafana's generic OAuth, with `use_pkce` on. It has no discovery: the endpoints are written out.

```json
{"id": "grafana", "profile": "oidc", "name": "Grafana", "secrets": ["…"],
 "redirectURIs": ["https://grafana.example.com/login/generic_oauth"],
 "groups": ["admin", "editor", "viewer"], "restricted": true, "mfa": true}
```

In `grafana.ini` (or the matching `GF_AUTH_GENERIC_OAUTH_*` variables):

```ini
[auth.generic_oauth]
enabled = true
name = kipitid
client_id = grafana
client_secret = …
scopes = openid profile email groups
auth_url = https://id.example.com/oidc/authorize
token_url = https://id.example.com/oidc/token
api_url = https://id.example.com/oidc/userinfo
use_pkce = true
login_attribute_path = preferred_username
email_attribute_path = email
name_attribute_path = name
groups_attribute_path = groups
role_attribute_path = contains(groups[*], 'grafana:admin') && 'Admin' || contains(groups[*], 'grafana:editor') && 'Editor' || contains(groups[*], 'grafana:viewer') && 'Viewer'
role_attribute_strict = true
allow_sign_up = true
```

- **Roles:** `grafana:admin`, `grafana:editor`, `grafana:viewer`, set again at each sign-in. With
  `role_attribute_strict`, someone in none of them is refused by Grafana; with the client `restricted`, kipitid
  refuses them first, except kipitid's admins, who need a `grafana:` group too. Server admin is
  `'GrafanaAdmin'` in the path, with `allow_assign_grafana_admin = true`.
- **`mfa`:** `grafana:admin` comes only from a sign-in that passed a second factor, and `"mfa": true` makes every
  sign-in pass one.
- Grafana finds its user by kipitid's `sub`; leave `oauth_allow_insecure_email_lookup` off.
- Grafana doesn't check the ID token's signature unless `validate_id_token = true` and
  `jwk_set_url = https://id.example.com/oidc/keys` are set: set them.
