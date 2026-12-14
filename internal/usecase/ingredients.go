// Package usecase holds catalog's operations. Each one reads the tenant from
// the context, applies the domain rules and calls the interfaces it defines
// here. The adapters implement those interfaces.
package usecase

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/internal/tenant"
)

// IngredientRepository stores ingredients. Every method works inside one
// tenant. The PostgreSQL adapter implements it.
type IngredientRepository interface {
	// Create saves a new ingredient. It returns domain.ErrIngredientNameTaken
	// when the tenant already has one with the same name, ignoring case.
	Create(ctx context.Context, ingredient domain.Ingredient) error
	// List returns the tenant's ingredients sorted by name, ignoring case.
	List(ctx context.Context, tenantID uuid.UUID) ([]domain.Ingredient, error)
}

// Ingredients is the create and list operations for ingredients.
type Ingredients struct {
	repo  IngredientRepository
	newID func() (uuid.UUID, error)
	now   func() time.Time
}

func NewIngredients(repo IngredientRepository) *Ingredients {
	// UUIDv7 starts with a timestamp, so new rows land at the end of the
	// primary key index instead of at random places in it.
	return &Ingredients{repo: repo, newID: uuid.NewV7, now: time.Now}
}

// CreateIngredient is the input for Create.
type CreateIngredient struct {
	Name string
	Unit string
}

// Create adds an ingredient to the current tenant.
func (s *Ingredients) Create(ctx context.Context, input CreateIngredient) (domain.Ingredient, error) {
	tenantID, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Ingredient{}, err
	}
	id, err := s.newID()
	if err != nil {
		return domain.Ingredient{}, fmt.Errorf("generate id: %w", err)
	}
	// Postgres stores microseconds, so drop the rest: the returned ingredient
	// then equals the stored one.
	createdAt := s.now().UTC().Truncate(time.Microsecond)

	ingredient, err := domain.NewIngredient(id, tenantID, input.Name, input.Unit, createdAt)
	if err != nil {
		return domain.Ingredient{}, err
	}
	if err := s.repo.Create(ctx, ingredient); err != nil {
		return domain.Ingredient{}, err
	}
	return ingredient, nil
}

// List returns the current tenant's ingredients sorted by name.
func (s *Ingredients) List(ctx context.Context) ([]domain.Ingredient, error) {
	tenantID, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.List(ctx, tenantID)
}
