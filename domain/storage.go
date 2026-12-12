package domain

// ArticleReader provides read-only access to articles stored in the database.
type ArticleReader interface {
	GetRecent(n int) []*Article
	GetByID(id string) (*Article, error)
}

// Storage persists and retrieves articles
type Storage interface {
	ArticleReader

	AddArticles(articles []*Article) error
}
