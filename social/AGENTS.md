# Social module

For `social/` and `web/social/`.
Read with the root `AGENTS.md`, whose rules hold here too (security, testing, files under 500 lines).

## Rules
- `social` is standard library only and stays on Go 1.22 (apps must not need a newer toolchain), enforced by depguard
  in `.golangci.yml`; never `//nolint` it, fix the import. The rules (`social` itself) know nothing of HTTP or test
  helpers.
- The rules live in `social`; storage stays in each app (its SQL, migrations, feed query), behind `social.Repo` and
  `social.InteractionRepo`. Adapters return or wrap `social.ErrNotFound` / `social.ErrConflict`.
- The shared spaces are a package of their own (`social/spaces`, its codes in `spaces.Errors`), so an app without them
  has nothing to store or translate.
- JSON types, their consts and the error codes live in `social/wire.go` and nothing else does: the UI generates its
  TypeScript from that file. The same goes for `accounts/wire.go` and `accounts/accountshttp/wire.go`
  (`TestWireCodesAreCodes` checks their codes are the `Codes`).
- User-facing errors are `*social.Error` with a stable `code`, listed in `social.Codes`; the apps map them to their
  own error type and translate each code. A new code is a change the apps must follow.
- Sessions and the error JSON stay the app's: `socialhttp.Options` brings `CurrentUser` and `WriteError`. App data
  (hike counts, records…) never comes in.
- A renamed or removed exported type, route or JSON field is `feat!:`/`fix!:`, and the PR says what each app must
  change. Modules are tagged on their own (`social/v0.1.0`).

## Test layers
| Layer | Where | Covers |
|---|---|---|
| Unit | `social/*_test.go`, on `socialtest.Fake` | the rules, edge cases, storage failures |
| Adapter contract | `socialtest.Run`, `socialtest.RunInteractions` (run here on the fake, in each app on its store) | what every `Repo` / `InteractionRepo` must do |
| Spaces | `spaces/spaces_test.go`; `spacestest.Run` on the fake here, on each store there | who may do what in a space; what every store of them must do |
| Feed visibility | `socialtest.VisibilityCases` (checked against `CanView` here, against each app's feed SQL there) | who sees what, in Go and in SQL alike |
| HTTP contract | `social/socialhttp/*_test.go` (`httptest`) | routes, status, JSON bodies, signed-out access |
