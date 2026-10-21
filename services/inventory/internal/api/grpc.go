package api

import (
	"context"
	"errors"
	"log/slog"

	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/store"
)

// GRPC implements inventoryv1.InventoryServiceServer.
type GRPC struct {
	inventoryv1.UnimplementedInventoryServiceServer
	Store    *store.Store
	Log      *slog.Logger
	Reserves metric.Int64Counter
}

// FindStore implements serviceability for the order service.
func (g *GRPC) FindStore(ctx context.Context, req *inventoryv1.FindStoreRequest) (*inventoryv1.FindStoreResponse, error) {
	stores, err := g.Store.Stores(ctx)
	if err != nil {
		return nil, g.internal(ctx, err)
	}
	s := domain.Nearest(stores, req.GetLat(), req.GetLng())
	if !s.Serviceable {
		return &inventoryv1.FindStoreResponse{}, nil
	}
	return &inventoryv1.FindStoreResponse{
		Serviceable: true,
		Store: &inventoryv1.Store{
			Id: s.Store.ID, Name: s.Store.Name, Lat: s.Store.Lat, Lng: s.Store.Lng, RadiusM: int32(s.Store.RadiusM), //nolint:gosec // radius is a small positive int
		},
		DistanceM:  int32(s.DistanceM),  //nolint:gosec // bounded by the radius
		EtaMinutes: int32(s.ETAMinutes), //nolint:gosec // small
	}, nil
}

// GetAvailability returns available units per product.
func (g *GRPC) GetAvailability(ctx context.Context, req *inventoryv1.GetAvailabilityRequest) (*inventoryv1.GetAvailabilityResponse, error) {
	avail, err := g.Store.Availability(ctx, req.GetStoreId(), req.GetProductIds())
	if err != nil {
		return nil, g.internal(ctx, err)
	}
	out := &inventoryv1.GetAvailabilityResponse{}
	for _, id := range req.GetProductIds() {
		out.Items = append(out.Items, &inventoryv1.Availability{ProductId: id, Available: int32(max(avail[id], 0))}) //nolint:gosec // stock counts are small
	}
	return out, nil
}

// ReserveStock places a hold for the order (idempotent by order_id).
func (g *GRPC) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	if req.GetOrderId() == "" || req.GetStoreId() == "" {
		return nil, status.Error(codes.InvalidArgument, "order_id and store_id are required")
	}
	lines := make([]domain.Line, 0, len(req.GetItems()))
	for _, it := range req.GetItems() {
		lines = append(lines, domain.Line{ProductID: it.GetProductId(), Qty: int(it.GetQty())})
	}
	res, err := g.Store.Reserve(ctx, req.GetOrderId(), req.GetStoreId(), lines)
	if err != nil {
		if _, verr := domain.NormalizeLines(lines); verr != nil {
			return nil, status.Error(codes.InvalidArgument, verr.Error())
		}
		return nil, g.internal(ctx, err)
	}
	if !res.Reserved {
		g.count(ctx, "insufficient")
		out := &inventoryv1.ReserveStockResponse{Status: inventoryv1.ReserveStatus_RESERVE_STATUS_INSUFFICIENT}
		for _, s := range res.Shortages {
			out.Shortages = append(out.Shortages, &inventoryv1.Shortage{
				ProductId: s.ProductID, Requested: int32(s.Requested), Available: int32(s.Available), //nolint:gosec // small
			})
		}
		return out, nil
	}
	g.count(ctx, "reserved")
	return &inventoryv1.ReserveStockResponse{
		Status:        inventoryv1.ReserveStatus_RESERVE_STATUS_RESERVED,
		ReservationId: res.ReservationID,
		ExpiresAtUnix: res.ExpiresAt.Unix(),
	}, nil
}

// ConfirmHold removes the TTL once paid; FAILED_PRECONDITION if released.
func (g *GRPC) ConfirmHold(ctx context.Context, req *inventoryv1.ConfirmHoldRequest) (*inventoryv1.ConfirmHoldResponse, error) {
	if err := g.Store.ConfirmHold(ctx, req.GetOrderId()); err != nil {
		return nil, g.mapErr(ctx, err)
	}
	return &inventoryv1.ConfirmHoldResponse{}, nil
}

// CommitHold converts the hold when the order is packed.
func (g *GRPC) CommitHold(ctx context.Context, req *inventoryv1.CommitHoldRequest) (*inventoryv1.CommitHoldResponse, error) {
	picked := make(map[string]int, len(req.GetPicked()))
	for _, p := range req.GetPicked() {
		picked[p.GetProductId()] += int(p.GetQty())
	}
	if err := g.Store.CommitHold(ctx, req.GetOrderId(), picked); err != nil {
		return nil, g.mapErr(ctx, err)
	}
	return &inventoryv1.CommitHoldResponse{}, nil
}

// ReleaseHold releases an active hold; a no-op otherwise.
func (g *GRPC) ReleaseHold(ctx context.Context, req *inventoryv1.ReleaseHoldRequest) (*inventoryv1.ReleaseHoldResponse, error) {
	reason := req.GetReason()
	if reason == "" {
		reason = "released"
	}
	released, st, err := g.Store.ReleaseHold(ctx, req.GetOrderId(), reason)
	if err != nil {
		return nil, g.internal(ctx, err)
	}
	return &inventoryv1.ReleaseHoldResponse{Released: released, Status: st}, nil
}

func (g *GRPC) count(ctx context.Context, outcome string) {
	if g.Reserves != nil {
		g.Reserves.Add(ctx, 1, metric.WithAttributes(outcomeAttr(outcome)))
	}
}

func (g *GRPC) mapErr(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return status.Error(codes.NotFound, "hold not found")
	case errors.Is(err, domain.ErrHoldNotActive):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return g.internal(ctx, err)
	}
}

func (g *GRPC) internal(ctx context.Context, err error) error {
	g.Log.ErrorContext(ctx, "inventory rpc failed", slog.Any("error", err))
	return status.Error(codes.Internal, "internal error")
}
