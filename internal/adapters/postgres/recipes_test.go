package postgres

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/migrations"
)

// recipeFixture is a migrated database with a cappuccino, coffee and milk
// for one tenant.
type recipeFixture struct {
	recipes        *RecipeRepository
	tenantID       uuid.UUID
	product        domain.Product
	coffee, milk   domain.Ingredient
	ingredientRepo *IngredientRepository
}

func newRecipeFixture(t *testing.T) recipeFixture {
	t.Helper()
	databaseURL := newTestDatabase(t)
	ctx := context.Background()
	if err := Migrate(ctx, databaseURL, migrations.FS, discardLogger()); err != nil {
		t.Fatal(err)
	}
	pool, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	f := recipeFixture{
		recipes:        NewRecipeRepository(pool),
		tenantID:       uuid.New(),
		ingredientRepo: NewIngredientRepository(pool),
	}
	f.product = newProduct(t, f.tenantID, "Cappuccino", 350)
	if err := NewProductRepository(pool).Create(ctx, f.product); err != nil {
		t.Fatal(err)
	}
	f.coffee = newIngredient(t, f.tenantID, "Coffee", "g")
	f.milk = newIngredient(t, f.tenantID, "Milk", "ml")
	create(t, f.ingredientRepo, f.coffee)
	create(t, f.ingredientRepo, f.milk)
	return f
}

func (f recipeFixture) newRecipe(t *testing.T, coffeeGrams int) domain.Recipe {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	recipe, err := domain.NewRecipe(id, f.tenantID, f.product.ID, []domain.RecipeLine{
		{IngredientID: f.milk.ID, Quantity: 150},
		{IngredientID: f.coffee.ID, Quantity: coffeeGrams},
	}, time.Now().UTC().Truncate(time.Microsecond))
	if err != nil {
		t.Fatal(err)
	}
	return recipe
}

