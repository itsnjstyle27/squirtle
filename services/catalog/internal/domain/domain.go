// Package domain holds catalog's types and query rules.
package domain

import (
	"context"
	"errors"
	"strings"
)

// ErrNotFound is returned for unknown products.
var ErrNotFound = errors.New("not found")

// Category groups products on the home page. Categories belong to a section
// ("Grocery & Kitchen") and contain subcategories (the category page's rail).
type Category struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Emoji         string        `json:"emoji"`
	Section       string        `json:"section"`
	ProductCount  int           `json:"product_count"`
	Subcategories []Subcategory `json:"subcategories"`
}

// Subcategory narrows a category ("Milk" inside "Dairy, Bread & Eggs").
type Subcategory struct {
	ID           string `json:"id"`
	CategoryID   string `json:"category_id"`
	Name         string `json:"name"`
	Emoji        string `json:"emoji"`
	ProductCount int    `json:"product_count"`
}

// Section is a home-page group of categories, in display order.
type Section struct {
	Name        string   `json:"name"`
	CategoryIDs []string `json:"category_ids"`
}

// Highlight is one fact on the product page ("Shelf life: 2-7 days").
type Highlight struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Product is a sellable SKU. Prices are integer paise: never floats for money.
// Description and Highlights are filled only for the single-product read.
type Product struct {
	ID            string      `json:"id"`
	CategoryID    string      `json:"category_id"`
	SubcategoryID string      `json:"subcategory_id"`
	Name          string      `json:"name"`
	Brand         string      `json:"brand"`
	Unit          string      `json:"unit"`
	PricePaise    int64       `json:"price_paise"`
	MRPPaise      int64       `json:"mrp_paise"`
	Emoji         string      `json:"emoji"`
	Active        bool        `json:"active"`
	MaxPerOrder   int         `json:"max_per_order"`
	Bestseller    bool        `json:"bestseller"`
	Description   string      `json:"description,omitempty"`
	Highlights    []Highlight `json:"highlights,omitempty"`
}

// Suggestion is one search-as-you-type hit.
type Suggestion struct {
	Kind       string `json:"kind"` // product | category | subcategory
	ID         string `json:"id"`
	Name       string `json:"name"`
	Emoji      string `json:"emoji"`
	CategoryID string `json:"category_id"`
}

// Trending is shown under an empty search box.
var Trending = []string{"milk", "bread", "eggs", "chips", "cold drink", "ice cream", "atta", "onion", "coffee", "noodles"}

// Sort orders a product list.
type Sort string

// Supported sorts. The default ("relevance") is best match for a search and
// most popular first otherwise.
const (
	SortRelevance Sort = "relevance"
	SortPriceAsc  Sort = "price_asc"
	SortPriceDesc Sort = "price_desc"
	SortDiscount  Sort = "discount"
	SortName      Sort = "name"
)

// Query filters the product list. IDs wins over everything else; otherwise
// Search, Category, Subcategory and Bestseller combine.
type Query struct {
	IDs         []string
	Search      string
	Category    string
	Subcategory string
	Bestseller  bool
	Sort        Sort
	Limit       int
}

// Repo is the persistence port.
type Repo interface {
	Categories(ctx context.Context) ([]Category, error)
	Products(ctx context.Context, q Query) ([]Product, error)
	Product(ctx context.Context, id string) (Product, error)
	Similar(ctx context.Context, id string, limit int) ([]Product, error)
	Suggest(ctx context.Context, term string, limit int) ([]Suggestion, error)
}

// Limits for list queries.
const (
	DefaultLimit = 200
	MaxIDs       = 200
	MaxSearchLen = 64 // characters
)

// Normalize trims the search term, clamps the limit, dedupes IDs and
// defaults the sort.
func (q Query) Normalize() Query {
	q.Search = NormalizeTerm(q.Search)
	if q.Limit <= 0 || q.Limit > DefaultLimit {
		q.Limit = DefaultLimit
	}
	switch q.Sort {
	case SortPriceAsc, SortPriceDesc, SortDiscount, SortName:
	default:
		q.Sort = SortRelevance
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

// NormalizeTerm lower-cases, trims and bounds a search term, and drops bytes
// Postgres would refuse (invalid UTF-8 and NUL).
func NormalizeTerm(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
	s = strings.ToLower(strings.TrimSpace(s))
	if r := []rune(s); len(r) > MaxSearchLen {
		s = string(r[:MaxSearchLen])
	}
	return s
}

// LikePattern escapes LIKE wildcards in a search term and wraps it in %...%.
func LikePattern(term string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(term) + "%"
}

// Sections groups categories (already in display order) by their section,
// keeping the order in which each section first appears.
func Sections(cats []Category) []Section {
	var out []Section
	idx := map[string]int{}
	for _, c := range cats {
		i, ok := idx[c.Section]
		if !ok {
			i = len(out)
			idx[c.Section] = i
			out = append(out, Section{Name: c.Section})
		}
		out[i].CategoryIDs = append(out[i].CategoryIDs, c.ID)
	}
	return out
}
