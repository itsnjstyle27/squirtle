package domain

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type memRepo map[string]int

func (m memRepo) Lines(context.Context, string, string) ([]Line, error) {
	var out []Line
	for id, q := range m {
		out = append(out, Line{ProductID: id, Qty: q})
	}
	return out, nil
}

func (m memRepo) Set(_ context.Context, _, _, id string, qty int) error {
	if qty == 0 {
		delete(m, id)
	} else {
		m[id] = qty
	}
	return nil
}
func (m memRepo) Clear(context.Context, string, string) error { clear(m); return nil }

type fakeCatalog map[string]Product

func (f fakeCatalog) Products(_ context.Context, ids []string) (map[string]Product, error) {
	out := map[string]Product{}
	for _, id := range ids {
		if p, ok := f[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

type fakeInventory map[string]int

func (f fakeInventory) Available(_ context.Context, _ string, ids []string) (map[string]int, error) {
	out := map[string]int{}
	for _, id := range ids {
		out[id] = f[id]
	}
	return out, nil
}

func newSvc() *Service {
	return &Service{
		Repo: memRepo{},
		Catalog: fakeCatalog{
			"milk":  {ID: "milk", Name: "Milk", PricePaise: 2700, MRPPaise: 2700, Active: true},
			"bread": {ID: "bread", Name: "Bread", PricePaise: 4500, MRPPaise: 5000, Active: true, MaxPerOrder: 4},
			"gone":  {ID: "gone", Name: "Old", PricePaise: 100, MRPPaise: 100, Active: false},
		},
		Inventory: fakeInventory{"milk": 3, "bread": 10, "gone": 5},
	}
}

func TestSetQtyAndTotals(t *testing.T) {
	s := newSvc()
	ctx := context.Background()
	if _, err := s.SetQty(ctx, "u", "st", "milk", 2); err != nil {
		t.Fatal(err)
	}
	cart, err := s.SetQty(ctx, "u", "st", "bread", 1)
	if err != nil {
		t.Fatal(err)
	}
	if cart.ItemCount != 3 || cart.SubtotalPaise != 2*2700+4500 || cart.MRPTotalPaise != 2*2700+5000 {
		t.Fatalf("totals: %+v", cart)
	}
	cart, _ = s.SetQty(ctx, "u", "st", "milk", 0)
	if cart.ItemCount != 1 {
		t.Fatalf("qty 0 must remove the line: %+v", cart)
	}
}

func TestSoftStockCheck(t *testing.T) {
	s := newSvc()
	_, err := s.SetQty(context.Background(), "u", "st", "milk", 4)
	var short InsufficientStock
	if !errors.As(err, &short) || short.Available != 3 {
		t.Fatalf("got %v", err)
	}
}

func TestRejectsBadInput(t *testing.T) {
	s := newSvc()
	ctx := context.Background()
	if _, err := s.SetQty(ctx, "u", "st", "milk", 21); !errors.Is(err, ErrInvalidQty) {
		t.Fatalf("qty 21: %v", err)
	}
	if _, err := s.SetQty(ctx, "u", "st", "gone", 1); !errors.Is(err, ErrUnknownProduct) {
		t.Fatalf("inactive product: %v", err)
	}
	if _, err := s.SetQty(ctx, "u", "st", "nope", 1); !errors.Is(err, ErrUnknownProduct) {
		t.Fatalf("unknown product: %v", err)
	}
}

func TestPerProductLimit(t *testing.T) {
	s := newSvc()
	if _, err := s.SetQty(context.Background(), "u", "s", "bread", 4); err != nil {
		t.Fatal(err)
	}
	var over OverLimit
	if _, err := s.SetQty(context.Background(), "u", "s", "bread", 5); !errors.As(err, &over) || over.Limit != 4 {
		t.Fatalf("want OverLimit(4), got %v", err)
	}
}

func TestLineLimitIgnoresProductsNoLongerSold(t *testing.T) {
	ctx := context.Background()
	for _, sold := range []bool{true, false} {
		s := newSvc()
		for i := range MaxLines {
			id := fmt.Sprintf("old-%d", i)
			s.Repo.(memRepo)[id] = 1
			s.Catalog.(fakeCatalog)[id] = Product{ID: id, Name: id, Active: sold}
		}
		_, err := s.SetQty(ctx, "u", "st", "milk", 1)
		if sold && !errors.Is(err, ErrTooManyLines) {
			t.Fatalf("31st product: %v, want ErrTooManyLines", err)
		}
		if !sold && err != nil {
			t.Fatalf("a cart of hidden lines refused a new product: %v", err)
		}
	}
}
