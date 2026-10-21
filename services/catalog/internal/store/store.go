// Package store implements catalog persistence with plain SQL over pgx.
package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/services/catalog/internal/domain"
)

// Store is the pgx-backed domain.Repo.
type Store struct{ DB *pgxpool.Pool }

const productCols = `p.id, p.category_id, p.name, p.brand, p.unit, p.price_paise, p.mrp_paise, p.emoji, p.active`

func scanProduct(row pgx.Row) (domain.Product, error) {
	var p domain.Product
	err := row.Scan(&p.ID, &p.CategoryID, &p.Name, &p.Brand, &p.Unit, &p.PricePaise, &p.MRPPaise, &p.Emoji, &p.Active)
	return p, err
}

// Categories returns every category with its active product count.
func (s *Store) Categories(ctx context.Context) ([]domain.Category, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT c.id, c.name, c.emoji, count(p.id) FILTER (WHERE p.active)
		FROM categories c LEFT JOIN products p ON p.category_id = c.id
		GROUP BY c.id ORDER BY c.position`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Category, error) {
		var c domain.Category
		err := r.Scan(&c.ID, &c.Name, &c.Emoji, &c.ProductCount)
		return c, err
	})
}

// Products lists products matching q (already normalized).
func (s *Store) Products(ctx context.Context, q domain.Query) ([]domain.Product, error) {
	var rows pgx.Rows
	var err error
	switch {
	case len(q.IDs) > 0:
		// Includes inactive products: an order may reference a delisted item.
		rows, err = s.DB.Query(ctx, `SELECT `+productCols+` FROM products p WHERE p.id = ANY($1) ORDER BY p.name`, q.IDs)
	case q.Search != "":
		// Substring match, or a close word match for typos (pg_trgm <% operator).
		rows, err = s.DB.Query(ctx, `
			SELECT `+productCols+` FROM products p
			WHERE p.active AND (p.search LIKE $1 OR $2 <% p.search)
			ORDER BY word_similarity($2, p.search) DESC, p.name
			LIMIT $3`, domain.LikePattern(q.Search), q.Search, q.Limit)
	case q.Category != "":
		rows, err = s.DB.Query(ctx, `
			SELECT `+productCols+` FROM products p
			WHERE p.active AND p.category_id = $1 ORDER BY p.name LIMIT $2`, q.Category, q.Limit)
	default:
		rows, err = s.DB.Query(ctx, `
			SELECT `+productCols+` FROM products p JOIN categories c ON c.id = p.category_id
			WHERE p.active ORDER BY c.position, p.name LIMIT $1`, q.Limit)
	}
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Product, error) { return scanProduct(r) })
}

// Product returns one product.
func (s *Store) Product(ctx context.Context, id string) (domain.Product, error) {
	p, err := scanProduct(s.DB.QueryRow(ctx, `SELECT `+productCols+` FROM products p WHERE p.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, domain.ErrNotFound
	}
	return p, err
}
