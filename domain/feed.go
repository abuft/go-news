package domain

// Feed represents an RSS/Atom feed.
type Feed struct {
	// Title is the name of the feed, for example "BBC News".
	Title string
	// Description is the feed's own description or tagline.
	Description string
	// Link is the URL of the website the feed belongs to.
	Link string
	// Articles are the items contained in the feed.
	Articles []*Article
}
