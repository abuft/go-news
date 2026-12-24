// Command worker periodically fetches a configured list of RSS feeds and stores
// their articles in the BoltDB database shared with the API. When the semantic
// search services (Ollama and Qdrant) are reachable, the stored articles are
// also indexed for search; the -backfill flag indexes articles that are already
// in the database.
package main

import (
	"context"
	"flag"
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

// articleIndexer indexes stored articles for semantic search.
type articleIndexer interface {
	// IndexArticles indexes the given articles and returns how many succeeded.
	IndexArticles(ctx context.Context, articles []*domain.Article) int
}

// fetchAndStore fetches all feeds in urls, stores the retrieved articles in a
// single write transaction, and does not index them for semantic search.
func fetchAndStore(ctx context.Context, fetcher domain.Fetcher, dbPath string, urls []string) {
	fetchAndIndex(ctx, fetcher, dbPath, urls, nil)
}

// fetchAndIndex fetches all feeds in urls, stores the retrieved articles in a
// single write transaction, and, when indexer is not nil, indexes them for
// semantic search.
//
// Feeds that fail to download or parse are logged and skipped. The database is
// opened only after fetching completes and closed before indexing starts, so
// the BoltDB write lock is not held during the (slow) embedding requests.
func fetchAndIndex(ctx context.Context, fetcher domain.Fetcher, dbPath string, urls []string, indexer articleIndexer) {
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

	if err := store.AddArticles(ctx, articles); err != nil {
		log.Printf("Error storing articles: %v", err)
		closeStore(store)
		return
	}

	// Release the write lock before embedding and uploading the vectors.
	closeStore(store)

	if indexer != nil {
		indexer.IndexArticles(ctx, articles)
	}

	for _, feed := range fetched {
		fmt.Printf("Fetched and stored %d articles from %s\n", len(feed.Articles), feed.Title)
	}
}

// closeStore closes store and logs any error.
func closeStore(store *storage.BoltStore) {
	if err := store.Close(); err != nil {
		log.Printf("Error closing storage: %v", err)
	}
}

// backfillIndex indexes every article that is already stored in the database.
func backfillIndex(ctx context.Context, boltReader *storage.BoltReader, indexer articleIndexer) error {
	articles, err := boltReader.GetAll()
	if err != nil {
		return fmt.Errorf("failed to load stored articles: %w", err)
	}

	if len(articles) == 0 {
		fmt.Println("No stored articles to index")
		return nil
	}

	fmt.Printf("Indexing %d stored articles for semantic search...\n", len(articles))
	indexed := indexer.IndexArticles(ctx, articles)
	fmt.Printf("Indexed %d of %d stored articles\n", indexed, len(articles))

	return nil
}

// main initializes the database, fetches the feeds once immediately, then keeps
// fetching them on a fixed interval until the process is asked to shut down.
// With -backfill it only indexes the articles that are already stored.
func main() {
	backfill := flag.Bool("backfill", false, "index all stored articles for semantic search and exit")
	interval := flag.Int("interval", 5, "interval in minutes for fetching new feeds")
	flag.Parse()

	// Create the database and articles bucket up front, then release the lock so
	// the API process can open the file while the worker idles between cycles.
	baseStore, err := storage.NewBoltStore(dbPath, false)
	if err != nil {
		log.Fatalf("failed to initialize storage: %v", err)
	}
	closeStore(baseStore)

	// ctx is cancelled when a shutdown signal arrives, which stops in-flight
	// fetches, embeddings and the loop below.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	boltReader := storage.NewBoltReader(dbPath)

	// Semantic indexing is optional: when Qdrant is unavailable the worker keeps
	// storing articles and search stays unavailable until the next start.
	var indexer articleIndexer
	searchStore, err := storage.NewSearchStoreWithDefaults(ctx, boltReader)
	if err != nil {
		log.Printf("semantic search disabled: %v", err)
	} else {
		indexer = searchStore
	}

	if *backfill {
		if indexer == nil {
			log.Fatal("cannot backfill: semantic search is unavailable")
		}
		if err := backfillIndex(ctx, boltReader, indexer); err != nil {
			log.Fatal(err)
		}
		return
	}

	fetcher := reader.NewRSSReader()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Wait for a shutdown signal and cancel the context so the loop can exit.
	go func() {
		<-sigChan
		fmt.Println("\nShutdown signal received, stopping worker...")
		cancel()
	}()

	fmt.Printf("Worker started, fetching feeds every %d minutes...\n", *interval)
	ticker := time.NewTicker(time.Duration(*interval) * time.Minute)
	defer ticker.Stop()

	// Fetch once at startup so the API has data without waiting for a tick.
	fetchAndIndex(ctx, fetcher, dbPath, feeds, indexer)

	for {
		select {
		case <-ticker.C:
			fetchAndIndex(ctx, fetcher, dbPath, feeds, indexer)
		case <-ctx.Done():
			fmt.Println("Worker stopped gracefully")
			return
		}
	}
}
