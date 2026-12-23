// Command api serves the articles stored in the shared BoltDB database as JSON
// over HTTP.
package main

import (
	"fmt"
	"log"
	"net/http"

	"github.com/abuft/go-news/api/internal/handlers"
	"github.com/abuft/go-news/storage"
)

// dbPath is the BoltDB file shared with the worker. It is resolved relative to
// the process working directory, so the API must be started from the repository
// root (or the path adjusted) to see the same file as the worker.
const dbPath = "./articles.db"

// main wires the article reader and HTTP handlers together and starts the
// server on :8080.
func main() {
	// bbolt locks the database file while a handle is open, so the API opens it
	// per request instead of holding it open: the worker process must be able to
	// open the same file to store new articles.
	reader := storage.NewBoltReader(dbPath)

	h := handlers.New(reader)

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	fmt.Println("Starting API server on :8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}
