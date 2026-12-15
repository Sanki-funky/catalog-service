package usecase

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/internal/tenant"
)

// RecipeRepository stores recipe versions. Every method works inside one
// tenant. The PostgreSQL adapter implements it.
type RecipeRepository interface {
	// Create saves the recipe as the product's next version and returns it
	// with Version and the ingredients' names and units filled in. It
	// returns domain.ErrProductNotFound when the tenant has no such product,
	// and a *domain.ValidationError when a line's ingredient isn't the
	// tenant's.
	Create(ctx context.Context, recipe domain.Recipe) (domain.Recipe, error)
	// Get returns the given version of the product's recipe, or the latest
	// when version is 0. It returns domain.ErrProductNotFound or
	// domain.ErrRecipeNotFound when there is nothing to return.
	Get(ctx context.Context, tenantID, productID uuid.UUID, version int) (domain.Recipe, error)
}

// Recipes is the save and read operations for recipes.
type Recipes struct {
	repo  RecipeRepository
	newID func() (uuid.UUID, error)
	now   func() time.Time
}

func NewRecipes(repo RecipeRepository) *Recipes {
	return &Recipes{repo: repo, newID: uuid.NewV7, now: time.Now}
}

// RecipeLineInput is one line of a new recipe.
type RecipeLineInput struct {
	IngredientID uuid.UUID
	Quantity     int
}

// CreateRecipe is the input for Create.
type CreateRecipe struct {
	ProductID uuid.UUID
	Lines     []RecipeLineInput
}

// Create saves a new version of a product's recipe for the current tenant.
// Earlier versions stay as they are.
func (s *Recipes) Create(ctx context.Context, input CreateRecipe) (domain.Recipe, error) {
	tenantID, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Recipe{}, err
	}
	id, err := s.newID()
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("generate id: %w", err)
	}
	createdAt := s.now().UTC().Truncate(time.Microsecond)

	lines := make([]domain.RecipeLine, len(input.Lines))
	for i, line := range input.Lines {
		lines[i] = domain.RecipeLine{IngredientID: line.IngredientID, Quantity: line.Quantity}
	}
	recipe, err := domain.NewRecipe(id, tenantID, input.ProductID, lines, createdAt)
	if err != nil {
		return domain.Recipe{}, err
	}
	return s.repo.Create(ctx, recipe)
}

// Get returns a version of the product's recipe for the current tenant, or
// the latest one when version is 0.
func (s *Recipes) Get(ctx context.Context, productID uuid.UUID, version int) (domain.Recipe, error) {
	tenantID, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Recipe{}, err
	}
	if version < 0 {
		return domain.Recipe{}, &domain.ValidationError{Field: "version", Message: "must be 1 or more"}
	}
	return s.repo.Get(ctx, tenantID, productID, version)
}
