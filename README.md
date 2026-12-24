# go-news

go-news is a small, modular news aggregator written in Go. A **worker** periodically
fetches RSS/Atom feeds and stores their articles in a local
[bbolt](https://github.com/etcd-io/bbolt) database; an **API** server exposes the
stored articles as JSON over HTTP.

## Architecture

```
RSS/Atom feeds
      │
      │ fetch + parse
      ▼
┌──────────┐  open → write → close  ┌────────────────────┐
│  worker  │───────────────────────▶│    articles.db     │
└──────────┘                        │ bucket: "articles" │
                                    └────────────────────┘
                                               ▲
                                    open → read → close
                                      (per request)
                                               │
                                    ┌──────────┴─────────┐
                                    │        api         │─── HTTP/JSON ───▶ clients
                                    └────────────────────┘
```

The worker and the API run as two independent processes that share the same
database file. Each process opens the database only for the duration of a single
operation and closes it immediately afterwards (see
[Storage and concurrency](#storage-and-concurrency)).

## Modules

The repository is a Go workspace (see `go.work`) made up of four modules:

| Module | Path | Import path | Depends on | Purpose |
|---|---|---|---|---|
| `domain` | `domain/` | `github.com/abuft/go-news/domain` | – | Core entities and interfaces |
| `storage` | `storage/` | `github.com/abuft/go-news/storage` | `domain`, bbolt | Persistence |
| `worker` | `worker/` | `github.com/abuft/go-news/worker` | `domain`, `storage`, gofeed | Feed polling and ingestion |
| `api` | `api/` | `github.com/abuft/go-news/api` | `domain`, `storage` | HTTP/JSON read API |

### `domain`

Plain Go types and interfaces with no third-party dependencies:

- `Article` – a single news article (ID, title, description, link, publication
  date, feed title).
- `Feed` – an RSS/Atom feed (title, description, link, articles).
- `Fetcher` – fetches and parses a feed from a URL; implemented by the worker's
  `reader.RSSReader`.
- `ArticleReader` / `Storage` – read-only and read/write access to stored
  articles; implemented by the storage module.

Because the other modules depend only on these interfaces, the storage engine
and the feed parser can be replaced without touching the rest of the code.

### `storage`

```text
storage/
├── store.go    BoltStore  – domain.Storage backed by bbolt
└── reader.go   BoltReader – domain.ArticleReader with per-call open/close
```

- `BoltStore` opens the BoltDB file (`./articles.db`, mode `0600`). When opened
  read-write it creates the `articles` bucket if missing.
- `AddArticles` writes all articles in a single transaction. Articles are keyed
  by `Article.ID` (the feed item's GUID) and stored as JSON, so re-fetching the
  same item overwrites the previous copy.
- `GetRecent(n)` reads all articles in one view transaction and returns up to
  `n` of them sorted by publication date, newest first. Articles without a
  publication date are returned last.
- `GetByID(id)` returns a single article, or a nil article when the ID is
  unknown.
- `BoltReader` opens the database read-only for each call and closes it
  immediately, so the API never holds the file lock between requests.
- The file lock is acquired with a 5 second `openTimeout`; bbolt retries until
  the timeout expires.

### `worker`

```text
worker/
├── cmd/worker/main.go         entrypoint and polling loop
└── internal/reader/reader.go  RSSReader – domain.Fetcher via gofeed
```

- On startup it creates the database and `articles` bucket (then closes it) and
  fetches the feeds once immediately.
- It polls the URLs in the `feeds` slice (`cmd/worker/main.go`) every
  5 minutes using a `time.Ticker`.
- Each cycle fetches every feed first (network I/O while no database lock is
  held), then opens the store, writes all retrieved articles in one transaction,
  and closes it.
- Feeds that fail to download or parse are logged and skipped; the worker keeps
  polling.
- `SIGINT`/`SIGTERM` cancel the context, aborting in-flight fetches and
  stopping the loop gracefully.
- `internal/reader.RSSReader` implements `domain.Fetcher` with
  [`holmes89/gofeed`](https://github.com/holmes89/gofeed), mapping feed items to
  `domain.Article` values (GUID → `ID`, `PublishedParsed` → `Published`).

### `api`

```text
api/
├── cmd/api/main.go         HTTP server entrypoint
├── internal/handlers/      JSON HTTP handlers
├── openapi/                OpenAPI 3.0 spec (embedded + validated)
└── web/                    embedded web UI and docs (static assets)
```

- Starts an HTTP server on `:8080` and wires a `storage.BoltReader` into the
  handlers; no database handle is held at startup.
- Routes registered on a `http.ServeMux`: `GET /articles`,
  `GET /articles/recent` and `GET /search` (the latter answers `503` when the
  search store is unavailable), plus the web UI at `/`.
- The web UI lives in `api/web/static` and is embedded with `//go:embed`, so it
  is served by the API binary without extra files or a build step.
- The OpenAPI document is served at `/openapi.json` and `/openapi.yaml`; `/docs/`
  renders an HTML overview from it.
- Storage failures are reported as `500 Internal Server Error`.

## Storage and concurrency

bbolt allows only one process to open a database file at a time: an open
read-write handle holds an **exclusive** `flock`, and an open read-only handle
holds a **shared** `flock` that cannot be granted while an exclusive lock is
held. A long-lived writer therefore blocks readers, and vice versa.

go-news works around this by making both processes acquire the lock only
briefly:

| Process | Database is open |
|---|---|
| worker | only while writing one cycle's articles (feeds are fetched beforehand) |
| api | only for the duration of a single request |

A request that arrives exactly while the worker is writing waits for the lock
(at most `openTimeout`, i.e. 5 seconds; in practice milliseconds). If the API
ever needs long-lived connections or higher read throughput, switching the
storage implementation to a database with multi-process reader/writer support
(for example SQLite in WAL mode) would be the next step.

## Getting started

Requirements: Go 1.26.8 or newer (see the `go.mod` files).

Both binaries resolve `./articles.db` relative to the **current working
directory**, so start them from the repository root:

```bash
# terminal 1 – fetch feeds and store articles
go run ./worker/cmd/worker

# terminal 2 – serve the stored articles
go run ./api/cmd/api
```

The worker fetches once immediately on startup, so the API has data as soon as
the first fetch completes. Example request:

```bash
curl 'http://localhost:8080/articles?count=3'
```

```json
[
  {
    "ID": "https://example.com/article-1",
    "Title": "Example headline",
    "Description": "Short summary from the feed.",
    "Link": "https://example.com/article-1",
    "Published": "2026-12-23T12:00:00Z",
    "FeedTitle": "Example News"
  }
]
```

`Published` is `null` when the feed does not provide a parseable date.

The built-in web UI is served at `http://localhost:8080/` and lets you pick an
endpoint from a dropdown, set its parameters and inspect the JSON response.

## Nginx reverse proxy

[`nginx/go-news.conf`](nginx/go-news.conf) is an example HTTP virtual host
for an API server running on the same machine at `127.0.0.1:8080`. It proxies
all paths unchanged, including the web UI, API endpoints, `/docs/`,
`/openapi.json`, `/openapi.yaml`, and the documentation's static assets.

On systems using Nginx's `sites-available` and `sites-enabled` directories:

1. Copy `nginx/go-news.conf` to `/etc/nginx/sites-available/go-news`.
2. Replace `go-news.test` in `server_name` with your hostname and point its DNS
   record at the Nginx host. For local testing, add
   `127.0.0.1 go-news.test` to your hosts file instead.
3. Enable the site, test the configuration, and reload Nginx:

   ```bash
   sudo ln -s /etc/nginx/sites-available/go-news /etc/nginx/sites-enabled/go-news
   sudo nginx -t
   sudo systemctl reload nginx
   ```

With the API running, visit `http://go-news.test/` for the explorer and
`http://go-news.test/docs/` for the documentation, substituting your hostname
if changed. For other Nginx layouts, include the example server block from
within the `http` context instead.

This example uses HTTP only. Configure TLS for public deployments and restrict
direct access to port 8080; the API currently listens on all interfaces.

### Hosting under `/go-news/`

To keep an existing site's `/` location, add the two location blocks from
[`nginx/go-news-location.conf`](nginx/go-news-location.conf) to that site's
existing `server` block. Replace any existing `/go-news/` location instead of
adding a duplicate. The trailing slash in `proxy_pass` strips `/go-news/`
before forwarding requests to the API.

Run `sudo nginx -t` and reload Nginx after updating the site. Rebuild and restart
the API so its embedded web assets include the prefix-aware UI, then open
`http://go-news.local/go-news/` and `http://go-news.local/go-news/docs/`,
using your site's hostname. `/go-news` redirects to `/go-news/`.

## Local services (Ollama and Qdrant)

The optional `docker-compose.yml` starts the services used for embeddings:
Ollama on `11434` and Qdrant on `6333`/`6334`. It runs with **rootless Podman**
as your normal user — Docker, the Docker daemon, and root access are not
required:

```bash
podman compose up -d     # or: podman-compose up -d
podman compose ps
podman compose logs -f ollama
podman compose down      # stop and remove the containers
```

Requirements and notes:

- Podman 4.7+ and a compose provider, e.g.
  `sudo apt install podman podman-compose uidmap`.
- If `podman compose` picks the Docker Compose plugin, pin the provider in
  `~/.config/containers/containers.conf`
  (`[engine] compose_providers = ["/usr/bin/podman-compose"]`) or export
  `PODMAN_COMPOSE_PROVIDER=/usr/bin/podman-compose`.
- The images are fully qualified (`docker.io/...`) because Podman has no
  unqualified search registries configured by default.
- Named volumes and ports above 1024 need no extra privileges rootless; images
  and volumes live under `~/.local/share/containers/storage/`.
- Rootless `restart: unless-stopped` only takes effect while the user session
  exists; run `systemctl --user enable --now podman-restart.service` (and
  `loginctl enable-linger "$USER"` if the services must survive logout).
- Do not run `sudo podman` — it uses a separate rootful storage and would pull
  the images again.

## API reference

### `GET /articles`

Returns the most recent articles as a JSON array, newest first.

| Query parameter | Type | Default | Description |
|---|---|---|---|
| `count` | integer > 0 | `10` | Maximum number of articles to return |

Responses:

| Status | Meaning |
|---|---|
| `200` | JSON array of articles (may be empty) |
| `405` | HTTP method other than `GET` |
| `500` | Opening or reading the database failed |

### `GET /articles/recent`

Same as `GET /articles`, but the parameter is named `limit` (the `count` alias
is accepted as well).

| Query parameter | Type | Default | Description |
|---|---|---|---|
| `limit` | integer > 0 | `10` | Maximum number of articles to return |

### `GET /search`

Runs a semantic search over the indexed articles.

| Query parameter | Type | Default | Description |
|---|---|---|---|
| `q` | string | required | Search query, embedded with Ollama |
| `limit` | integer > 0 | `10` | Maximum number of matches to return |

Responses:

| Status | Meaning |
|---|---|
| `200` | JSON array of `{"Article": {...}, "Score": 0.63}` matches, best first |
| `400` | Missing `q` or invalid `limit` |
| `500` | Embedding or Qdrant search failed |
| `503` | Search store unavailable (Qdrant could not be reached at startup) |

### Web UI

`GET /` serves the embedded single-page UI (`api/web/static`). Choose one of
the three endpoints from the dropdown; the parameter fields adapt to the
selection (`count`, `limit` or `q` + `limit`). The page shows the exact request
URL, the HTTP status, the number of results and the raw JSON. It uses relative
URLs so it works at the origin root or behind a path-prefix reverse proxy.

### Documentation endpoints

| Path | Content |
|---|---|
| `GET /docs/` | HTML overview rendered from the OpenAPI document |
| `GET /openapi.json` | OpenAPI 3.0.3 document as JSON |
| `GET /openapi.yaml` | OpenAPI 3.0.3 document as YAML |
| `GET /` | Interactive query explorer |

## OpenAPI

The API contract lives in `api/openapi/openapi.yaml` (OpenAPI 3.0.3) and is
embedded into the `api` binary. It is parsed and validated at startup with
[`kin-openapi`](https://github.com/getkin/kin-openapi), so an invalid document
fails fast instead of being served. Tests in `api/openapi` also assert that
every route, parameter and schema is documented. The document is available at
`/openapi.json` and `/openapi.yaml`, and `/docs/` renders a human-readable
overview from it.

**Why not `go-swagger`?** It supports Swagger/OpenAPI **2.0 only** (no OpenAPI
3.x) and is a spec-first *code generator* (server stubs, models, clients) that
would impose generated interfaces on the existing handlers. A hand-written
OpenAPI 3 document plus `kin-openapi` validation keeps the handlers unchanged
and still works with standard tooling (Swagger UI, Redoc, Postman, client
generators). If generated Go types/stubs are needed later, `ogen` (OpenAPI 3.1)
is the modern choice.

The spec is validated as part of `make check` via the `api/openapi` tests.

## Configuration

The project currently uses constants rather than flags or environment
variables:

| Setting | Value | Location |
|---|---|---|
| Database file | `./articles.db` | `api/cmd/api/main.go`, `worker/cmd/worker/main.go` |
| HTTP listen address | `:8080` | `api/cmd/api/main.go` |
| Poll interval | 5 minutes | `worker/cmd/worker/main.go` |
| Feed URLs | `feeds` slice | `worker/cmd/worker/main.go` |
| Database lock timeout | 5 seconds | `storage/store.go` (`openTimeout`) |

## Development

The modules are linked through `go.work`, so local changes are picked up
without `replace` directives or publishing versions.

A `Makefile` wraps the common tasks (run it from the repository root):

| Command | Description |
|---|---|
| `make` or `make help` | List available targets |
| `make build` | Build `bin/api` and `bin/worker` |
| `make run-api` | Run the API server |
| `make run-worker` | Run the worker |
| `make backfill` | Index all stored articles for semantic search and exit |
| `make test` | Run the tests of every module |
| `make test-race` | Run all tests with the race detector |
| `make cover` | Run all tests with coverage |
| `make vet` | Run `go vet` on every module |
| `make fmt` | Format all Go sources |
| `make fmt-check` | Fail if any source is not gofmt-formatted |
| `make check` | `fmt-check` + `vet` + `test` |
| `make clean` | Remove build artifacts |

The same steps without `make`:

```bash
# format
gofmt -l -w ./api ./domain ./storage ./worker

# vet each module
(cd api && go vet ./...)
(cd domain && go vet ./...)
(cd storage && go vet ./...)
(cd worker && go vet ./...)

# build both binaries
mkdir -p bin
go build -o bin/api ./api/cmd/api
go build -o bin/worker ./worker/cmd/worker
```

## Testing

Every module has tests, and they run entirely offline (no network access is
required):

| Module | Test files | What is covered |
|---|---|---|
| `domain` | `domain/article_test.go` | JSON shape and round-trip of `Article`, including a nil publication date |
| `storage` | `storage/store_test.go` | adding/reading/overwriting articles, ordering and limiting of `GetRecent`, unknown IDs, and that `BoltReader` does not hold the file lock |
| `api` | `api/internal/handlers/handlers_test.go` | `GET /articles` JSON output, `count` parsing and defaults, 405 for other methods, 500 on storage errors |
| `worker` | `worker/internal/reader/reader_test.go`, `worker/cmd/worker/main_test.go` | RSS parsing (fields, dates, HTTP/invalid-document/canceled-context errors) and per-cycle ingestion with a fake fetcher against a temporary database |

Run the tests with `make test` (or `make test-race` for the race detector), or
from each module directory:

```bash
(cd domain && go test ./...)
(cd storage && go test ./...)
(cd api && go test ./...)
(cd worker && go test ./...)
```

For the browser URL-resolution tests, run `node --test api/web/js_test.cjs`
(requires Node.js).

Add `-race` to also check for data races, for example
`(cd storage && go test -race ./...)` or `make test-race`.
