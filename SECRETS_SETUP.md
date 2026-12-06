# iOS API Configuration

The iOS app needs two values: the MediaCloset API **endpoint** and **API key**. Both come from the build configuration and are embedded in the app's Info.plist at build time. There is no other source: no Keychain copy, no scheme environment variables, no localhost fallback. What you build is what the app uses.

## How it fits together

| Build | Used for | Settings file (committed) | Values from (gitignored) |
|---|---|---|---|
| **Debug** | Xcode Run, simulator, CI | `ios/Configs/Development.xcconfig` | `ios/Configs/Local.secrets.xcconfig` |
| **Release** | Archive, TestFlight, App Store | `ios/Configs/Production.xcconfig` | `ios/Configs/Production.secrets.xcconfig` |

- Each committed `.xcconfig` sets empty placeholders, then includes its secrets file *if it exists* (`#include?`). A clean clone builds without any secrets.
- `ios/MediaCloset/Info.plist` maps the build settings `MEDIACLOSET_API_ENDPOINT` and `MEDIACLOSET_API_KEY` into Info.plist. `SecretsManager` reads them from there.
- Debug builds use the bundle ID `com.alephnode.MediaCloset.dev` and show as **MediaCloset Dev**, so they install side by side with Release builds.
- The **Check API configuration** build phase validates both values. It fails Release builds when a value is missing or malformed, and only warns for Debug builds (so CI can build without secrets).

## Setup

From `ios/`:

```bash
./scripts/setup-secrets.sh   # copies both .example files if the real ones don't exist yet
```

Then edit:

- `Configs/Local.secrets.xcconfig`: your Debug endpoint and API key
- `Configs/Production.secrets.xcconfig`: the production endpoint and API key (needed only to archive Release builds)

### ⚠️ Writing URLs in xcconfig files

`//` starts a comment in xcconfig files, so `https://host/query` is read as `https:`. Insert an empty variable between the slashes:

```xcconfig
MEDIACLOSET_API_ENDPOINT = https:/$()/helpful-emotion-production.up.railway.app/query
```

If you get this wrong, the build warns (Debug) or fails (Release), and the app's debug screen (Profile → Developer → API Debug) explains the problem.

## Switching servers (local, Railway PR environment, production)

Keep one line per server in `Local.secrets.xcconfig`, uncomment exactly one, then rebuild (⌘R):

```xcconfig
// Local API (`make run` in api/)
// MEDIACLOSET_API_ENDPOINT = http:/$()/localhost:8080/query

// Railway PR environment (URL is in the Railway bot comment on the PR)
MEDIACLOSET_API_ENDPOINT = https:/$()/helpful-emotion-mediacloset-pr-21.up.railway.app/query

// Production
// MEDIACLOSET_API_ENDPOINT = https:/$()/helpful-emotion-production.up.railway.app/query
```

No Keychain reset is needed; the app always uses the values from the latest build.

## Security notes

- Never put secrets in the Xcode scheme. The shared scheme is committed so CI can use it.
- `*.secrets.xcconfig` files are gitignored. Only the `.example` files are committed.
- The API key is embedded in the app binary, so treat it as a client identifier, not a strong secret. Real protection comes from per-user JWT auth and rate limiting in the API.
- Rotating the key: change `API_KEY` on Railway, update both secrets files, rebuild.

## Related

- [README](README.md): full setup for the API and app.
- [api/DEPLOYMENT.md](api/DEPLOYMENT.md): Railway variables and PR environments (handy endpoints for `Local.secrets.xcconfig`).
