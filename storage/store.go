// Package storage provides a bbolt-backed implementation of the domain storage
// interfaces.
//
// bbolt locks the database file for as long as a handle is open, so the worker
// and API processes open the file only for the duration of a single operation
// and close it immediately afterwards (see BoltReader for the read side).
package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/abuft/go-news/domain"
	"go.etcd.io/bbolt"
)

const (
	// articlesBucketName is the name of the top-level bbolt bucket holding the
	// articles.
	articlesBucketName = "articles"

	// openTimeout is how long bbolt keeps retrying to acquire the database file
	// lock before returning a timeout error. The worker and the API open the
	// file independently, so a short grace period absorbs the overlap.
	openTimeout = 5 * time.Second
)

var _ domain.Storage = (*BoltStore)(nil)

// BoltStore implements domain.Storage on top of a bbolt database file.
type BoltStore struct {
	// db is the underlying BoltDB database instance.
	db *bbolt.DB
}

// NewBoltStore opens the BoltDB database file at dbPath. When readOnly is
// false, the articles bucket is created if it does not exist yet.
//
// The returned store holds the database file lock until Close is called, so
// callers should keep it open for as short a time as possible. BoltReader wraps
// this behaviour for read access.
func NewBoltStore(dbPath string, readOnly bool) (*BoltStore, error) {
	// Open the BoltDB database file. bbolt retries acquiring the file lock
	// until openTimeout expires.
	db, err := bbolt.Open(dbPath, 0600, &bbolt.Options{
		Timeout:  openTimeout,
		ReadOnly: readOnly,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to open BoltDB database: %w", err)
	}

	if !readOnly {
		// Create the articles bucket if it doesn't exist.
		err = db.Update(func(tx *bbolt.Tx) error {
			_, err := tx.CreateBucketIfNotExists([]byte(articlesBucketName))
			return err
		})
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("failed to create articles bucket: %w", err)
		}
	}

	return &BoltStore{db: db}, nil
}

// Close closes the database file and releases its lock.
func (s *BoltStore) Close() error {
	return s.db.Close()
}

// AddArticles stores all articles in a single transaction. Articles are keyed
// by ID, so storing an article that already exists replaces the previous copy.
func (s *BoltStore) AddArticles(ctx context.Context, articles []*domain.Article) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	return s.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(articlesBucketName))
		if bucket == nil {
			return fmt.Errorf("articles bucket not found")
		}

		// JSON-encode each article and store it under its ID.
		for _, article := range articles {
			if err := ctx.Err(); err != nil {
				return err
			}
			if article == nil {
				return fmt.Errorf("cannot store a nil article")
			}
			if article.ID == "" {
				return fmt.Errorf("cannot store article with an empty ID")
			}

			data, err := json.Marshal(article)
			if err != nil {
				return fmt.Errorf("failed to marshal article %s: %w",
					article.ID, err)
			}

			if err := bucket.Put([]byte(article.ID), data); err != nil {
				return fmt.Errorf("failed to store article %s: %w",
					article.ID, err)
			}
		}

		return nil
	})
}

// GetRecent returns up to n articles sorted by publication date, newest first.
// Articles without a publication date are returned at the end.
func (s *BoltStore) GetRecent(n int) ([]*domain.Article, error) {
	var articles []*domain.Article
	if n <= 0 {
		return articles, nil
	}

	// Read and decode every article in a single read-only transaction.
	err := s.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(articlesBucketName))
		if bucket == nil {
			return nil // No articles have been stored yet.
		}

		return bucket.ForEach(func(k, v []byte) error {
			var article domain.Article
			if err := json.Unmarshal(v, &article); err != nil {
				return fmt.Errorf("failed to unmarshal article: %w", err)
			}
			articles = append(articles, &article)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}

	// Sort by publication date, newest first
	slices.SortFunc(articles, func(a, b *domain.Article) int {
		if a.Published == nil && b.Published == nil {
			return 0
		}
		if a.Published == nil {
			return 1 // nil published dates sort to the end
		}
		if b.Published == nil {
			return -1 // non-nil comes before nil
		}
		// Compare b to a (reverse order) for newest first
		return b.Published.Compare(*a.Published)
	})

	// Clamp n to the number of stored articles so slicing never panics.
	if n > len(articles) {
		n = len(articles)
	}

	return articles[:n], nil
}

// GetByID returns the article with the given ID. When no article matches, it
// returns a nil article and a nil error.
func (s *BoltStore) GetByID(id string) (*domain.Article, error) {
	var article *domain.Article

	err := s.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket([]byte(articlesBucketName))
		if bucket == nil {
			return fmt.Errorf("articles bucket not found")
		}

		data := bucket.Get([]byte(id))
		if data == nil {
			return nil // Article not found
		}

		article = &domain.Article{}
		if err := json.Unmarshal(data, article); err != nil {
			return fmt.Errorf("failed to unmarshal article: %w", err)
		}

		return nil
	})

	return article, err
}
