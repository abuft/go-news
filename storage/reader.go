package storage

import (
	"math"

	"github.com/abuft/go-news/domain"
)

var _ domain.ArticleReader = (*BoltReader)(nil)

// BoltReader provides read access to a BoltDB database by opening it for the
// duration of each call and closing it immediately afterwards.
//
// bbolt holds an OS-level file lock for as long as a database handle is open,
// so a long-lived read-only handle would prevent the worker process from
// opening the file to store new articles. Short-lived handles let the worker
// and the API share the same database file.
type BoltReader struct {
	// dbPath is the path to the BoltDB database file.
	dbPath string
}

// NewBoltReader returns a BoltReader for the database file at dbPath. The file
// is not opened until one of the reading methods is called.
func NewBoltReader(dbPath string) *BoltReader {
	return &BoltReader{dbPath: dbPath}
}

// GetRecent returns up to n articles sorted by publication date, newest first.
// The database is opened for the duration of the read only.
func (r *BoltReader) GetRecent(n int) ([]*domain.Article, error) {
	if n <= 0 {
		return []*domain.Article{}, nil
	}
	store, err := NewBoltStore(r.dbPath, true)
	if err != nil {
		return nil, err
	}
	defer store.Close()

	return store.GetRecent(n)
}

// GetByID returns the article with the given ID, or a nil article when no
// matching article exists. The database is opened for the duration of the read
// only.
func (r *BoltReader) GetByID(id string) (*domain.Article, error) {
	store, err := NewBoltStore(r.dbPath, true)
	if err != nil {
		return nil, err
	}
	defer store.Close()

	return store.GetByID(id)
}

// GetAll returns every stored article, newest first. It is used to backfill the
// semantic search index. The database is opened for the duration of the read
// only.
func (r *BoltReader) GetAll() ([]*domain.Article, error) {
	store, err := NewBoltStore(r.dbPath, true)
	if err != nil {
		return nil, err
	}
	defer store.Close()

	return store.GetRecent(math.MaxInt)
}
