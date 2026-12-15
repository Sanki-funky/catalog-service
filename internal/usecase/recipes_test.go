package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/internal/tenant"
)

// fakeRecipeRepo records calls instead of using a database.
type fakeRecipeRepo struct {
	created    []domain.Recipe
	gotTenant  uuid.UUID
	gotProduct uuid.UUID
	gotVersion int
	recipe     domain.Recipe
	err        error
}

func (f *fakeRecipeRepo) Create(_ context.Context, recipe domain.Recipe) (domain.Recipe, error) {
	if f.err != nil {
		return domain.Recipe{}, f.err
	}
	f.created = append(f.created, recipe)
	recipe.Version = 1
	return recipe, nil
}

func (f *fakeRecipeRepo) Get(_ context.Context, tenantID, productID uuid.UUID, version int) (domain.Recipe, error) {
	f.gotTenant, f.gotProduct, f.gotVersion = tenantID, productID, version
	return f.recipe, f.err
}

var (
	productID = uuid.MustParse("0193f3c2-3333-7000-8000-000000000001")
	coffeeID  = uuid.MustParse("0193f3c2-2222-7000-8000-0000000000c1")
	milkID    = uuid.MustParse("0193f3c2-2222-7000-8000-0000000000c2")
)

func newTestRecipes(repo *fakeRecipeRepo) *Recipes {
	s := NewRecipes(repo)
	s.newID = func() (uuid.UUID, error) { return fixedID, nil }
	s.now = func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 123456789, time.FixedZone("CET", 3600)) }
	return s
}

func cappuccinoInput() CreateRecipe {
	return CreateRecipe{ProductID: productID, Lines: []RecipeLineInput{
		{IngredientID: coffeeID, Quantity: 18},
		{IngredientID: milkID, Quantity: 150},
	}}
}

func TestCreateRecipeSavesItForTheContextTenant(t *testing.T) {
	repo := &fakeRecipeRepo{}
	ctx := tenant.WithID(context.Background(), tenantA)

	got, err := newTestRecipes(repo).Create(ctx, cappuccinoInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.created) != 1 {
		t.Fatalf("saved %d recipes, want 1", len(repo.created))
	}
	saved := repo.created[0]
	if saved.ID != fixedID || saved.TenantID != tenantA || saved.ProductID != productID ||
		!saved.CreatedAt.Equal(time.Date(2026, 12, 14, 9, 0, 0, 123456000, time.UTC)) || len(saved.Lines) != 2 {
		t.Errorf("saved %+v", saved)
	}
	if got.Version != 1 {
		t.Errorf("returned version %d, want the repository's 1", got.Version)
	}
}

func TestCreateRecipeNeedsATenant(t *testing.T) {
	repo := &fakeRecipeRepo{}
	_, err := newTestRecipes(repo).Create(context.Background(), cappuccinoInput())
	if !errors.Is(err, tenant.ErrMissing) {
		t.Errorf("err = %v, want tenant.ErrMissing", err)
	}
	if len(repo.created) != 0 {
		t.Error("saved a recipe without a tenant")
	}
}

func TestCreateRecipeDoesNotSaveInvalidInput(t *testing.T) {
	repo := &fakeRecipeRepo{}
	ctx := tenant.WithID(context.Background(), tenantA)
	_, err := newTestRecipes(repo).Create(ctx, CreateRecipe{ProductID: productID})
	var invalid *domain.ValidationError
	if !errors.As(err, &invalid) {
		t.Errorf("err = %v, want a ValidationError", err)
	}
	if len(repo.created) != 0 {
		t.Error("saved an invalid recipe")
	}
}

func TestCreateRecipePassesOnRepositoryErrors(t *testing.T) {
	repo := &fakeRecipeRepo{err: domain.ErrProductNotFound}
	ctx := tenant.WithID(context.Background(), tenantA)
	if _, err := newTestRecipes(repo).Create(ctx, cappuccinoInput()); !errors.Is(err, domain.ErrProductNotFound) {
		t.Errorf("err = %v, want ErrProductNotFound", err)
	}
}

func TestGetRecipeAsksForTheContextTenant(t *testing.T) {
	repo := &fakeRecipeRepo{recipe: domain.Recipe{Version: 2}}
	ctx := tenant.WithID(context.Background(), tenantA)
	got, err := newTestRecipes(repo).Get(ctx, productID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if repo.gotTenant != tenantA || repo.gotProduct != productID || repo.gotVersion != 2 || got.Version != 2 {
		t.Errorf("asked for %s/%s v%d, got v%d", repo.gotTenant, repo.gotProduct, repo.gotVersion, got.Version)
	}
}

func TestGetRecipeRejectsANegativeVersion(t *testing.T) {
	ctx := tenant.WithID(context.Background(), tenantA)
	_, err := newTestRecipes(&fakeRecipeRepo{}).Get(ctx, productID, -1)
	var invalid *domain.ValidationError
	if !errors.As(err, &invalid) {
		t.Errorf("err = %v, want a ValidationError", err)
	}
}

func TestGetRecipeNeedsATenant(t *testing.T) {
	if _, err := newTestRecipes(&fakeRecipeRepo{}).Get(context.Background(), productID, 0); !errors.Is(err, tenant.ErrMissing) {
		t.Errorf("err = %v, want tenant.ErrMissing", err)
	}
}
