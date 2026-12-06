# MediaCloset

A personal iOS app for cataloging a physical media collection: VHS tapes, vinyl records and cassettes. It does barcode scanning, metadata lookup and cover art.

- **iOS app** (`ios/`): SwiftUI, Swift 6, iOS 17.5+.
- **API** (`api/`): Go GraphQL server (gqlgen) that the app talks to. It handles sign-in, lookups against OMDB, MusicBrainz, Discogs and iTunes, image uploads to S3, and storage through Hasura. Deployed on Railway.
- **Hasura** (hosted): the GraphQL database layer. Only the API talks to it.

```
MediaCloset/
├── api/              Go GraphQL API (see api/DEPLOYMENT.md)
├── ios/              SwiftUI app (see SECRETS_SETUP.md)
├── documentation/    How-tos, e.g. changing the API schema end to end
└── .github/          CI workflows and Dependabot
```

## Requirements

| | Version |
|---|---|
| Go | 1.27+ (`go.mod` pins the toolchain; `go` downloads it if needed) |
| Xcode | 27.2 (CI uses the same version) |
| iOS deployment target | 17.5 |
| Swift | 6 language mode, `MainActor` default isolation |

Dev tools (gqlgen, golangci-lint, govulncheck) are pinned as `tool` directives in `api/go.mod` and run with `go tool`. There's nothing to install globally.

## Quick start

### 1. Run the API

```bash
cd api
cp .env.example .env     # then fill in the values below
make run                 # http://localhost:8080
```

| Variable | Required | Notes |
|---|---|---|
| `ENVIRONMENT` | | `development` or `production`. **Defaults to `production`**; any other value stops startup. Use `development` locally: it enables the GraphQL playground at `/` and introspection. |
| `API_KEY` | ✅ | Every `/query` request must send it as `X-API-Key`. |
| `JWT_SECRET` | ✅ | Signs session tokens. Generate with `openssl rand -base64 48`. |
| `HASURA_ENDPOINT`, `HASURA_ADMIN_SECRET` | ✅ | Hasura GraphQL URL and admin secret. |
| `OMDB_API_KEY` | ✅ | Movie metadata ([get a key](https://www.omdbapi.com/apikey.aspx)). |
| `DISCOGS_CONSUMER_KEY`, `DISCOGS_CONSUMER_SECRET` | | Album barcode lookup (Discogs → Settings → Developers). |
| `LASTFM_API_KEY` | | Read by config but not used yet. |
| `AWS_REGION`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` | | S3 cover uploads and SES login emails. Region defaults to `us-east-1`. |
| `AWS_SES_FROM_EMAIL` | | Sender for login code emails. In `development` the code is also printed to the server log, so local sign-in works without SES. |
| `S3_BUCKET`, `S3_URL_PREFIX` | | Where uploaded cover images go. |
| `MINIMUM_IOS_VERSION` | | Oldest app version allowed (default `1.0.0`; must be 1–3 dot-separated numbers or startup fails). Older apps show a force-update screen. |
| `FORCE_UPDATE_MESSAGE`, `APP_STORE_URL` | | Text and link for that screen. |
| `PORT`, `ENABLE_RATE_LIMIT`, `ENABLE_CACHE` | | Defaults: `8080`, `true`, `false`. |

Check it's up:

```bash
curl http://localhost:8080/health
curl -X POST http://localhost:8080/query \
  -H "Content-Type: application/json" -H "X-API-Key: $API_KEY" \
  -d '{"query":"{ health { status version } }"}'
```

Only `GET /health` (and, in development, the playground at `GET /`) works without the API key. Signed-in operations also need `Authorization: Bearer <token>` from the `requestLoginCode` → `verifyLoginCode` email sign-in flow.

### 2. Run the iOS app

```bash
cd ios
./scripts/setup-secrets.sh          # creates the gitignored Configs/*.secrets.xcconfig files
# edit Configs/Local.secrets.xcconfig:
#   MEDIACLOSET_API_ENDPOINT = http:/$()/localhost:8080/query
#   MEDIACLOSET_API_KEY = <same value as API_KEY>
open MediaCloset.xcodeproj           # then ⌘R
```

Write URLs as `https:/$()/host/...`: `//` starts a comment in `.xcconfig` files. The endpoint is built into the app, so rebuild after changing it. [SECRETS_SETUP.md](SECRETS_SETUP.md) explains Debug vs Release config, and pointing the app at a Railway PR environment.

A clean clone builds without any secrets files: Debug builds just warn and the app shows a configuration message.

## Testing and checks

**API** (from `api/`):

```bash
make test     # go test -race ./...
make lint     # golangci-lint (config: .golangci.yml)
make vuln     # govulncheck
make generate # regenerate gqlgen code after editing internal/graph/schema.graphql
```

**iOS** (unit tests, Swift Testing):

```bash
xcodebuild test -project ios/MediaCloset.xcodeproj -scheme MediaCloset \
  -destination 'platform=iOS Simulator,name=iPhone 17' \
  -only-testing:MediaClosetTests -parallel-testing-enabled NO CODE_SIGNING_ALLOWED=NO
```

Or ⌘U in Xcode.

**CI** (GitHub Actions) runs on pull requests:
- **API workflow** (changes under `api/`): format, vet, tests, gqlgen drift check, golangci-lint and govulncheck.
- **iOS workflow** (changes under `ios/`): builds the app and runs the unit tests on Xcode 27.2.

Dependabot keeps Go modules, the Docker base image and Actions up to date.

## Deploying and releasing

- **API:** Railway deploys `main` automatically, and each PR gets its own environment at `helpful-emotion-mediacloset-pr-<N>.up.railway.app`. See [api/DEPLOYMENT.md](api/DEPLOYMENT.md).
- **iOS:** Archive in Xcode (Release reads `Configs/Production.secrets.xcconfig`) and upload with the Organizer. The version is `MARKETING_VERSION` (currently 1.0.0). The build number is set automatically from the git commit count. Keep the App Privacy answers in App Store Connect in line with `ios/MediaCloset/PrivacyInfo.xcprivacy`.

## More docs

- [SECRETS_SETUP.md](SECRETS_SETUP.md): iOS API endpoint and key configuration.
- [api/DEPLOYMENT.md](api/DEPLOYMENT.md): Railway setup, variables, troubleshooting, rollback.
- [documentation/how_to_perform_an_api_update.md](documentation/how_to_perform_an_api_update.md): changing a field end to end (database → Hasura → API → iOS).
- [CLAUDE.md](CLAUDE.md): commands and conventions for working in this repo with Claude Code.

The GraphQL schema itself is the reference for queries and mutations: [`api/internal/graph/schema.graphql`](api/internal/graph/schema.graphql).

## Acknowledgments

[OMDB](https://www.omdbapi.com/) · [MusicBrainz](https://musicbrainz.org/) · [Discogs](https://www.discogs.com/) · [iTunes Search API](https://performance-partners.apple.com/search-api) · [Hasura](https://hasura.io/)

## License

Private project. All rights reserved.
