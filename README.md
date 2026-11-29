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

**Status: phase 0.** The shared social rules are here; the server comes next. See [docs/design.md](docs/design.md).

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

`make test`, `make cover` (race detector, coverage floor), `make lint` (golangci-lint, pinned).

## License

[MIT](LICENSE)
