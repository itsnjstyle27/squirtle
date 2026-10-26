package api

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	identityv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/identity/v1"
	"github.com/itsnjstyle27/squirtle/services/identity/internal/domain"
)

// GRPC implements identityv1.IdentityServiceServer.
type GRPC struct {
	identityv1.UnimplementedIdentityServiceServer
	Repo domain.Repo
}

// GetAddress returns a user's address, or NOT_FOUND.
func (g *GRPC) GetAddress(ctx context.Context, req *identityv1.GetAddressRequest) (*identityv1.GetAddressResponse, error) {
	if req.GetUserId() == "" || req.GetAddressId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id and address_id are required")
	}
	a, err := g.Repo.GetAddress(ctx, req.GetUserId(), req.GetAddressId())
	if errors.Is(err, domain.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "address not found")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	u, err := g.Repo.GetUser(ctx, req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &identityv1.GetAddressResponse{
		Address: &identityv1.Address{
			Id: a.ID, Label: a.Label, Line: a.Line, Lat: a.Lat, Lng: a.Lng,
			House: a.House, Floor: a.Floor, Landmark: a.Landmark, ReceiverName: a.ReceiverName, ReceiverPhone: a.ReceiverPhone,
		},
		UserName: u.Name,
	}, nil
}
