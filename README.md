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

Standard library only.

| Package | What |
|---|---|
| `social` | `Visibility`, `Relation`, `CanView`, `EffectiveVisibility`; `Service` (friend requests, profiles, who sees what) over the app's `Repo`; `Interactions` (kudos, comments) over its `InteractionRepo` |
| `socialtest` | `Run` and `RunInteractions`, the contract every adapter passes; `VisibilityCases` for feed SQL tests; `Fake`, an in-memory store |
| `socialhttp` | `Mount`: `/api/social/*`; `MountItems`: kudos and comments under an app's item route |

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

## Development

`make test`, `make cover` (race detector, coverage floor), `make lint` (golangci-lint, pinned).

## License

[MIT](LICENSE)
