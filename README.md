# go-news

go-news is a small, modular news aggregator written in Go. A **worker** periodically
fetches RSS/Atom feeds and stores their articles in a local
[bbolt](https://github.com/etcd-io/bbolt) database; an **API** server exposes the
stored articles as JSON over HTTP.

go-news is highly inspired by the [*Go in Action*](https://www.manning.com/books/go-in-action)
book from [Manning](https://www.manning.com) and its companion code at
[holmes89/go-in-action-code](https://github.com/holmes89/go-in-action-code).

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
[Storage and concurrency](#storage-and-concurrency)). Semantic search and
summaries are optional and add two services next to the database: Ollama embeds
texts and generates summaries, and Qdrant stores the vectors (see
[Local services](#local-services-ollama-and-qdrant)).

## Modules

The repository is a Go workspace (see `go.work`) made up of five modules:

| Module | Path | Import path | Depends on | Purpose |
|---|---|---|---|---|
| `domain` | `domain/` | `github.com/abuft/go-news/domain` | – | Core entities and interfaces |
| `storage` | `storage/` | `github.com/abuft/go-news/storage` | `domain`, bbolt, Qdrant client | Persistence and semantic search |
| `summarizer` | `summarizer/` | `github.com/abuft/go-news/summarizer` | `domain`, langchaingo | LLM summaries via Ollama |
| `worker` | `worker/` | `github.com/abuft/go-news/worker` | `domain`, `storage`, gofeed | Feed polling and ingestion |
| `api` | `api/` | `github.com/abuft/go-news/api` | `domain`, `storage`, `summarizer`, kin-openapi | HTTP/JSON read API |

### `domain`

Plain Go types and interfaces with no third-party dependencies:

- `Article` – a single news article (ID, title, description, link, publication
  date, feed title).
- `Feed` – an RSS/Atom feed (title, description, link, articles).
- `Fetcher` – fetches and parses a feed from a URL; implemented by the worker's
  `reader.RSSReader`.
- `ArticleReader` / `Storage` – read-only and read/write access to stored
  articles; implemented by the storage module.
- `Embedder` – turns a text into a vector embedding; implemented by the storage
  module's `OllamaEmbedder`.
- `Searchable` / `SearchableStorage` – semantic search, optionally combined
  with storage; implemented by the storage module's `SearchStore`, while the
  API only depends on `Searchable`.

Because the other modules depend only on these interfaces, the storage engine
and the feed parser can be replaced without touching the rest of the code.

### `storage`

```text
storage/
├── store.go            BoltStore      – domain.Storage backed by bbolt
├── reader.go           BoltReader     – domain.ArticleReader with per-call open/close
├── ollama_embedder.go  OllamaEmbedder – domain.Embedder via Ollama /api/embeddings
├── qdrant_client.go    QdrantClient   – gRPC vector store (collection "articles")
└── search_store.go     SearchStore    – domain.SearchableStorage over a reader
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
  immediately, so the API never holds the file lock between requests. Its
  `GetAll` returns every article (`GetRecent(math.MaxInt)`) and feeds the
  backfill.
- The file lock is acquired with a 5 second `openTimeout`; bbolt retries until
  the timeout expires.
- `OllamaEmbedder` posts to `http://localhost:11434/api/embeddings` and uses the
  `nomic-embed-text` model (768 dimensions) by default.
- `QdrantClient` connects over gRPC to `localhost:6334` and uses the `articles`
  collection (cosine distance, 768 dimensions), which it creates on startup if
  missing. Point IDs are UUID v5 values derived from the article ID, so
  re-indexing overwrites a point instead of duplicating it; the original ID is
  kept in the payload. Host, port and collection name are compiled-in defaults
  for now.
- `SearchStore` decorates an `ArticleReader` with search. Indexing embeds the
  title and description and stores the vector; per-article embedding failures
  are logged and skipped. `Search` embeds the query, queries Qdrant and reloads
  each match through `GetByID`, skipping matches whose article no longer exists.
  `AddArticles` persists through the wrapped store first when it supports
  writes, and `Close` closes the wrapped store only when it owns a handle.

### `summarizer`

```text
summarizer/
└── summarizer.go  Summarizer – natural-language digests via an Ollama chat model
```

- `Summarizer` wraps a [langchaingo](https://github.com/tmc/langchaingo) Ollama
  model (`llama3.2:1b` at `http://localhost:11434` by default) and turns a list of
  articles into a 2–3 paragraph digest.
- `Summarize` builds a prompt from the article titles and descriptions. A focus
  topic switches the prompt from a general news digest to topic-specific
  instructions.
- The API creates one `Summarizer` at startup; creating the client does not
  contact Ollama, so a stopped service is only reported when `GET /summary` is
  called.

#### Choosing a summary model

The model is a constant, not an environment variable: pull the tag into the
Ollama instance, change `DefaultConfig()` in `summarizer/summarizer.go`, and
restart the API. Any instruction-tuned Ollama chat model works; the default
`llama3.2:1b` is chosen so a digest finishes in well under a minute on
CPU-only hardware.

| Model | Download | Notes |
|---|---|---|
| `llama3.2:1b` | 1.3 GB | Default; 8-bit quantization, the best quality of the 1B tags |
| `llama3.2:1b-instruct-q4_K_M` | 808 MB | About 40% smaller and noticeably faster on CPU, with a small quality trade-off |
| `llama3.2:1b-instruct-q4_0` | 771 MB | Smallest 1B option, for very slow machines |
| `llama3.2:3b` | 2.0 GB | Better prose, but roughly 2–3× slower than the 1B model on CPU |

All of these fit comfortably in 4 GB of VRAM, so with a GPU the limit is driver
and model support rather than memory. Without GPU acceleration — the common
case — the smaller quantizations are the main lever for summary latency; the
requested `count` and the length of the article texts matter too. Embeddings
are separate: search always uses `nomic-embed-text` (see
[`storage`](#storage)), so changing the chat model does not require
re-indexing.

### `worker`

```text
worker/
├── cmd/worker/main.go         entrypoint and polling loop
└── internal/reader/reader.go  RSSReader – domain.Fetcher via gofeed
```

- On startup it creates the database and `articles` bucket (then closes it) and
  fetches the feeds once immediately.
- It polls the URLs in the `feeds` slice (`cmd/worker/main.go`) every
  `-interval` minutes (default `5`) using a `time.Ticker`.
- Each cycle fetches every feed first (network I/O while no database lock is
  held), then opens the store, writes all retrieved articles in one transaction,
  and closes it.
- When Ollama and Qdrant were reachable at startup, the stored articles are
  subsequently embedded and indexed for semantic search. This happens after the
  database is closed, so the write lock is not held during the slow embedding
  requests; per-article failures are logged and skipped.
- `-backfill` indexes the articles already in the database and exits; it fails
  fast when semantic search is unavailable.
- Feeds that fail to download or parse are logged and skipped; the worker keeps
  polling.
- `SIGINT`/`SIGTERM` cancel the context, aborting in-flight fetches and
  stopping the loop gracefully.
- `internal/reader.RSSReader` implements `domain.Fetcher` with
  [`holmes89/gofeed`](https://github.com/holmes89/gofeed), mapping feed items to
  `domain.Article` values (GUID → `ID`, link fallback for items without a GUID,
  a stable generated ID for items without either, and `PublishedParsed` →
  `Published`).

### `api`

```text
api/
├── cmd/api/main.go         HTTP server entrypoint
├── internal/handlers/      JSON HTTP handlers
├── openapi/                OpenAPI 3.0 spec (embedded + validated)
├── tmp_preview/main.go     documentation-only preview server (port 18099)
└── web/                    embedded web UI and docs (static assets)
```

- Starts an HTTP server on `:8080` and wires a `storage.BoltReader` into the
  handlers; no database handle is held at startup.
- Routes registered on a `http.ServeMux`: `GET /articles`,
  `GET /articles/recent`, `GET /search` and `GET /summary` (search and summaries
  answer `503` when their Ollama/Qdrant configuration is unavailable), plus the
  web UI at `/`.
- The web UI lives in `api/web/static` and is embedded with `//go:embed`, so it
  is served by the API binary without extra files or a build step.
- The OpenAPI document is served at `/openapi.json` and `/openapi.yaml`; `/docs/`
  renders an HTML overview from it.
- `tmp_preview` (`go run ./api/tmp_preview`) serves only `/docs/`,
  `/openapi.json` and `/openapi.yaml` on `http://127.0.0.1:18099`, for previewing
  the documentation without the article endpoints.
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

An Nginx virtual host in front of an API server running on the same machine at
`127.0.0.1:8080` proxies all paths unchanged, including the web UI, API
endpoints, `/docs/`, `/openapi.json`, `/openapi.yaml`, and the documentation's
static assets:

```nginx
server {
    listen 80;
    server_name go-news.test;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host              $host;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

On systems using Nginx's `sites-available` and `sites-enabled` directories:

1. Save the block as `/etc/nginx/sites-available/go-news`.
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
if changed. For other Nginx layouts, include the server block within the
`http` context instead.

This example uses HTTP only. Configure TLS for public deployments and restrict
direct access to port 8080; the API currently listens on all interfaces.

### Hosting under `/go-news/`

To keep an existing site's `/` location, add a `/go-news/` location to that
site's existing `server` block and redirect `/go-news` to `/go-news/` so the
UI's relative URLs resolve. Replace any existing `/go-news/` location instead of
adding a duplicate. The trailing slash in `proxy_pass` strips `/go-news/`
before forwarding requests to the API:

```nginx
location = /go-news {
    return 301 /go-news/;
}

location /go-news/ {
    proxy_pass http://127.0.0.1:8080/;
    proxy_set_header Host              $host;
    proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

Run `sudo nginx -t` and reload Nginx after updating the site. Rebuild and restart
the API so its embedded web assets include the prefix-aware UI, then open
`http://go-news.local/go-news/` and `http://go-news.local/go-news/docs/`,
using your site's hostname.

## Local services (Ollama and Qdrant)

Semantic search (`GET /search`) and summaries (`GET /summary`) need external
services:

- **Ollama** generates embeddings for search and chat completions for summaries;
  the code calls its `/api/embeddings` and `/api/chat` endpoints on port `11434`
  with the `nomic-embed-text` embedding model and a chat model (default
  `llama3.2:1b`, see
  [Choosing a summary model](#choosing-a-summary-model)).
- **Qdrant** stores and searches the vectors; the code uses its gRPC endpoint on
  port `6334`. Qdrant's REST API and dashboard listen on `6333`.

[`docker-compose.yml`](docker-compose.yml) starts both services with named
volumes for their data (`ollama-data`, `qdrant-data`), a dedicated
`go-news-services` bridge network, `restart: unless-stopped` and
`no-new-privileges`. The file is engine-neutral: the same definitions work with
Docker Compose and with rootless Podman.

| Service | Used for | Container port | Host port (local override) |
|---|---|---|---|
| Ollama | Embeddings (`/api/embeddings`) and summaries (`/api/chat`) | `11434` | `127.0.0.1:11434` |
| Qdrant | gRPC vector store (collection `articles`) | `6334` | `127.0.0.1:6334` |
| Qdrant | REST API and dashboard | `6333` | `127.0.0.1:6333` |

The base file only *exposes* these ports on the `go-news-services` network; it
publishes none of them on the host. The Go binaries use the built-in defaults
`http://localhost:11434` (Ollama) and `localhost:6334` (Qdrant gRPC), so when
they run on the host — the usual development setup — the ports must be
published on the loopback interface. That is what
[`docker-compose.override.yml`](docker-compose.override.yml) does:

```yaml
services:
  ollama:
    ports:
      - "127.0.0.1:11434:11434"
  qdrant:
    ports:
      - "127.0.0.1:6333:6333"   # REST API and dashboard
      - "127.0.0.1:6334:6334"   # gRPC, used by go-news
```

Both `docker compose` and `podman compose` merge this file automatically as
long as no `-f` flag is given, so the commands below need none. To start the
services without host access, name the base file explicitly:
`docker compose -f docker-compose.yml up -d`. Binding to `127.0.0.1` keeps the
services reachable from this machine only. If the services were started
without the override, the next `up -d` recreates the containers to apply the
published ports; the named volumes — including an already downloaded embedding
model — are kept.

After the first start, download the models into the `ollama-data` volume. This
works with or without the override:

```bash
docker compose exec ollama ollama pull nomic-embed-text
docker compose exec ollama ollama pull llama3.2:1b
# Optional CPU-friendly variant (see Choosing a summary model):
docker compose exec ollama ollama pull llama3.2:1b-instruct-q4_K_M
# Podman: podman compose exec ollama ollama pull nomic-embed-text
#         podman compose exec ollama ollama pull llama3.2:1b
#         podman compose exec ollama ollama pull llama3.2:1b-instruct-q4_K_M
```

With the ports published (the default with `docker compose up -d`), the HTTP
API is equivalent:

```bash
curl http://localhost:11434/api/pull -d '{"model":"nomic-embed-text"}'
curl http://localhost:11434/api/pull -d '{"model":"llama3.2:1b"}'
# Optional CPU-friendly variant:
curl http://localhost:11434/api/pull -d '{"model":"llama3.2:1b-instruct-q4_K_M"}'
```

The worker and the API initialize semantic search only once at startup. If a
service was unavailable at that moment, restart the process after the services
are up, and run `make backfill` (or `go run ./worker/cmd/worker -backfill`) to
index articles that were stored while search was disabled. Summaries are
requested from Ollama on demand, so only the summary model named in
`DefaultConfig()` (`llama3.2:1b` by default) needs to be pulled.
Without working services the article endpoints keep serving; `GET /search` and
`GET /summary` answer `503` when they could not be initialized.

### Docker

Requirements: Docker Engine 24+ or Docker Desktop with the Compose v2 plugin
(`docker compose version`). The user must be allowed to talk to the daemon,
either as a member of the `docker` group or via `sudo`.

```bash
docker compose up -d --wait  # base file + override, wait for health checks
docker compose ps
docker compose logs -f ollama
docker compose down          # stop and remove the containers, keep the data
docker compose down -v       # also delete the model and vector volumes
```

Notes:

- The project — and therefore the named volumes — is named after the repository
  directory by default, e.g. `go-news_ollama-data`; change it with `-p <name>`.
- `expose` in the base file only documents the container ports; publishing
  happens through `docker-compose.override.yml`, which binds them to
  `127.0.0.1`. Do not publish the ports on `0.0.0.0` unless a firewall or
  reverse proxy restricts access, and start with
  `docker compose -f docker-compose.yml up -d` when nothing outside the
  Compose network needs access.
- `restart: unless-stopped` survives reboots because the Docker daemon starts
  the containers.
- Both services define health checks (`ollama list` and an HTTP `GET /healthz`),
  so `docker compose ps` reports `(healthy)` and `up -d --wait` blocks until
  they pass. The API and worker do not wait for that themselves; start them
  once the containers are healthy.
- Check the services with `curl http://localhost:11434/api/version` and
  `curl http://localhost:6333/healthz`.

### Podman

The same Compose file runs **rootless** as your normal user — no Docker
daemon and no root access required. Requirements: Podman 4.7+ and a compose
provider, e.g. `sudo apt install podman podman-compose uidmap`; check with
`podman --version` and `podman compose version`. On macOS and Windows, start a
Podman machine first (`podman machine init && podman machine start`).

```bash
podman compose up -d         # base file + docker-compose.override.yml
podman compose ps
podman compose logs -f ollama
podman compose down          # stop and remove the containers, keep the data
podman compose down -v       # also delete the model and vector volumes
```

Notes:

- `podman compose` delegates to `docker-compose` or `podman-compose`. If it
  picks a provider you do not want, pin it in
  `~/.config/containers/containers.conf`
  (`[engine] compose_providers = ["/usr/bin/podman-compose"]`) or export
  `PODMAN_COMPOSE_PROVIDER=/usr/bin/podman-compose`.
- Both providers auto-load `docker-compose.override.yml` when no `-f` is
  given, so plain `podman compose up -d` publishes the ports on `127.0.0.1`
  just like Docker Compose.
- The images are fully qualified (`docker.io/...`) because Podman has no
  unqualified search registries configured by default.
- On Linux, rootless containers, images and volumes live under
  `~/.local/share/containers/storage/`; named volumes and the ports in the
  override (all above 1024) need no extra privileges.
- Rootless `restart: unless-stopped` only takes effect while the user session
  exists; run `systemctl --user enable --now podman-restart.service` (and
  `loginctl enable-linger "$USER"` if the services must survive logout).
- Do not run `sudo podman` — it uses a separate rootful storage and would pull
  the images again.

### Verifying search and summaries

```bash
curl http://localhost:11434/api/tags    # nomic-embed-text should be listed
curl http://localhost:6333/healthz      # "healthz check passed"
curl 'http://localhost:8080/search?q=latest+world+news&limit=5'
curl 'http://localhost:8080/summary?count=5'
```

The first search can take a few seconds while Ollama loads the model. With the
override in place, the Qdrant dashboard is available at
`http://localhost:6333/dashboard`.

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

### `GET /summary`

Generates a natural-language digest of the selected articles with the local
Ollama chat model (`llama3.2:1b` by default, see
[Choosing a summary model](#choosing-a-summary-model)). Without `prompt` the
most recent articles are summarized; with `prompt` the articles are first
selected by semantic search.
The request runs for up to 5 minutes, because CPU-only inference can be slow; a
request that exceeds the budget answers `504` rather than an empty summary.

| Query parameter | Type | Default | Description |
|---|---|---|---|
| `prompt` | string | – | Topic to focus the summary on; articles are selected by semantic search |
| `count` | integer 1–20 | `10` | Number of articles to summarize; invalid or larger values fall back to 10 |

Responses:

| Status | Meaning |
|---|---|
| `200` | JSON `{"summary": "...", "article_count": 10, "focus_topic": "...", "generated_at": "..."}` |
| `404` | No articles matched the request |
| `405` | HTTP method other than `GET` |
| `500` | Loading/searching the articles or generating the summary failed |
| `502` | The model finished without producing any summary text |
| `503` | Summarizer unavailable at startup, or `prompt` used while the search store is unavailable |
| `504` | The model did not finish within the 5 minute budget |

```bash
curl 'http://localhost:8080/summary?count=5'
curl 'http://localhost:8080/summary?prompt=football&count=5'
```

### Web UI

`GET /` serves the embedded single-page UI (`api/web/static`). Choose one of
the four endpoints from the dropdown; the parameter fields adapt to the
selection (`count`, `limit`, `q` + `limit`, or an optional `prompt` + `count`).
Summaries are rendered as paragraphs with their metadata; the other endpoints
render article cards. The page shows the exact request URL, the HTTP status and
the raw JSON. It uses relative URLs so it works at the origin root or behind a
path-prefix reverse proxy.

Summaries run the local LLM, so the page waits up to 5 minutes for that
endpoint (other endpoints use 35 seconds).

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

The API is configured with constants; the worker adds two command-line flags.
Nothing is read from environment variables yet:

| Setting | Value | Location |
|---|---|---|
| Database file | `./articles.db` | `api/cmd/api/main.go`, `worker/cmd/worker/main.go` |
| HTTP listen address | `:8080` | `api/cmd/api/main.go` |
| Feed URLs | `feeds` slice | `worker/cmd/worker/main.go` |
| Poll interval | `-interval` flag, default `5` minutes | `worker/cmd/worker/main.go` |
| Backfill | `-backfill` flag (index stored articles and exit) | `worker/cmd/worker/main.go` |
| Database lock timeout | 5 seconds | `storage/store.go` (`openTimeout`) |
| Ollama endpoint and model | `http://localhost:11434`, `nomic-embed-text` | `storage/ollama_embedder.go` |
| Ollama chat model for summaries | `http://localhost:11434`, `llama3.2:1b` (see [model choices](#choosing-a-summary-model)) | `summarizer/summarizer.go` |
| Summary timeout | 5 minutes | `api/internal/handlers/summary_handler.go` |
| Qdrant endpoint and collection | `localhost:6334`, `articles` | `storage/qdrant_client.go` |
| Vector dimensions | `768` | `storage/qdrant_client.go` (`vectorDimension`) |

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
gofmt -l -w ./api ./domain ./storage ./summarizer ./worker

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
| `domain` | `article_test.go` | JSON shape and round-trip of `Article`, including a nil publication date |
| `storage` | `store_test.go`, `search_store_test.go`, `qdrant_client_test.go` | adding/reading/overwriting articles, ordering and limiting of `GetRecent`, unknown IDs, the reader not holding the file lock; indexing and searching with a fake embedder and vector store, including skipped embedding failures and stale matches; Qdrant point-ID and address parsing |
| `summarizer` | `summarizer_test.go` | prompt construction, trimmed and empty model responses, canceled contexts, and the no-articles guard |
| `api` | `internal/handlers/*_test.go`, `openapi/openapi_test.go`, `web/web_test.go` | article and search handlers (JSON output, defaults, 400/405/500/503), OpenAPI validation with coverage of every route and payload schema, embedded UI assets |
| `worker` | `internal/reader/reader_test.go`, `cmd/worker/main_test.go` | RSS parsing (fields, dates, HTTP/invalid-document/canceled-context errors) and per-cycle ingestion, optional indexing and backfill with a fake fetcher against a temporary database |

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
