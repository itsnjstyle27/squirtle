// Package domain holds cart rules. A cart is a scratchpad: it records intent,
// not a promise. Stock is only promised when the order saga reserves it.
package domain

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Limits.
const (
	MaxQty   = 20
	MaxLines = 30
)

// Errors mapped by the API.
var (
	ErrInvalidQty     = errors.New("qty must be between 0 and 20")
	ErrTooManyLines   = errors.New("a cart can hold at most 30 different products")
	ErrUnknownProduct = errors.New("product does not exist or is no longer sold")
)

// InsufficientStock is returned by the soft stock check.
type InsufficientStock struct{ Available int }

func (e InsufficientStock) Error() string { return "not enough stock" }

// OverLimit is returned when a quantity exceeds the product's per-order limit.
type OverLimit struct {
	Name  string
	Limit int
}

func (e OverLimit) Error() string {
	return fmt.Sprintf("you can add at most %d of %s", e.Limit, e.Name)
}

// Line is one stored cart line.
type Line struct {
	ProductID string
	Qty       int
}

// View is a cart line enriched with catalog and inventory data.
type View struct {
	ProductID      string `json:"product_id"`
	Name           string `json:"name"`
	Unit           string `json:"unit"`
	Emoji          string `json:"emoji"`
	PricePaise     int64  `json:"price_paise"`
	MRPPaise       int64  `json:"mrp_paise"`
	Qty            int    `json:"qty"`
	Available      int    `json:"available"`
	MaxPerOrder    int    `json:"max_per_order"`
	LineTotalPaise int64  `json:"line_total_paise"`
}

// Cart is the response shape.
type Cart struct {
	StoreID       string `json:"store_id"`
	Items         []View `json:"items"`
	ItemCount     int    `json:"item_count"`
	SubtotalPaise int64  `json:"subtotal_paise"`
	MRPTotalPaise int64  `json:"mrp_total_paise"`
}

// Product is what the cart needs from catalog.
type Product struct {
	ID, Name, Unit, Emoji string
	PricePaise, MRPPaise  int64
	Active                bool
	MaxPerOrder           int // 0 means no product-specific limit
}

// Repo stores carts (Redis).
type Repo interface {
	Lines(ctx context.Context, userID, storeID string) ([]Line, error)
	Set(ctx context.Context, userID, storeID, productID string, qty int) error
	Clear(ctx context.Context, userID, storeID string) error
}

// Catalog looks up products.
type Catalog interface {
	Products(ctx context.Context, ids []string) (map[string]Product, error)
}

// Inventory reports availability.
type Inventory interface {
	Available(ctx context.Context, storeID string, ids []string) (map[string]int, error)
}

// Service implements the cart use cases.
type Service struct {
	Repo      Repo
	Catalog   Catalog
	Inventory Inventory
}

// Get returns the enriched cart. Lines for products that disappeared from
// the catalog are dropped from the view.
func (s *Service) Get(ctx context.Context, userID, storeID string) (Cart, error) {
	lines, err := s.Repo.Lines(ctx, userID, storeID)
	if err != nil {
		return Cart{}, err
	}
	cart := Cart{StoreID: storeID, Items: []View{}}
	if len(lines) == 0 {
		return cart, nil
	}
	ids := make([]string, len(lines))
	for i, l := range lines {
		ids[i] = l.ProductID
	}
	products, err := s.Catalog.Products(ctx, ids)
	if err != nil {
		return Cart{}, err
	}
	avail, err := s.Inventory.Available(ctx, storeID, ids)
	if err != nil {
		return Cart{}, err
	}
	for _, l := range lines {
		p, ok := products[l.ProductID]
		if !ok || !p.Active {
			continue
		}
		v := View{
			ProductID: p.ID, Name: p.Name, Unit: p.Unit, Emoji: p.Emoji, PricePaise: p.PricePaise, MRPPaise: p.MRPPaise,
			Qty: l.Qty, Available: avail[l.ProductID], MaxPerOrder: p.MaxPerOrder, LineTotalPaise: int64(l.Qty) * p.PricePaise,
		}
		cart.Items = append(cart.Items, v)
		cart.ItemCount += v.Qty
		cart.SubtotalPaise += v.LineTotalPaise
		cart.MRPTotalPaise += int64(v.Qty) * p.MRPPaise
	}
	slices.SortFunc(cart.Items, func(a, b View) int { return strings.Compare(a.Name, b.Name) })
	return cart, nil
}

// SetQty sets a line's quantity (0 removes it) after a soft stock check.
func (s *Service) SetQty(ctx context.Context, userID, storeID, productID string, qty int) (Cart, error) {
	if qty < 0 || qty > MaxQty {
		return Cart{}, ErrInvalidQty
	}
	if qty > 0 {
		lines, err := s.Repo.Lines(ctx, userID, storeID)
		if err != nil {
			return Cart{}, err
		}
		present := slices.ContainsFunc(lines, func(l Line) bool { return l.ProductID == productID })
		if !present && len(lines) >= MaxLines {
			// Products no longer sold are hidden from the cart, so they do not count.
			cart, err := s.Get(ctx, userID, storeID)
			if err != nil {
				return Cart{}, err
			}
			if len(cart.Items) >= MaxLines {
				return Cart{}, ErrTooManyLines
			}
		}
		products, err := s.Catalog.Products(ctx, []string{productID})
		if err != nil {
			return Cart{}, err
		}
		p, ok := products[productID]
		if !ok || !p.Active {
			return Cart{}, ErrUnknownProduct
		}
		if p.MaxPerOrder > 0 && qty > p.MaxPerOrder {
			return Cart{}, OverLimit{Name: p.Name, Limit: p.MaxPerOrder}
		}
		avail, err := s.Inventory.Available(ctx, storeID, []string{productID})
		if err != nil {
			return Cart{}, err
		}
		if avail[productID] < qty {
			return Cart{}, InsufficientStock{Available: max(avail[productID], 0)}
		}
	}
	if err := s.Repo.Set(ctx, userID, storeID, productID, qty); err != nil {
		return Cart{}, err
	}
	return s.Get(ctx, userID, storeID)
}
