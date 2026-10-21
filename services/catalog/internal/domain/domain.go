// Package domain holds catalog's types and query rules.
package domain

import (
	"context"
	"errors"
	"strings"
)

// ErrNotFound is returned for unknown products.
var ErrNotFound = errors.New("not found")

// Category groups products on the home page.
type Category struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Emoji        string `json:"emoji"`
	ProductCount int    `json:"product_count"`
}

// Product is a sellable SKU. Prices are integer paise: never floats for money.
type Product struct {
	ID         string `json:"id"`
	CategoryID string `json:"category_id"`
	Name       string `json:"name"`
	Brand      string `json:"brand"`
	Unit       string `json:"unit"`
	PricePaise int64  `json:"price_paise"`
	MRPPaise   int64  `json:"mrp_paise"`
	Emoji      string `json:"emoji"`
	Active     bool   `json:"active"`
}

// Query filters the product list. At most one of IDs, Search or Category is
// normally set; IDs wins, then Search, then Category.
type Query struct {
	IDs      []string
	Search   string
	Category string
	Limit    int
}

// Repo is the persistence port.
type Repo interface {
	Categories(ctx context.Context) ([]Category, error)
	Products(ctx context.Context, q Query) ([]Product, error)
	Product(ctx context.Context, id string) (Product, error)
}

// Limits for list queries.
const (
	DefaultLimit = 200
	MaxIDs       = 200
)

// Normalize trims the search term, clamps the limit and dedupes IDs.
func (q Query) Normalize() Query {
	q.Search = strings.ToLower(strings.TrimSpace(q.Search))
	if len(q.Search) > 64 {
		q.Search = q.Search[:64]
	}
	if q.Limit <= 0 || q.Limit > DefaultLimit {
		q.Limit = DefaultLimit
	}
	seen := make(map[string]bool, len(q.IDs))
	ids := q.IDs[:0:0]
	for _, id := range q.IDs {
		if id = strings.TrimSpace(id); id != "" && !seen[id] && len(ids) < MaxIDs {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	q.IDs = ids
	return q
}

// LikePattern escapes LIKE wildcards in a search term and wraps it in %...%.
func LikePattern(term string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(term) + "%"
}
