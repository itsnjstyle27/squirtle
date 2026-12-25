//go:build integration

package api

import (
	"context"
	"encoding/json"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"google.golang.org/grpc"

	catalogv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/catalog/v1"
	identityv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/identity/v1"
	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/idempotency"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/testkit"
	"github.com/itsnjstyle27/squirtle/services/order/internal/saga"
	"github.com/itsnjstyle27/squirtle/services/order/internal/store"
	"github.com/itsnjstyle27/squirtle/services/order/migrations"
)

var pg *testkit.Postgres

func TestMain(m *testing.M) {
	var err error
	if pg, err = testkit.StartPostgres(context.Background()); err != nil {
		log.Fatal(err)
	}
	code := m.Run()
	pg.Terminate()
	os.Exit(code)
}

type fakeIdentity struct {
	identityv1.IdentityServiceClient
}

func (fakeIdentity) GetAddress(context.Context, *identityv1.GetAddressRequest, ...grpc.CallOption) (*identityv1.GetAddressResponse, error) {
	return &identityv1.GetAddressResponse{UserName: "Asha", Address: &identityv1.Address{Label: "Home", Line: "HSR Layout"}}, nil
}

type fakeCatalog struct {
	catalogv1.CatalogServiceClient
}

// GetProducts sells every product for 300 rupees, enough for any first-order offer.
func (fakeCatalog) GetProducts(_ context.Context, in *catalogv1.GetProductsRequest, _ ...grpc.CallOption) (*catalogv1.GetProductsResponse, error) {
	out := &catalogv1.GetProductsResponse{}
	for _, id := range in.GetProductIds() {
		out.Products = append(out.Products, &catalogv1.Product{Id: id, Name: id, PricePaise: 30000, MrpPaise: 30000, Active: true})
	}
	return out, nil
}

type fakeInventory struct {
	inventoryv1.InventoryServiceClient
}

func (fakeInventory) FindStore(context.Context, *inventoryv1.FindStoreRequest, ...grpc.CallOption) (*inventoryv1.FindStoreResponse, error) {
	return &inventoryv1.FindStoreResponse{Serviceable: true, EtaMinutes: 10, Store: &inventoryv1.Store{Id: "blr-hsr", Name: "HSR"}}, nil
}

func newAPI(t *testing.T) *HTTP {
	t.Helper()
	pool, dsn := pg.NewDatabase(t)
	if _, err := migrate.Up(dsn, migrations.FS, "."); err != nil {
		t.Fatal(err)
	}
	st, quiet := &store.Store{DB: pool}, slog.New(slog.DiscardHandler)
	sg := &saga.Saga{Store: st, Log: quiet}
	if err := sg.Init(); err != nil {
		t.Fatal(err)
	}
	return &HTTP{
		Store: st, Saga: sg, Identity: fakeIdentity{}, Catalog: fakeCatalog{}, Inventory: fakeInventory{},
		Idem: idempotency.NewMemoryStore(), Breaker: func() string { return "closed" }, Log: quiet,
	}
}

func (h *HTTP) do(method, path, user, key, body string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	h.Routes(r)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(httpx.HeaderUserID, user)
	req.Header.Set(httpx.HeaderUserRole, httpx.RoleStaff)
	req.Header.Set(idempotency.Header, key)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func orderBody(t *testing.T, extra map[string]any) string {
	t.Helper()
	body := map[string]any{"store_id": "blr-hsr", "address_id": "a1", "items": []map[string]any{{"product_id": "milk", "qty": 1}}}
	for k, v := range extra {
		body[k] = v
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func placedID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var o struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil || o.ID == "" {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	return o.ID
}

func TestMalformedOrderIDIsNotFound(t *testing.T) {
	h, user := newAPI(t), uuid.NewString()
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/v1/orders/nope", ""},
		{http.MethodPost, "/v1/orders/nope/cancel", ""},
		{http.MethodPost, "/v1/orders/nope/rating", `{"stars":5}`},
		{http.MethodPost, "/v1/orders/nope/issues", `{"kind":"missing","items":[{"product_id":"milk","qty":1}]}`},
		{http.MethodGet, "/v1/ops/orders/nope", ""},
	} {
		if rec := h.do(c.method, c.path, user, "", c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", c.method, c.path, rec.Code)
		}
	}
}

func TestDeliveryNoteLimitCountsCharacters(t *testing.T) {
	h, user := newAPI(t), uuid.NewString()
	if rec := h.do(http.MethodPost, "/v1/orders", user, "k1", orderBody(t, map[string]any{"delivery_note": strings.Repeat("घ", 140)})); rec.Code != http.StatusCreated {
		t.Errorf("140 Hindi letters: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do(http.MethodPost, "/v1/orders", user, "k2", orderBody(t, map[string]any{"delivery_note": strings.Repeat("घ", 141)})); rec.Code != http.StatusBadRequest {
		t.Errorf("141 letters: %d, want 400", rec.Code)
	}
}

func TestFirstOrderCouponWorksOnce(t *testing.T) {
	h := newAPI(t)
	body := orderBody(t, map[string]any{"coupon_code": "WELCOME100"})
	for range 10 {
		user := uuid.NewString()
		var wg sync.WaitGroup
		codes := make([]int, 4)
		for i := range codes {
			wg.Go(func() {
				codes[i] = h.do(http.MethodPost, "/v1/orders", user, uuid.NewString(), body).Code
			})
		}
		wg.Wait()
		placed := 0
		for _, c := range codes {
			switch c {
			case http.StatusCreated:
				placed++
			case http.StatusUnprocessableEntity:
			default:
				t.Fatalf("unexpected status in %v", codes)
			}
		}
		if placed != 1 {
			t.Fatalf("%d orders used the first-order coupon, want 1", placed)
		}
	}
}

// The service stored the order and died before the response was saved: the
// retry must return that order, although it no longer looks like a first one.
func TestRetryAfterLostResponseReturnsTheOrder(t *testing.T) {
	h, user := newAPI(t), uuid.NewString()
	body := orderBody(t, map[string]any{"coupon_code": "WELCOME100"})
	first := placedID(t, h.do(http.MethodPost, "/v1/orders", user, "k1", body))
	h.Idem = idempotency.NewMemoryStore()
	if again := placedID(t, h.do(http.MethodPost, "/v1/orders", user, "k1", body)); again != first {
		t.Fatalf("retry made order %s, want %s", again, first)
	}
}

func TestListGivesEachOrderItsOwnItems(t *testing.T) {
	h, user := newAPI(t), uuid.NewString()
	for key, products := range map[string][]string{"k1": {"milk"}, "k2": {"bread", "eggs"}} {
		var items []map[string]any
		for _, p := range products {
			items = append(items, map[string]any{"product_id": p, "qty": 1})
		}
		placedID(t, h.do(http.MethodPost, "/v1/orders", user, key, orderBody(t, map[string]any{"items": items})))
	}
	var out struct {
		Orders []struct {
			Items []struct {
				ProductID string `json:"product_id"`
			} `json:"items"`
		} `json:"orders"`
	}
	if err := json.Unmarshal(h.do(http.MethodGet, "/v1/orders", user, "", "").Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, o := range out.Orders {
		for _, it := range o.Items {
			got[it.ProductID] = len(o.Items)
		}
	}
	if len(out.Orders) != 2 || len(got) != 3 || got["milk"] != 1 || got["bread"] != 2 || got["eggs"] != 2 {
		t.Fatalf("orders %+v", out.Orders)
	}
}