func TestRecipeCreateAndGetRoundTrip(t *testing.T) {
	f := newRecipeFixture(t)
	ctx := context.Background()
	created, err := f.recipes.Create(ctx, f.newRecipe(t, 18))
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 1 || created.Lines[0].IngredientName != "Milk" || created.Lines[0].Unit != domain.Millilitres {
		t.Errorf("created %+v, want version 1 with names and units filled in", created)
	}

	got, err := f.recipes.Get(ctx, f.tenantID, f.product.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.Version != 1 || !got.CreatedAt.Equal(created.CreatedAt) || len(got.Lines) != 2 {
		t.Fatalf("got %+v\nwant %+v", got, created)
	}
	// Sorted by ingredient name.
	want := []domain.RecipeLine{
		{IngredientID: f.coffee.ID, Quantity: 18, IngredientName: "Coffee", Unit: domain.Grams},
		{IngredientID: f.milk.ID, Quantity: 150, IngredientName: "Milk", Unit: domain.Millilitres},
	}
	if got.Lines[0] != want[0] || got.Lines[1] != want[1] {
		t.Errorf("lines = %+v\nwant %+v", got.Lines, want)
	}
}

func TestRecipeVersionsAreKept(t *testing.T) {
	f := newRecipeFixture(t)
	ctx := context.Background()
	for _, grams := range []int{18, 20} {
		if _, err := f.recipes.Create(ctx, f.newRecipe(t, grams)); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := f.recipes.Get(ctx, f.tenantID, f.product.ID, 0)
	if err != nil || latest.Version != 2 || latest.Lines[0].Quantity != 20 {
		t.Errorf("latest = %+v, %v; want version 2 with 20 g coffee", latest, err)
	}
	first, err := f.recipes.Get(ctx, f.tenantID, f.product.ID, 1)
	if err != nil || first.Version != 1 || first.Lines[0].Quantity != 18 {
		t.Errorf("version 1 = %+v, %v; want 18 g coffee", first, err)
	}
}

func TestRecipeNotFoundErrors(t *testing.T) {
	f := newRecipeFixture(t)
	ctx := context.Background()
	if _, err := f.recipes.Get(ctx, f.tenantID, f.product.ID, 0); !errors.Is(err, domain.ErrRecipeNotFound) {
		t.Errorf("no recipe yet: err = %v, want ErrRecipeNotFound", err)
	}
	if _, err := f.recipes.Get(ctx, f.tenantID, uuid.New(), 0); !errors.Is(err, domain.ErrProductNotFound) {
		t.Errorf("unknown product: err = %v, want ErrProductNotFound", err)
	}
	if _, err := f.recipes.Create(ctx, f.newRecipe(t, 18)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.recipes.Get(ctx, f.tenantID, f.product.ID, 7); !errors.Is(err, domain.ErrRecipeNotFound) {
		t.Errorf("missing version: err = %v, want ErrRecipeNotFound", err)
	}
}

// Another tenant can't see the recipe, or build one from this tenant's
// product or ingredients.
func TestRecipeTenantsAreIsolated(t *testing.T) {
	f := newRecipeFixture(t)
	ctx := context.Background()
	if _, err := f.recipes.Create(ctx, f.newRecipe(t, 18)); err != nil {
		t.Fatal(err)
	}
	other := uuid.New()
	if _, err := f.recipes.Get(ctx, other, f.product.ID, 0); !errors.Is(err, domain.ErrProductNotFound) {
		t.Errorf("other tenant reading: err = %v, want ErrProductNotFound", err)
	}

	foreign := f.newRecipe(t, 18)
	foreign.TenantID = other
	if _, err := f.recipes.Create(ctx, foreign); !errors.Is(err, domain.ErrProductNotFound) {
		t.Errorf("other tenant saving: err = %v, want ErrProductNotFound", err)
	}

	// A product of the other tenant with this tenant's ingredients.
	otherProduct := newProduct(t, other, "Latte", 380)
	if err := NewProductRepository(f.recipes.pool).Create(ctx, otherProduct); err != nil {
		t.Fatal(err)
	}
	foreign.ProductID = otherProduct.ID
	_, err := f.recipes.Create(ctx, foreign)
	var invalid *domain.ValidationError
	if !errors.As(err, &invalid) {
		t.Errorf("other tenant's ingredients: err = %v, want a ValidationError", err)
	}
}

// Saves for the same product at the same moment take turns on the product
// row lock: every one succeeds, and each gets its own version.
func TestConcurrentRecipeSavesGetDistinctVersions(t *testing.T) {
	f := newRecipeFixture(t)
	ctx := context.Background()
	const saves = 5

	recipes := make([]domain.Recipe, saves)
	for i := range recipes {
		recipes[i] = f.newRecipe(t, 10+i)
	}
	versions := make([]int, saves)
	errs := make([]error, saves)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range saves {
		wg.Go(func() {
			<-start // release all goroutines together
			saved, err := f.recipes.Create(ctx, recipes[i])
			versions[i], errs[i] = saved.Version, err
		})
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	slices.Sort(versions)
	if want := []int{1, 2, 3, 4, 5}; !slices.Equal(versions, want) {
		t.Errorf("versions = %v, want %v", versions, want)
	}
	latest, err := f.recipes.Get(ctx, f.tenantID, f.product.ID, 0)
	if err != nil || latest.Version != saves {
		t.Errorf("latest = version %d, %v; want version %d", latest.Version, err, saves)
	}
}

// The CHECK constraint is a second line of defence behind the domain rules.
// The failed save also leaves nothing behind: the recipe row was inserted
// before the bad line, and the transaction rolls it back.
func TestDatabaseRejectsAZeroQuantity(t *testing.T) {
	f := newRecipeFixture(t)
	ctx := context.Background()
	recipe := f.newRecipe(t, 18)
	recipe.Lines[1].Quantity = 0

	_, err := f.recipes.Create(ctx, recipe)
	var invalid *domain.ValidationError
	if err == nil || errors.As(err, &invalid) || errors.Is(err, domain.ErrRecipeChanged) {
		t.Fatalf("err = %v, want a check constraint error", err)
	}
	if _, err := f.recipes.Get(ctx, f.tenantID, f.product.ID, 0); !errors.Is(err, domain.ErrRecipeNotFound) {
		t.Errorf("after the failed save: err = %v, want ErrRecipeNotFound (nothing saved)", err)
	}
}
