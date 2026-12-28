# go-news Project Guide

## Overview

`go-news` is a modular Go news aggregator. It has two main processes:

- A **worker** downloads RSS/Atom feeds, converts feed items into articles, and writes them to a local bbolt database.
- An **API server** reads that database and exposes articles and optional semantic search over HTTP.

The repository is organized as a Go workspace containing five Go modules: `domain`, `storage`, `summarizer`, `worker`, and `api`. The modules communicate through interfaces from `domain`, keeping feed parsing, persistence, embeddings, summaries, and HTTP concerns separated.

`domain` is the ideological core of the project: a dependency-free package of entities and contracts on which every other module relies. The bbolt store, the `gofeed`-based feed reader, the Ollama embedder, and the Qdrant client are swappable implementation details — a deliberately clean (hexagonal-style) architecture built around interfaces rather than a framework built around conventions. The standard library carries most of the weight (`http.ServeMux`, `time.Ticker`, `context`, `//go:embed`), and JSON serves as both the storage format and the HTTP wire format.

The application is self-contained for basic use: only Go, the repository, and network access to the configured RSS feeds are needed to collect and serve articles. Ollama and Qdrant are optional services for semantic search, and the design ensures they *enhance* the basics rather than *enable* them: article storage and the article endpoints keep working even when both services are down (see [Storage](#storage) and [Design rationale](#design-rationale)).

## Module map

| Module | Location | Responsibility |
|---|---|---|
| `domain` | `domain/` | Core types and interfaces |
| `storage` | `storage/` | bbolt persistence, Ollama embeddings, and Qdrant integration |
| `summarizer` | `summarizer/` | Ollama chat-model summaries |
| `worker` | `worker/` | RSS/Atom polling and article ingestion |
| `api` | `api/` | HTTP handlers, OpenAPI, and the embedded web UI |

The workspace is declared in [`go.work`](/home/ft/go/src/go-news/go.work). Local module changes are resolved directly through the workspace, without publishing module versions or using `replace` directives.

## Data model

The central types are in `domain`:

- `Article` represents one news item. It contains an ID, title, description, link, optional publication time, and feed title.
- `Feed` represents an RSS/Atom feed and contains feed metadata plus a list of articles.
- `SearchResult` pairs an article with a similarity score.

Important interfaces include:

- `Fetcher`, implemented by the worker's RSS reader, downloads and parses one feed.
- `ArticleReader` provides recent-article and ID-based reads.
- `Storage` adds transactional article writes and database closing.
- `Embedder` creates vector embeddings from text.
- `Searchable` performs semantic search.

The article ID is normally the feed item's GUID. It is used as the bbolt key and as the identity of a search point.

These interfaces are the seams of the system: `Fetcher` isolates feed parsing, `ArticleReader`/`Storage` isolate persistence, and `Embedder`/`Searchable` isolate the vector-search machinery. `SearchableStorage` combines `Storage` and `Searchable`, so one decorated type can serve both the worker's ingest-and-index path and the API's read-and-search path.

## End-to-end data flow

1. The worker starts and creates or opens `articles.db`.
2. It fetches the configured RSS/Atom feed URLs immediately.
3. `RSSReader` parses each feed with `gofeed` and maps feed items to `domain.Article`.
4. Feeds that fail to download or parse are logged and skipped.
5. The worker stores all successfully fetched articles in one bbolt transaction.
6. Articles are encoded as JSON and stored in the `articles` bucket under their article ID. Re-fetching an existing ID replaces the stored copy.
7. The API reads articles from the same database file using short-lived read-only bbolt handles.
8. When search is enabled, the worker embeds article title and description text, and Qdrant stores the vectors. Search queries follow the same embedding path and are matched against those vectors.

This means new feed data and search data are written by the worker, while normal article reads and search reads are made by the API.

Two ordering rules keep this flow from starving the other process: all feeds are fetched over the network *before* the database lock is taken, and the write lock is released *before* the slow embedding requests begin. bbolt is therefore only ever held for one short transaction at a time (see [Storage](#storage)).

## Worker

The worker entry point is [`worker/cmd/worker/main.go`](/home/ft/go/src/go-news/worker/cmd/worker/main.go).

It currently fetches three configured feeds:

- New York Times World
- BBC News
- Heise

The default polling interval is five minutes, but `-interval` can change it. For example:

```bash
go run ./worker/cmd/worker -interval 10
```

The worker fetches once at startup and again on each ticker event. SIGINT and SIGTERM cancel its context, stop in-flight work, and exit gracefully.

Error handling is deliberately non-fatal: a feed that fails to download or parse is logged and skipped so that a single broken source cannot stop ingestion. Each cycle collects the articles of every successful feed and writes them in one bbolt transaction, which minimizes the time the write lock is held. `fetchAndIndex` in the entry point enforces the sequence per cycle: fetch feeds → single write → close database → embed for search.

The feed implementation is [`worker/internal/reader/reader.go`](/home/ft/go/src/go-news/worker/internal/reader/reader.go). It uses `gofeed.ParseURLWithContext`, then copies feed metadata and items into domain types. Publication times come from `PublishedParsed`; items without a parseable date remain as `nil`.

The worker also supports a backfill mode:

```bash
go run ./worker/cmd/worker -backfill
```

Backfill reads all articles already in bbolt and indexes them into Qdrant. It does not fetch feeds.

## Storage

### Article database

[`storage/store.go`](/home/ft/go/src/go-news/storage/store.go) implements `domain.Storage` with bbolt.

- The database file is `./articles.db`.
- Articles are stored in a bucket named `articles`.
- `AddArticles` writes an entire collection in one update transaction.
- `GetRecent` decodes all articles, sorts by publication date newest first, and places undated articles last.
- `GetByID` decodes one article or returns `nil` when it does not exist.
- bbolt file opens wait up to five seconds for a lock.

[`storage/reader.go`](/home/ft/go/src/go-news/storage/reader.go) defines `BoltReader`. It opens bbolt read-only for one operation and closes it before returning. `GetAll` is used by search backfill.

Worker and API processes share the database file, so lock duration is the central design constraint. bbolt holds an OS-level `flock` for as long as a database handle is open: an open read-write handle is *exclusive*, and an open read-only handle takes a *shared* lock that cannot be granted while the writer holds the file. A long-lived handle in either process would therefore starve the other one.

The workaround is that neither process keeps a handle open any longer than a single operation:

| Process | Database is open | Purpose |
|---|---|---|
| Worker | once per cycle, for a single write transaction after all feeds have been fetched | Ingestion |
| API | for the duration of one request (`BoltReader`) | Serving reads |

The worker even closes the writer *before* embedding articles for search, so the slow Ollama requests never hold the write lock. A request that arrives exactly while the worker is writing waits for the lock — at most the five-second `openTimeout`, in practice milliseconds. The trade-off is limited read throughput; if it ever matters more than the single-file database does, switching the storage implementation to SQLite in WAL mode (or another store with multi-process reader/writer support) would be the next step, and the `domain` interfaces keep that change local to `storage/`.

### Semantic search

Semantic search is built from three components:

- `OllamaEmbedder` calls Ollama's `/api/embeddings` endpoint.
- The default Ollama model is `nomic-embed-text`, with vectors expected to contain 768 dimensions.
- `QdrantClient` connects to Qdrant's gRPC API at `localhost:6334` and uses a collection named `articles`.

The Ollama service defaults to `localhost:11434`; the Qdrant gRPC service defaults to `localhost:6334`.

[`storage/search_store.go`](/home/ft/go/src/go-news/storage/search_store.go) decorates the article reader with search behavior:

- It embeds article title and description for indexing.
- It derives a deterministic UUID from each article ID because Qdrant point IDs must be UUIDs or integers.
- It stores the original article ID in the Qdrant payload.
- It embeds search text and asks Qdrant for the nearest points.
- It resolves each match back to the original article in bbolt.
- It omits stale matches whose article no longer exists.

Search is designed to degrade gracefully rather than take the application down. If Ollama or Qdrant cannot be reached when the API or worker starts, `NewSearchStoreWithDefaults` fails, semantic indexing is disabled with a log line, and basic article storage and the article endpoints continue to work unchanged; the API reports `/search` as unavailable with HTTP 503. At runtime a failing embedding skips only the affected article, and a stale Qdrant point whose article no longer exists in bbolt is skipped at query time.

The deterministic point IDs (UUID version 5, SHA-1 name-based, derived from the article ID) serve two purposes: Qdrant point IDs must be unsigned integers or UUIDs even though feed GUIDs are usually URLs, and deriving them from the article ID keeps indexing idempotent — re-indexing an article overwrites the same point instead of creating a duplicate.

Indexing and searching follow one shared path: a text is embedded once (title and description for articles, the raw query string for searches), Qdrant returns nearest neighbors with cosine-similarity scores, and each match is hydrated back into a full `Article` from bbolt via `GetByID`.

The recommended local services are in [`docker-compose.yml`](/home/ft/go/src/go-news/docker-compose.yml). It starts Ollama and Qdrant and persists their state in named volumes.

## HTTP API

The API entry point is [`api/cmd/api/main.go`](/home/ft/go/src/go-news/api/cmd/api/main.go). It listens on `:8080` and uses `http.ServeMux`.

| Endpoint | Behavior |
|---|---|
| `GET /articles` | Returns recent articles; `count` controls the limit, default 10 |
| `GET /articles/recent` | Same behavior; uses `limit`, while also accepting `count` |
| `GET /search?q=...&limit=10` | Returns semantic matches from Ollama and Qdrant |
| `GET /summary?prompt=...&count=10` | Summarizes recent (or topic-selected) articles with Ollama (`llama3.2:1b`) |
| `GET /openapi.json` | Returns the embedded OpenAPI 3.0 document as JSON |
| `GET /openapi.yaml` | Returns the embedded OpenAPI document as YAML |
| `GET /docs/` | Returns a human-readable HTML API overview |
| `GET /` | Returns the embedded interactive web UI |

For article endpoints, missing or invalid positive limits use the default of 10. Invalid non-GET methods return 405. Storage failures return 500.

`GET /summary` returns a JSON object with `summary`, `article_count`, `focus_topic` and `generated_at`. Without `prompt` it summarizes the most recent articles; with `prompt` it first selects articles through semantic search. `count` is capped at 20, and the request has a 5 minute timeout for the LLM (CPU-only inference can be slow). It returns 404 when no articles match, 502 when the model returns no text, 503 when the summarizer (or, for topic summaries, the search store) could not be initialized, and 504 when the model does not finish in time.

The search endpoint requires `q`; missing or invalid input returns 400. Embedding or search failures return 500, while an unavailable search store returns 503.

Search results have the form:

```json
{
  "Article": {
    "ID": "...",
    "Title": "...",
    "Description": "...",
    "Link": "...",
    "Published": "...",
    "FeedTitle": "..."
  },
  "Score": 0.87
}
```

Scores are cosine-similarity scores from Qdrant, with higher values generally indicating better matches.

## Web and OpenAPI

The web UI is embedded into the API binary by [`api/web/web.go`](/home/ft/go/src/go-news/api/web/web.go). It uses `go:embed` on `api/web/static`, so no separate asset directory is needed at runtime.

The UI in `api/web/static/index.html` lets callers select an endpoint, enter parameters, execute a request, and inspect status and JSON output.

The API contract is [`api/openapi/openapi.yaml`](/home/ft/go/src/go-news/api/openapi/openapi.yaml). [`api/openapi/openapi.go`](/home/ft/go/src/go-news/api/openapi/openapi.go) loads and validates it at package initialization and serves it in YAML and JSON forms. Invalid documents cause startup failure rather than silently serving a broken contract.

## Configuration

Current configuration is mainly compile-time or command-line based:

| Setting | Default | Where |
|---|---|---|
| Database path | `./articles.db` | API and worker constants |
| API listen address | `:8080` | `api/cmd/api/main.go` |
| Worker interval | 5 minutes | `worker/cmd/worker/main.go` |
| Worker feed list | World, BBC, and Heise feeds | `worker/cmd/worker/main.go` |
| bbolt lock timeout | 5 seconds | `storage/store.go` |
| Ollama endpoint | `http://localhost:11434` | `storage/ollama_embedder.go` |
| Ollama model | `nomic-embed-text` | `storage/ollama_embedder.go` |
| Qdrant address | `localhost:6334` | `storage/qdrant_client.go` |
| Qdrant collection | `articles` | `storage/qdrant_client.go` |

Both binaries resolve `articles.db` relative to their working directory. Run them from the repository root unless the database path is intentionally changed.

## Running locally

Start optional semantic-search services:

```bash
podman compose up -d
# or: docker compose up -d
```

`docker-compose.override.yml` is merged automatically and publishes the ports on `127.0.0.1`, so the `localhost` URLs below work from the host. Add `-f docker-compose.yml` to skip the override when nothing outside the Compose network needs access.

Pull the Ollama embedding model if needed:

```bash
curl http://localhost:11434/api/pull -d '{"name":"nomic-embed-text"}'
```

Start the worker:

```bash
go run ./worker/cmd/worker
```

In another terminal, start the API:

```bash
go run ./api/cmd/api
```

Example requests:

```bash
curl 'http://localhost:8080/articles?count=5'
curl 'http://localhost:8080/search?q=latest+world+news&limit=5'
curl 'http://localhost:8080/summary?count=5'
```

Open `http://localhost:8080/` for the web UI and `http://localhost:8080/docs/` for API documentation.

Pre-built binaries can be produced with:

```bash
make build
```

They are written to `bin/api` and `bin/worker`.

## Testing and development

The Makefile exposes common workspace tasks:

| Command | Purpose |
|---|---|
| `make build` | Build API and worker binaries |
| `make run-api` | Run the API |
| `make run-worker` | Run the worker |
| `make backfill` | Index stored articles for semantic search |
| `make test` | Test all modules |
| `make test-race` | Test all modules with the race detector |
| `make cover` | Test all modules with coverage |
| `make vet` | Run `go vet` for all modules |
| `make fmt` | Format all Go source directories |
| `make fmt-check` | Check formatting |
| `make check` | Run formatting, vet, and tests |
| `make clean` | Remove build output |

Tests cover domain JSON behavior, bbolt storage, BoltReader lock behavior, RSS parsing, worker ingestion, HTTP handlers, search services, OpenAPI validation, and web asset behavior. The test suite is designed to use temporary databases and fake implementations rather than external network services.

GitHub Actions builds and tests all module trees on pushes and pull requests.

## Design rationale

The mechanics described above follow a few cross-cutting principles:

| Principle | What it means in go-news |
|---|---|
| Standard library first | The processes are assembled from `http.ServeMux`, `time.Ticker`, `os/signal`, `context`, and `//go:embed` instead of a web framework, keeping the system small and readable end to end. |
| One serialization format | Articles are stored as JSON in bbolt and served as JSON over HTTP, so storage and wire format share the same shape and mapping between them is trivial. |
| Interfaces at every boundary | `worker` and `api` depend only on `domain` interfaces, which makes the storage engine, feed parser, embedder, and vector store replaceable details and keeps the concurrency workaround local to `storage/`. |
| Fail fast on the contract, degrade gracefully at runtime | An invalid OpenAPI document aborts the API at startup, while missing optional services at runtime (search backends, individual feeds) are logged and skipped. The hand-written OpenAPI 3 document plus `kin-openapi` validation was chosen over `go-swagger`, which supports OpenAPI 2.0 only and would have imposed generated interfaces on the existing handlers. |
| Offline testability | Every module's tests use temporary database files and fake implementations, so `make check` (formatting, vet, tests) runs without network access or running Ollama/Qdrant services. |
