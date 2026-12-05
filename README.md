# MediaCloset

A personal iOS inventory app for tracking your physical media collection (VHS tapes, records, and more).

## Overview

MediaCloset helps you catalog and organize your physical media collection with automatic metadata fetching, barcode scanning, and cover art retrieval. The app consists of:

- **iOS App**: Native SwiftUI interface for browsing and adding media to your collection
- **Go GraphQL API**: Backend service that handles business logic, external API integrations, and data persistence
- **Hasura**: GraphQL database layer for data storage and queries

## Architecture

```
MediaCloset/
├── api/              # Go GraphQL API backend
├── ios/              # iOS SwiftUI application
└── shared/           # common docs, infrastructure, etc.
```

### Technology Stack

**Backend (Go API):**
- Go 1.26+
- GraphQL (gqlgen)
- External APIs: OMDB, MusicBrainz, Discogs, iTunes
- Hasura GraphQL Engine (database layer)

**Frontend (iOS):**
- Swift 5.9+
- SwiftUI
- iOS 17.0+
- Xcode 15.0+

## Project Structure

### `/api` - Go GraphQL API

The backend API server that acts as a proxy and business logic layer between the iOS app and external services.

**Key Features:**
- Auto-fetches movie posters from OMDB
- Auto-fetches album cover art from MusicBrainz
- Barcode lookup for albums (Discogs, iTunes)
- Input validation and error handling
- GraphQL mutations and queries

**Quick Start:**

```bash
cd api

# Set up environment variables
cp .env.example .env
# Edit .env with your API keys:
# - OMDB_API_KEY
# - DISCOGS_TOKEN
# - HASURA_ENDPOINT
# - HASURA_ADMIN_SECRET
# - API_KEY
# Keep ENVIRONMENT=development for local work (already set in .env.example)

# Run the server
make run
# Server will start on http://localhost:8080
# GraphQL playground: http://localhost:8080/ (development only)
```

> **Local `/query` calls need the API key.** Every request to `/query` must send an `X-API-Key` header matching `API_KEY`, in development as well as production. Only `GET /health` and, in development, the playground page at `GET /` are open. In the playground, add the header in the Headers panel, e.g. `{"X-API-Key": "your_secure_api_key_here"}`. With curl:
>
> ```bash
> curl -X POST http://localhost:8080/query \
>   -H "Content-Type: application/json" \
>   -H "X-API-Key: $API_KEY" \
>   -d '{"query":"{ __typename }"}'
> ```

> 💡 **Tip:** A `Makefile` is provided for common development workflows. Run `make help` to see all available commands.

**Common Make Commands:**

| Command | Description |
|---------|-------------|
| `make run` | Run the server |
| `make build` | Build the binary to `./bin/server` |
| `make test` | Run all tests |
| `make generate` | Regenerate GraphQL code |
| `make help` | Show all available commands |

**Environment Variables:**
- `OMDB_API_KEY` - API key for OMDB movie database
- `DISCOGS_TOKEN` - Personal access token for Discogs
- `HASURA_ENDPOINT` - Hasura GraphQL endpoint URL
- `HASURA_ADMIN_SECRET` - Hasura admin secret
- `API_KEY` - Key clients must send in the `X-API-Key` header (compared exactly, case-sensitive)
- `PORT` - Server port (default: 8080)
- `ENVIRONMENT` - `development` or `production`. Defaults to `production` when unset; any other value stops the server at startup. Set `ENVIRONMENT=development` for local work.

### `/ios` - iOS Application

Native iOS app built with SwiftUI for managing your media collection.

**Key Features:**
- Browse movies and albums
- Add new items with barcode scanning
- Automatic metadata and cover art fetching
- Search and filter your collection
- Clean, modern SwiftUI interface

**Image Caching:**

Cover art images are cached using a two-tier strategy to minimize redundant API requests:
- **Memory cache** (NSCache): Fast in-memory lookups for recently viewed images
- **Disk cache**: Persistent storage that survives app restarts, with 30-day expiration

Images are fetched from the network only on first view; subsequent loads use the cache.

**Quick Start:**

