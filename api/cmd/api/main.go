// Command api serves the articles stored in the shared BoltDB database as JSON
// over HTTP.
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/abuft/go-news/api/internal/handlers"
	"github.com/abuft/go-news/api/openapi"
	"github.com/abuft/go-news/api/web"
	"github.com/abuft/go-news/domain"
	"github.com/abuft/go-news/storage"
)

// dbPath is the BoltDB file shared with the worker. It is resolved relative to
// the process working directory, so the API must be started from the repository
// root (or the path adjusted) to see the same file as the worker.
const dbPath = "./articles.db"

// listenAddr is the address the HTTP server listens on.
const listenAddr = ":8080"

// main wires the article reader and HTTP handlers together and starts the
// server on listenAddr.
func main() {
	// bbolt locks the database file while a handle is open, so the API opens it
	// per request instead of holding it open: the worker process must be able to
	// open the same file to store new articles.
	reader := storage.NewBoltReader(dbPath)

	// Semantic search additionally requires Ollama and Qdrant. The handler
	// answers 503 Service Unavailable when the store could not be initialized.
	var searchable domain.Searchable
	store, err := storage.NewSearchStoreWithDefaults(context.Background(), reader)
	if err != nil {
		log.Printf("failed to initialize search store: %v", err)
		log.Println("continuing with basic storage only, search will not work")
	} else {
		defer store.Close()
		searchable = store
	}

	mux := newMux(reader, searchable)

	log.Printf("Starting API server on %s", listenAddr)
	if err := http.ListenAndServe(listenAddr, mux); err != nil {
		log.Fatal(err)
	}
}

// newMux builds the API's route table. It is separate from main so tests can
// exercise the complete route set with in-memory fakes.
func newMux(articles domain.ArticleReader, searchable domain.Searchable) *http.ServeMux {
	mux := http.NewServeMux()

	// The article endpoints only need the article reader, so they keep working
	// even when the search services are unavailable.
	articleHandlers := handlers.NewArticleHandlers(articles)
	mux.HandleFunc("/articles", articleHandlers.HandleArticles)
	mux.HandleFunc("/articles/recent", articleHandlers.HandleRecent)

	searchHandlers := handlers.NewSearchHandlers(searchable)
	mux.HandleFunc("/search", searchHandlers.HandleSearch)

	// Serve the embedded OpenAPI document and the static web UI (including
	// /docs/). The exact API routes above take precedence over the catch-all.
	openapi.Register(mux)
	mux.Handle("/", http.FileServer(http.FS(web.FS())))

	return mux
}
