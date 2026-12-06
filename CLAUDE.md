# MediaCloset

iOS app (`ios/`, SwiftUI, Swift 6) + Go GraphQL API (`api/`, gqlgen, deployed on Railway, data in Hasura). The iOS app is the API's only client. Setup and env vars: README.md.

## Commands

API (run from `api/`; tools are pinned in go.mod and run via `go tool`, nothing to install):

```bash
make run          # needs api/.env (copy .env.example; ENVIRONMENT=development locally)
make test         # go test -race ./...
make lint         # golangci-lint, config in .golangci.yml; must report 0 issues
make vuln         # govulncheck
make generate     # gqlgen; run after editing internal/graph/schema.graphql
gofmt -l .        # must print nothing
go test -race -run TestName ./internal/services/   # prefer single tests while iterating
```

iOS (unit tests only; Swift Testing in `ios/MediaClosetTests`):

```bash
xcodebuild test -project ios/MediaCloset.xcodeproj -scheme MediaCloset -configuration Debug \
  -destination 'platform=iOS Simulator,name=iPhone 17' \
  -only-testing:MediaClosetTests -parallel-testing-enabled NO CODE_SIGNING_ALLOWED=NO
```

Release build without secrets (to inspect the built Info.plist): add `-configuration Release MEDIACLOSET_API_ENDPOINT='https://example.invalid/query' MEDIACLOSET_API_KEY=placeholder`.

## Workflow

- Plan work as GitHub issues. One issue → one branch → one PR whose description starts `Closes #N`. Never merge PRs; the owner reviews and merges.
- PR descriptions are short and high-level: `## Summary` (2–4 sentences), `## Design decisions` (a few one-line bullets), `## Verified` (one line), optional `## Before testing`/`## Before merging`. No file-by-file detail.
- Parallel work goes in separate git worktrees. Don't switch branches in the main checkout: it's usually open in Xcode.
- CI must pass: the API workflow (fmt, vet, race tests, gqlgen drift, golangci-lint, govulncheck) and the iOS workflow (build + unit tests on Xcode 27.2). Both are path-filtered to `api/**` and `ios/**`.
- Every PR gets a Railway environment at `https://helpful-emotion-mediacloset-pr-<N>.up.railway.app`; it disappears on merge.

## Conventions and gotchas

**Secrets**
- Never print secret values from `api/.env`, `ios/Configs/*.secrets.xcconfig`, or Railway. Compare or check them in-shell (lengths, equality), and never commit them.
- iOS endpoint and key come only from the build configuration: `Configs/Development.xcconfig` (Debug) and `Configs/Production.xcconfig` (Release) `#include?` the gitignored `Local`/`Production.secrets.xcconfig`. See SECRETS_SETUP.md.
- In `.xcconfig` files `//` starts a comment: write URLs as `https:/$()/host/query`.

**API**
- Don't edit `internal/graph/generated.go` or `model/models_gen.go`; change `schema.graphql` and run `make generate`. Resolver signatures are rewritten by gqlgen.
- Config is validated at startup (`internal/config`): `ENVIRONMENT` defaults to `production`, only `development`/`production` are valid, and `MINIMUM_IOS_VERSION` must be a plain version. Development mode enables the playground and introspection.
- Every `/query` request needs `X-API-Key`; signed-in operations need `Authorization: Bearer <jwt>` (HS256, issuer and expiry required). Login codes are single-use via one atomic Hasura update.
- Errors shown to clients go through the GraphQL error presenter; upstream and internal errors are masked. Keep log lines free of tokens and emails.
- Tests use fake Hasura/HTTP servers; never hit real Hasura, SES or third-party APIs in tests.

**iOS**
- Swift 6 language mode with `MainActor` default isolation. Mark pure models, networking and decoding helpers `nonisolated`; long work like network calls and image compression is `@concurrent`. Avoid `@unchecked Sendable` (the one exception is the barcode capture session, documented in place).
- View models and managers use `@Observable`, injected with `.environment(_:)`.
- Log with `os.Logger` (`Logger.networking`, `.auth`, `.secrets`, `.images`, `.ui`), never `print`. Mark user data `privacy: .private`.
- Only the subfolders of `ios/MediaCloset/` (Views, Networking, Models, ViewModels, Services) are file-system-synchronized groups: new files there need no pbxproj edit. Keep pbxproj edits minimal and run `plutil -lint` on it afterwards.
- The build number is set from the git commit count by `ios/scripts/set-build-number.sh`. The version is `MARKETING_VERSION`.
- Keep `PrivacyInfo.xcprivacy` in sync with any new data collection or required-reason API.

**Simulators**
- Run one `xcodebuild test` at a time and only unit tests; parallel UI-test runs have stalled and crashed simulators here.
- Use a dedicated simulator for automated runs, not the one the developer has open: test runs turn off its hardware-keyboard setting.
