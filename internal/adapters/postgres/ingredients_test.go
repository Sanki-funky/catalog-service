package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/migrations"
)

// newIngredientRepo returns a repository on a fresh, migrated test database.
func newIngredientRepo(t *testing.T) (*IngredientRepository, *pgxpool.Pool) {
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
	return NewIngredientRepository(pool), pool
}

func newIngredient(t *testing.T, tenantID uuid.UUID, name, unit string) domain.Ingredient {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	ingredient, err := domain.NewIngredient(id, tenantID, name, unit, time.Now().UTC().Truncate(time.Microsecond))
	if err != nil {
		t.Fatal(err)
	}
	return ingredient
}

func create(t *testing.T, repo *IngredientRepository, ingredient domain.Ingredient) {
	t.Helper()
	if err := repo.Create(context.Background(), ingredient); err != nil {
		t.Fatalf("create %q: %v", ingredient.Name, err)
	}
}

func TestCreateAndListRoundTrip(t *testing.T) {
	repo, _ := newIngredientRepo(t)
	tenantID := uuid.New()
	milk := newIngredient(t, tenantID, "Milk", "ml")
	create(t, repo, milk)

	got, err := repo.List(context.Background(), tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != milk {
		t.Errorf("got %+v\nwant [%+v]", got, milk)
	}
}

func TestListSortsByNameIgnoringCase(t *testing.T) {
	repo, _ := newIngredientRepo(t)
	tenantID := uuid.New()
	for _, name := range []string{"sugar", "Coffee beans", "milk", "Almond milk"} {
		create(t, repo, newIngredient(t, tenantID, name, "g"))
	}
	got, err := repo.List(context.Background(), tenantID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ingredient := range got {
		names = append(names, ingredient.Name)
	}
	want := []string{"Almond milk", "Coffee beans", "milk", "sugar"}
	if len(names) != len(want) {
		t.Fatalf("got %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("got %v, want %v", names, want)
		}
	}
}

func TestListReturnsAnEmptyListForANewTenant(t *testing.T) {
	repo, _ := newIngredientRepo(t)
	got, err := repo.List(context.Background(), uuid.New())
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v; want no ingredients and no error", got, err)
	}
}

func TestDuplicateNameIsRejectedIgnoringCase(t *testing.T) {
	repo, _ := newIngredientRepo(t)
	tenantID := uuid.New()
	create(t, repo, newIngredient(t, tenantID, "Oat milk", "ml"))

	err := repo.Create(context.Background(), newIngredient(t, tenantID, "OAT MILK", "ml"))
	if !errors.Is(err, domain.ErrIngredientNameTaken) {
		t.Errorf("err = %v, want ErrIngredientNameTaken", err)
	}
}

// The most important property of a multi-tenant service: one company never
// sees or blocks another company's data.
func TestTenantsAreIsolated(t *testing.T) {
	repo, _ := newIngredientRepo(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()

	create(t, repo, newIngredient(t, tenantA, "Milk", "ml"))
	create(t, repo, newIngredient(t, tenantA, "Coffee", "g"))
	// The same name is fine in another tenant.
	create(t, repo, newIngredient(t, tenantB, "Milk", "ml"))

	gotA, err := repo.List(ctx, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	gotB, err := repo.List(ctx, tenantB)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotA) != 2 || len(gotB) != 1 {
		t.Fatalf("tenant A has %d ingredients, B has %d; want 2 and 1", len(gotA), len(gotB))
	}
	for _, ingredient := range gotA {
		if ingredient.TenantID != tenantA {
			t.Errorf("tenant A's list contains %+v", ingredient)
		}
	}
	if gotB[0].TenantID != tenantB {
		t.Errorf("tenant B's list contains %+v", gotB[0])
	}
}

// The CHECK constraints are a second line of defence behind the domain rules.
func TestDatabaseRejectsAnUnknownUnit(t *testing.T) {
	repo, _ := newIngredientRepo(t)
	ingredient := newIngredient(t, uuid.New(), "Milk", "ml")
	ingredient.Unit = "litres"
	err := repo.Create(context.Background(), ingredient)
	if err == nil || errors.Is(err, domain.ErrIngredientNameTaken) {
		t.Errorf("err = %v, want a check constraint error", err)
	}
}
