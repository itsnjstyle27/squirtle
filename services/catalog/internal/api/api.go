// Package api exposes the catalog over REST (public reads) and gRPC
// (pricing lookups for order and cart).
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	catalogv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/catalog/v1"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/catalog/internal/domain"
)

// HTTP serves the public REST API.
type HTTP struct {
	Repo domain.Repo
	Log  *slog.Logger
}

// Routes registers the endpoints.
func (h *HTTP) Routes(r chi.Router) {
	r.Get("/v1/categories", h.categories)
	r.Get("/v1/products", h.products)
	r.Get("/v1/products/{id}", h.product)
	r.Get("/v1/products/{id}/similar", h.similar)
	r.Get("/v1/search/suggest", h.suggest)
}

func (h *HTTP) categories(w http.ResponseWriter, r *http.Request) {
	cats, err := h.Repo.Categories(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"categories": cats, "sections": domain.Sections(cats)})
}

func (h *HTTP) products(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	q := domain.Query{
		Search: qs.Get("q"), Category: qs.Get("category"), Subcategory: qs.Get("subcategory"),
		Bestseller: qs.Get("bestseller") == "true", Sort: domain.Sort(qs.Get("sort")),
	}
	if ids := qs.Get("ids"); ids != "" {
		q.IDs = strings.Split(ids, ",")
	}
	if l, err := strconv.Atoi(qs.Get("limit")); err == nil {
		q.Limit = l
	}
	list, err := h.Repo.Products(r.Context(), q.Normalize())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": list})
}

func (h *HTTP) product(w http.ResponseWriter, r *http.Request) {
	p, err := h.Repo.Product(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (h *HTTP) similar(w http.ResponseWriter, r *http.Request) {
	list, err := h.Repo.Similar(r.Context(), chi.URLParam(r, "id"), 12)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": list})
}

// suggest powers search-as-you-type. An empty term returns trending searches.
func (h *HTTP) suggest(w http.ResponseWriter, r *http.Request) {
	term := domain.NormalizeTerm(r.URL.Query().Get("q"))
	out := map[string]any{"suggestions": []domain.Suggestion{}, "trending": domain.Trending}
	if term != "" {
		list, err := h.Repo.Suggest(r.Context(), term, 6)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out["suggestions"] = list
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, domain.ErrNotFound) {
		problem.Write(w, r, problem.New(http.StatusNotFound, "product not found"))
		return
	}
	h.Log.ErrorContext(r.Context(), "request failed", slog.Any("error", err))
	problem.Write(w, r, problem.New(http.StatusInternalServerError, "unexpected error"))
}

// GRPC implements catalogv1.CatalogServiceServer.
type GRPC struct {
	catalogv1.UnimplementedCatalogServiceServer
	Repo domain.Repo
}

// GetProducts returns the requested products; unknown IDs are omitted.
func (g *GRPC) GetProducts(ctx context.Context, req *catalogv1.GetProductsRequest) (*catalogv1.GetProductsResponse, error) {
	q := domain.Query{IDs: req.GetProductIds()}.Normalize()
	if len(q.IDs) == 0 {
		return &catalogv1.GetProductsResponse{}, nil
	}
	list, err := g.Repo.Products(ctx, q)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	out := make([]*catalogv1.Product, 0, len(list))
	for _, p := range list {
		out = append(out, &catalogv1.Product{
			Id: p.ID, Name: p.Name, Unit: p.Unit, PricePaise: p.PricePaise, MrpPaise: p.MRPPaise,
			Emoji: p.Emoji, CategoryId: p.CategoryID, Active: p.Active, MaxPerOrder: int32(p.MaxPerOrder), //nolint:gosec // 1-20 by CHECK
		})
	}
	return &catalogv1.GetProductsResponse{Products: out}, nil
}
