# kipitid

Design doc: `docs/design.md` — read before architectural changes. Roadmap in "Phases".

The repo will hold the kipitid server (one Go binary, SQLite, the React app embedded; not started) and the Go modules
the apps import, each with its own `go.mod` so an app pulls in nothing else:
- `social/`: the friend, visibility, kudos and comment rules (`social`), the contract every storage adapter passes and
  an in-memory store (`socialtest`), the shared `/api/social/*` routes (`socialhttp`).
- `web/social/`: `@kipit-labs/social`, the React UI on those routes; its JSON types are generated from `social` (tygo),
  so a changed JSON field means `pnpm types` there. Done when its `typecheck`, `lint`, `test`, `build` and
  `types:check` scripts pass.
- `client/`: connecting an app to kipitid (later).

## Rules
- `social` is standard library only and stays on Go 1.22 (apps must not need a newer toolchain), enforced by depguard in `.golangci.yml`; never `//nolint` it, fix the import. The
  rules (`social` itself) know nothing of HTTP or test helpers.
- The rules live in `social`; storage stays in each app (its SQL, migrations, feed query), behind `social.Repo` and
  `social.InteractionRepo`. Adapters return or wrap `social.ErrNotFound` / `social.ErrConflict`.
- JSON types, their consts and the error codes live in `social/wire.go` and nothing else does: the UI generates its
  TypeScript from that file.
- User-facing errors are `*social.Error` with a stable `code`, listed in `social.Codes`; the apps map them to their
  own error type and translate each code. A new code is a change the apps must follow.
- Sessions and the error JSON stay the app's: `socialhttp.Options` brings `CurrentUser` and `WriteError`. App data
  (hike counts, records…) never comes in.
- A renamed or removed exported type, route or JSON field is `feat!:`/`fix!:`, and the PR says what each app must
  change. Modules are tagged on their own (`social/v0.1.0`).
- Files stay under 500 lines (revive); split by concern, not by size. Comments only for the why.

## Testing
A change is done when `make cover` and `make lint` pass, run, not assumed.

| Layer | Where | Covers |
|---|---|---|
| Unit | `social/*_test.go`, on `socialtest.Fake` | the rules, edge cases, storage failures |
| Adapter contract | `socialtest.Run`, `socialtest.RunInteractions` (run here on the fake, in each app on its store) | what every `Repo` / `InteractionRepo` must do |
| Feed visibility | `socialtest.VisibilityCases` (checked against `CanView` here, against each app's feed SQL there) | who sees what, in Go and in SQL alike |
| HTTP contract | `social/socialhttp/*_test.go` (`httptest`) | routes, status, JSON bodies, signed-out access |

- Write the test first and watch it fail for the right reason. Table tests.
- Never weaken, skip or delete a test, add `//nolint`, or lower `COVERAGE_FLOOR` to get green.
- Tests are deterministic: no sleeps, no real network; races are staged by wrapping the fake.
- `COVERAGE_FLOOR` (Makefile) only goes up: raise it when coverage does.

## Commands
`make test` / `make cover` / `make lint`.