```bash
cd ios

# 1. Set up API settings for Debug builds (gitignored)
cp Configs/Local.secrets.xcconfig.example Configs/Local.secrets.xcconfig

# 2. Edit Configs/Local.secrets.xcconfig:
# MEDIACLOSET_API_ENDPOINT = http:/$()/localhost:8080/query   ("//" starts a comment in xcconfig)
# MEDIACLOSET_API_KEY = your-api-key
# Release builds read Configs/Production.secrets.xcconfig instead. See SECRETS_SETUP.md.

# 3. Open in Xcode
open MediaCloset.xcodeproj

# 4. Build and run (⌘R)
# Make sure the Go API server is running first!
```

**Requirements:**
- Xcode 15.0 or later
- iOS 17.0+ deployment target
- Go API server running locally or deployed

## Getting Started

### Development Setup

1. **Start the Go API server:**
   ```bash
   cd api
   cp .env.example .env
   # Edit .env with your API keys; keep ENVIRONMENT=development
   make run
   ```

2. **Configure iOS app:**
   ```bash
   cd ios
   cp Configs/Local.secrets.xcconfig.example Configs/Local.secrets.xcconfig
   # Edit Local.secrets.xcconfig with your endpoint and API key (see SECRETS_SETUP.md)
   ```

3. **Run iOS app in Xcode:**
   ```bash
   open ios/MediaCloset.xcodeproj
   # Press ⌘R to build and run
   ```

### API Keys Required

**OMDB API Key** (for movie metadata):
- Sign up at https://www.omdbapi.com/apikey.aspx
- Free tier: 1,000 requests/day

**Discogs Personal Access Token** (for album metadata):
1. Create account at https://www.discogs.com
2. Go to Settings → Developers → Generate new token
3. Copy the personal access token

**Hasura** (database):
- Set up a Hasura instance (cloud or local)
- Get the GraphQL endpoint URL and admin secret

## GraphQL API

### Queries

**List all movies:**
```graphql
query {
  movies {
    id
    title
    director
    year
    genre
    coverUrl
  }
}
```

**List all albums:**
```graphql
query {
  albums {
    id
    artist
    album
    year
    label
    genres
    coverUrl
  }
}
```

**Lookup movie by title:**
```graphql
query {
  movieByTitle(title: "The Matrix", year: 1999) {
    title
    director
    posterUrl
    plot
  }
}
```

**Lookup album by barcode:**
```graphql
query {
  albumByBarcode(barcode: "075992739429") {
    artist
    album
    year
    genres
    coverUrl
  }
}
```

### Mutations

**Save a movie** (auto-fetches poster):
```graphql
mutation {
  saveMovie(input: {
    title: "Back to the Future"
    director: "Robert Zemeckis"
    year: 1985
    genre: "Sci-Fi"
  }) {
    success
    movie {
      id
      title
      coverUrl
    }
    error
  }
}
```

**Save an album** (auto-fetches cover art):
```graphql
mutation {
  saveAlbum(input: {
    artist: "Pink Floyd"
    album: "The Dark Side of the Moon"
    year: 1973
  }) {
    success
    album {
      id
      artist
      album
      coverUrl
    }
    error
  }
}
```

## Features

- VHS/Movie tracking with OMDB integration
- Vinyl record tracking with MusicBrainz integration
- Barcode scanning for albums (Discogs + iTunes fallback)
- Automatic cover art fetching
- Input validation and error handling
- Search and filter functionality
- iOS native interface with SwiftUI

## Development

### Running Tests

**Go API:**
```bash
cd api
make test              # Run all tests
make test-coverage     # Run tests with coverage report
```

### Building for Production

**Go API:**
```bash
cd api
make build      # Build binary to ./bin/server
./bin/server    # Run the built binary
```

**iOS App:**
1. Open in Xcode
2. Select "Any iOS Device" or your device
3. Product → Archive
4. Distribute App

## Contributing

This is a personal project, but suggestions and improvements are welcome!

## License

Private project - All rights reserved.

## Acknowledgments

- [OMDB API](https://www.omdbapi.com/) - Movie database
- [MusicBrainz](https://musicbrainz.org/) - Music metadata
- [Discogs](https://www.discogs.com/) - Music database and marketplace
- [iTunes Search API](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/) - Apple music catalog
- [Hasura](https://hasura.io/) - GraphQL database layer
