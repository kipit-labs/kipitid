# @kipit-labs/social

The friends, kudos and comments UI on the shared `/api/social/*` routes: React components, TanStack Query hooks and an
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
| `ConnectionsList` | the viewer's requests, friends and sent requests, then the people they blocked; a friend's row leads to their profile, where unfriending is |
| `BlockButton` `{person, relation, size?}`, `BlockedList` | block after a confirmation, or unblock; the people the viewer blocked (nothing while there are none). `ProfileHeader` and `ConnectionsList` have them already |
| `ProfileHeader` `{profile, meta?, actions?, headingLevel?}` | avatar, name (an `h2` unless `headingLevel` says), friend action, a “⋯” menu to unfriend or block, why the posts are hidden |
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


Part of [kipitid](https://github.com/kipit-labs/kipitid): the routes and the rules behind this UI are the Go module `github.com/kipit-labs/kipitid/social`.
