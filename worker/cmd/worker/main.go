// Command worker periodically fetches a configured list of RSS feeds and stores
// their articles in the BoltDB database shared with the API.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/abuft/go-news/domain"
	"github.com/abuft/go-news/storage"
	"github.com/abuft/go-news/worker/internal/reader"
)

// feeds lists the RSS feed URLs that are fetched on every cycle.
var feeds = []string{
	"https://rss.nytimes.com/services/xml/rss/nyt/World.xml",
	"https://feeds.bbci.co.uk/news/rss.xml",
	"https://www.heise.de/rss/heise-atom.xml",
}

// dbPath is the BoltDB file shared with the API. It is resolved relative to the
// process working directory, so the worker must be started from the repository
// root (or the path adjusted) to see the same file as the API.
const dbPath = "./articles.db"

// fetchAndStore fetches all feeds in urls and stores the retrieved articles in a
// single write transaction. Feeds that fail to download or parse are logged and
// skipped. The database is opened only after fetching completes so the file
// lock is held for as short a time as possible.
func fetchAndStore(ctx context.Context, fetcher domain.Fetcher, dbPath string, urls []string) {
	// Fetch every feed first, without holding the database lock.
	var fetched []*domain.Feed
	for _, url := range urls {
		feed, err := fetcher.FetchFeed(ctx, url)
		if err != nil {
			log.Printf("Error fetching %s. %v", url, err)
			continue
		}

		fetched = append(fetched, feed)
	}

	if len(fetched) == 0 {
		return
	}

	// Collect the articles from all feeds so they can be stored in one
	// transaction.
	var articles []*domain.Article
	for _, feed := range fetched {
		articles = append(articles, feed.Articles...)
	}

	// Open the database only for the write and close it immediately afterwards.
	// bbolt holds an OS-level file lock while a handle is open, so keeping it
	// open would prevent the API process from reading the database. Feeds are
	// fetched before the database is opened to keep the lock held as briefly as
	// possible.
	store, err := storage.NewBoltStore(dbPath, false)
	if err != nil {
		log.Printf("Error opening storage: %v", err)
		return
	}
	defer store.Close()

	if err := store.AddArticles(articles); err != nil {
		log.Printf("Error storing articles: %v", err)
		return
	}

	for _, feed := range fetched {
		fmt.Printf("Fetched and stored %d articles from %s\n", len(feed.Articles), feed.Title)
	}
}

// main initializes the database, fetches the feeds once immediately, then keeps
// fetching them on a fixed interval until the process is asked to shut down.
func main() {
	// Create the database and articles bucket up front, then release the lock so
	// the API process can open the file while the worker idles between cycles.
	store, err := storage.NewBoltStore(dbPath, false)
	if err != nil {
		log.Fatalf("failed to initialize storage: %v", err)
	}
	if err := store.Close(); err != nil {
		log.Printf("failed to close storage: %v", err)
	}

	fetcher := reader.NewRSSReader()

	// ctx is cancelled when a shutdown signal arrives, which stops in-flight
	// fetches and ends the loop below.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Wait for a shutdown signal and cancel the context so the loop can exit.
	go func() {
		<-sigChan
		fmt.Println("\nShutdown signal received, stopping worker...")
		cancel()
	}()

	fmt.Println("Worker started, fetching feeds every 5 minutes...")
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	// Fetch once at startup so the API has data without waiting for a tick.
	fetchAndStore(ctx, fetcher, dbPath, feeds)

	for {
		select {
		case <-ticker.C:
			fetchAndStore(ctx, fetcher, dbPath, feeds)
		case <-ctx.Done():
			fmt.Println("Worker stopped gracefully")
			return
		}
	}
}
