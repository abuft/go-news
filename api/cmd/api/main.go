// Command api serves the articles stored in the shared BoltDB database as JSON
// over HTTP.
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/abuft/go-news/api/internal/handlers"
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

	mux := http.NewServeMux()

	// The article endpoints only need the BoltDB reader, so they keep working
	// even when the search services are unavailable.
	articleHandlers := handlers.NewArticleHandlers(reader)
	mux.HandleFunc("/articles", articleHandlers.HandleArticles)
	mux.HandleFunc("/articles/recent", articleHandlers.HandleRecent)

	// Semantic search additionally requires Ollama and Qdrant. When they cannot
	// be reached, log the problem and keep serving the article endpoints.
	store, err := storage.NewSearchStoreWithDefaults(context.Background(), reader)
	if err != nil {
		log.Printf("failed to initialize search store: %v", err)
		log.Println("continuing with basic storage only, search will not work")
	} else {
		defer store.Close()

		searchHandlers := handlers.NewSearchHandlers(store)
		mux.HandleFunc("/search", searchHandlers.HandleSearch)
	}

	log.Printf("Starting API server on %s", listenAddr)
	if err := http.ListenAndServe(listenAddr, mux); err != nil {
		log.Fatal(err)
	}
}
