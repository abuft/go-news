# Publishing go-news with GitHub Pages

GitHub Pages hosts static files only. It cannot execute the Go API or worker, and it cannot persist `articles.db`, run Ollama, or run Qdrant.

The supported deployment is therefore split:

- GitHub Pages serves the static explorer and API documentation.
- A separate host runs the Go API.
- A worker process periodically fetches RSS feeds.
- Ollama and Qdrant provide optional semantic search.

## 1. Decide what to publish

The static assets are in [`api/web/static`](/home/ft/go/src/go-news/api/web/static). They include:

- `index.html` and the interactive explorer
- `css/` and `js/`
- `docs/index.html`
- API documentation assets

Pages can publish these assets safely, but the explorer is not a complete standalone application. Its JavaScript requests API paths such as `/articles`, `/search` and `/summary`, so it needs a separately hosted API.

The API's static UI also fetches `openapi.json` relative to the current page. That file must be included in the Pages artifact.

## 2. Enable GitHub Pages

1. Push the repository to GitHub.
2. Open **Settings**.
3. Open **Pages**.
4. Under **Build and deployment**, select **GitHub Actions**.
5. Add an Actions workflow and push it to the `main` branch.

## 3. Generate a Pages artifact

Create `.github/workflows/pages.yml`:

```yaml
name: Deploy static documentation to GitHub Pages

on:
  push:
    branches: [main]
  workflow_dispatch:

permissions:
  contents: read
  pages: write
  id-token: write

concurrency:
  group: pages
  cancel-in-progress: true

jobs:
  deploy:
    runs-on: ubuntu-latest
    environment:
      name: github-pages
      url: ${{ steps.deployment.outputs.page_url }}

    steps:
      - uses: actions/checkout@v4

      - name: Build static site
        run: |
          mkdir -p dist
          cp -R api/web/static/. dist/

      - name: Configure Pages
        uses: actions/configure-pages@v5

      - name: Upload Pages artifact
        uses: actions/upload-pages-artifact@v3
        with:
          path: dist

      - name: Deploy to GitHub Pages
        uses: actions/deploy-pages@v4
```

The example copies the static assets but the repository does not commit a generated
`api/web/static/openapi.json`. Generate it before the build by running the API:

```bash
go run ./api/cmd/api
```

In another terminal:

```bash
curl http://localhost:8080/openapi.json \
  > api/web/static/openapi.json
```

Commit the generated file and push it. The workflow can instead build the JSON with a Go helper or download it from a running API during deployment, but that second approach makes the build depend on a live service.

The YAML OpenAPI file can also be copied:

```sh
cp api/openapi/openapi.yaml api/web/static/openapi.yaml
```

The [docs page](/home/ft/go/src/go-news/api/web/static/docs/index.html) primarily needs `openapi.json`.

After deployment, GitHub normally assigns a URL such as:

```text
https://USERNAME.github.io/go-news/
```

## 4. Deploy the Go API separately

Run the API on a public host that supports Go applications:

```bash
go run ./api/cmd/api
```

For a permanent deployment, build and run the binary instead:

```bash
make build
./bin/api
```

Configure HTTPS and a domain, for example:

```text
https://api.example.com
```

Do not expose the API without HTTPS in a public deployment. Place it behind a reverse proxy and restrict unnecessary ports.

The API server must be able to reach Ollama and Qdrant if semantic search is enabled.

## 5. Connect the static explorer to the API

The browser JavaScript currently builds relative API URLs. That works when the UI and API are served by the same origin.

For GitHub Pages, define the deployed API origin in [app.js](/home/ft/go/src/go-news/api/web/static/js/app.js), for example:

```javascript
const API_BASE_URL = "https://api.example.com";
```

Then replace the fetch call with:

```javascript
fetch(`${API_BASE_URL}${url}`, {
  headers: { Accept: "application/json" },
  signal: controller.signal,
})
```

The API base URL must not include `/go-news`, because `/go-news` is the GitHub Pages path, not an API route.

## 6. Allow browser requests with CORS

The API must permit requests from the Pages origin, for example:

```text
https://USERNAME.github.io
```

Add CORS middleware to the Go server and permit only:

- The Pages origin
- `GET`
- `OPTIONS`

Do not use `Access-Control-Allow-Origin: *` for a private or authenticated API.

The API should handle preflight `OPTIONS` requests if the browser sends them.

For a custom Pages domain, allow that domain instead of or in addition to the `github.io` origin.

## 7. Run supporting services safely

Use [docker-compose.yml](/home/ft/go/src/go-news/docker-compose.yml) to start Ollama and Qdrant on an internal Docker/Podman network. Name the base file explicitly so the repository's local override — which publishes the ports on the loopback interface — is not merged:

```bash
docker compose -f docker-compose.yml up -d
# or
podman compose -f docker-compose.yml up -d
```

The base Compose file does not publish Ollama or Qdrant ports to the host. They are reachable only between containers on the `go-news-services` network.

This is deliberate:

- Ollama's HTTP port is not publicly exposed.
- Qdrant's HTTP and gRPC ports are not publicly exposed.
- Only the public reverse proxy or API host should be reachable from outside.

The repository also ships `docker-compose.override.yml` for the local `make run-api`/`make run-worker` setup; it binds the same ports to `127.0.0.1` and is picked up automatically by `docker compose up -d` without `-f`. In a deployment, always pass `-f docker-compose.yml` as shown above.

If the API and worker run outside Compose, configure an explicit, access-controlled route from that host to the services. Do not expose the service ports to `0.0.0.0` merely for local convenience.

## 8. Run the worker

Start the worker on the same server or network as the shared database:

```bash
go run ./worker/cmd/worker
```

For a service deployment:

```bash
./bin/worker
```

The API and worker must resolve the same persistent `articles.db`. If they run in separate containers or hosts, add a shared persistent volume or replace bbolt with a storage solution that supports separate processes and hosts.

## 9. Optional custom domain

For a custom Pages domain:

1. Open **Settings → Pages → Custom domain**.
2. Enter the domain or subdomain.
3. Configure the DNS record GitHub specifies.
4. Enable **Enforce HTTPS**.
5. Update the browser CORS origin and API base URL.

GitHub Pages HTTPS protects the static site, and the API should use HTTPS as well.

## 10. Deployment checklist

Before publishing:

- Do not commit secrets or API keys.
- Commit only the static assets and OpenAPI files.
- Use an HTTPS API origin.
- Configure CORS for the exact Pages origin.
- Keep Ollama and Qdrant ports private.
- Use authentication or network restrictions if the API contains sensitive data.
- Run the worker continuously and monitor feed failures.
- Use a persistent database location.
- Add logs and rate limits to the public API.
- Test the UI, documentation, article endpoint, and search endpoint after deployment.
