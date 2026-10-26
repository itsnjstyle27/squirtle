// Package store implements catalog persistence with plain SQL over pgx.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/services/catalog/internal/domain"
)

// Store is the pgx-backed domain.Repo.
type Store struct{ DB *pgxpool.Pool }

const productCols = `p.id, p.category_id, COALESCE(p.subcategory_id, ''), p.name, p.brand, p.unit,
	p.price_paise, p.mrp_paise, p.emoji, p.active, p.max_per_order, p.bestseller`

func scanProduct(row pgx.Row) (domain.Product, error) {
	var p domain.Product
	err := row.Scan(&p.ID, &p.CategoryID, &p.SubcategoryID, &p.Name, &p.Brand, &p.Unit,
		&p.PricePaise, &p.MRPPaise, &p.Emoji, &p.Active, &p.MaxPerOrder, &p.Bestseller)
	return p, err
}

// Categories returns every category, in display order, with its active
// product count and its subcategories.
func (s *Store) Categories(ctx context.Context) ([]domain.Category, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT c.id, c.name, c.emoji, c.section, count(p.id) FILTER (WHERE p.active)
		FROM categories c LEFT JOIN products p ON p.category_id = c.id
		GROUP BY c.id ORDER BY c.position`)
	if err != nil {
		return nil, err
	}
	cats, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Category, error) {
		var c domain.Category
		err := r.Scan(&c.ID, &c.Name, &c.Emoji, &c.Section, &c.ProductCount)
		c.Subcategories = []domain.Subcategory{}
		return c, err
	})
	if err != nil {
		return nil, err
	}
	rows, err = s.DB.Query(ctx, `
		SELECT s.id, s.category_id, s.name, s.emoji, count(p.id) FILTER (WHERE p.active)
		FROM subcategories s LEFT JOIN products p ON p.subcategory_id = s.id
		GROUP BY s.id ORDER BY s.category_id, s.position`)
	if err != nil {
		return nil, err
	}
	subs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Subcategory, error) {
		var sc domain.Subcategory
		err := r.Scan(&sc.ID, &sc.CategoryID, &sc.Name, &sc.Emoji, &sc.ProductCount)
		return sc, err
	})
	if err != nil {
		return nil, err
	}
	byID := make(map[string]int, len(cats))
	for i, c := range cats {
		byID[c.ID] = i
	}
	for _, sc := range subs {
		if i, ok := byID[sc.CategoryID]; ok {
			cats[i].Subcategories = append(cats[i].Subcategories, sc)
		}
	}
	return cats, nil
}

// Products lists products matching q (already normalized).
func (s *Store) Products(ctx context.Context, q domain.Query) ([]domain.Product, error) {
	if len(q.IDs) > 0 {
		// Includes inactive products: an order may reference a delisted item.
		rows, err := s.DB.Query(ctx, `SELECT `+productCols+` FROM products p WHERE p.id = ANY($1) ORDER BY p.name`, q.IDs)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Product, error) { return scanProduct(r) })
	}

	where := []string{"p.active"}
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	relevance := "p.popularity DESC, p.name"
	if q.Search != "" {
		// Substring match, or a close word match for typos (pg_trgm <% operator).
		term := arg(q.Search)
		where = append(where, fmt.Sprintf("(p.search LIKE %s OR %s <%% p.search)", arg(domain.LikePattern(q.Search)), term))
		relevance = fmt.Sprintf("word_similarity(%s, p.search) DESC, p.popularity DESC, p.name", term)
	} else if q.Category == "" && q.Subcategory == "" {
		relevance = "c.position, p.popularity DESC, p.name"
	}
	if q.Category != "" {
		where = append(where, "p.category_id = "+arg(q.Category))
	}
	if q.Subcategory != "" {
		where = append(where, "p.subcategory_id = "+arg(q.Subcategory))
	}
	if q.Bestseller {
		where = append(where, "p.bestseller")
	}
	order := map[domain.Sort]string{
		domain.SortPriceAsc:  "p.price_paise, p.name",
		domain.SortPriceDesc: "p.price_paise DESC, p.name",
		domain.SortDiscount:  "(p.mrp_paise - p.price_paise)::float8 / p.mrp_paise DESC, p.name",
		domain.SortName:      "p.name",
	}[q.Sort]
	if order == "" {
		order = relevance
	}
	sql := `SELECT ` + productCols + ` FROM products p JOIN categories c ON c.id = p.category_id
		WHERE ` + strings.Join(where, " AND ") + ` ORDER BY ` + order + ` LIMIT ` + arg(q.Limit)
	rows, err := s.DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Product, error) { return scanProduct(r) })
}

// Product returns one product with its description and highlights.
func (s *Store) Product(ctx context.Context, id string) (domain.Product, error) {
	var p domain.Product
	err := s.DB.QueryRow(ctx, `SELECT `+productCols+`, p.description, p.highlights FROM products p WHERE p.id = $1`, id).
		Scan(&p.ID, &p.CategoryID, &p.SubcategoryID, &p.Name, &p.Brand, &p.Unit,
			&p.PricePaise, &p.MRPPaise, &p.Emoji, &p.Active, &p.MaxPerOrder, &p.Bestseller, &p.Description, &p.Highlights)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, domain.ErrNotFound
	}
	return p, err
}

// Similar returns other products from the same subcategory, then the same
// category, most popular first.
func (s *Store) Similar(ctx context.Context, id string, limit int) ([]domain.Product, error) {
	rows, err := s.DB.Query(ctx, `
		WITH me AS (SELECT category_id, subcategory_id FROM products WHERE id = $1)
		SELECT `+productCols+` FROM products p, me
		WHERE p.active AND p.id <> $1 AND p.category_id = me.category_id
		ORDER BY (p.subcategory_id IS NOT DISTINCT FROM me.subcategory_id) DESC, p.popularity DESC, p.name
		LIMIT $2`, id, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Product, error) { return scanProduct(r) })
}

// Suggest returns a few categories, subcategories and products matching a
// partial search term.
func (s *Store) Suggest(ctx context.Context, term string, limit int) ([]domain.Suggestion, error) {
	rows, err := s.DB.Query(ctx, `
		(SELECT 'category', c.id, c.name, c.emoji, c.id, 0 AS rank FROM categories c
		 WHERE lower(c.name) LIKE $1 LIMIT 2)
		UNION ALL
		(SELECT 'subcategory', s.id, s.name, s.emoji, s.category_id, 1 FROM subcategories s
		 WHERE lower(s.name) LIKE $1 LIMIT 3)
		UNION ALL
		(SELECT 'product', p.id, p.name, p.emoji, p.category_id, 2 FROM products p
		 WHERE p.active AND (p.search LIKE $1 OR $2 <% p.search)
		 ORDER BY word_similarity($2, p.search) DESC, p.popularity DESC LIMIT $3)
		ORDER BY rank`, domain.LikePattern(term), term, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Suggestion, error) {
		var sg domain.Suggestion
		var rank int
		err := r.Scan(&sg.Kind, &sg.ID, &sg.Name, &sg.Emoji, &sg.CategoryID, &rank)
		return sg, err
	})
}
