package grpcapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/Sanki-funky/catalog-service/api/proto/catalog/v1"
	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/internal/usecase"
)

// recipeServer implements catalogv1.RecipeServiceServer with the same use
// case as GET /products/{id}/recipe.
type recipeServer struct {
	catalogv1.UnimplementedRecipeServiceServer
	recipes *usecase.Recipes
	logger  *slog.Logger
}

func (s *recipeServer) GetRecipe(ctx context.Context, req *catalogv1.GetRecipeRequest) (*catalogv1.GetRecipeResponse, error) {
	productID, err := uuid.Parse(req.GetProductId())
	if err != nil || len(req.GetProductId()) != 36 {
		return nil, status.Error(codes.InvalidArgument, "product_id must be a UUID")
	}
	recipe, err := s.recipes.Get(ctx, productID, int(req.GetVersion()))
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &catalogv1.GetRecipeResponse{Recipe: toRecipeMessage(recipe)}, nil
}

func toRecipeMessage(recipe domain.Recipe) *catalogv1.Recipe {
	message := &catalogv1.Recipe{
		Id:        recipe.ID.String(),
		ProductId: recipe.ProductID.String(),
		Version:   int32(recipe.Version),
		Lines:     make([]*catalogv1.RecipeLine, 0, len(recipe.Lines)),
		CreatedAt: timestamppb.New(recipe.CreatedAt),
	}
	for _, line := range recipe.Lines {
		message.Lines = append(message.Lines, &catalogv1.RecipeLine{
			IngredientId:   line.IngredientID.String(),
			IngredientName: line.IngredientName,
			Unit:           string(line.Unit),
			Quantity:       int64(line.Quantity),
		})
	}
	return message
}

// toStatus turns a use case error into a gRPC status, the way the REST
// handlers turn it into an HTTP status. Anything unexpected is logged, and
// the caller only gets a generic message, so no internals leak.
func (s *recipeServer) toStatus(ctx context.Context, err error) error {
	var invalid *domain.ValidationError
	switch {
	case errors.As(err, &invalid):
		return status.Error(codes.InvalidArgument, invalid.Error())
	case errors.Is(err, domain.ErrProductNotFound), errors.Is(err, domain.ErrRecipeNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errContextDone(err):
		return status.FromContextError(err).Err()
	default:
		s.logger.ErrorContext(ctx, "gRPC call failed", slog.String("method", "GetRecipe"), slog.Any("error", err))
		// UNAVAILABLE, not INTERNAL: almost always the database is down,
		// and the caller should try again later.
		return status.Error(codes.Unavailable, "catalog can't answer right now; try again later")
	}
}
