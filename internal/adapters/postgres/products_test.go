package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/migrations"
)

// newProductRepo returns a repository on a fresh, migrated test database.
func newProductRepo(t *testing.T) *ProductRepository {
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
	return NewProductRepository(pool)
}

func newProduct(t *testing.T, tenantID uuid.UUID, name string, priceCents int) domain.Product {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	product, err := domain.NewProduct(id, tenantID, name, priceCents, time.Now().UTC().Truncate(time.Microsecond))
	if err != nil {
		t.Fatal(err)
	}
	return product
}

func createProduct(t *testing.T, repo *ProductRepository, product domain.Product) {
	t.Helper()
	if err := repo.Create(context.Background(), product); err != nil {
		t.Fatalf("create %q: %v", product.Name, err)
	}
}

func TestProductCreateAndListRoundTrip(t *testing.T) {
	repo := newProductRepo(t)
	tenantID := uuid.New()
	cappuccino := newProduct(t, tenantID, "Cappuccino", 350)
	createProduct(t, repo, cappuccino)

	got, err := repo.List(context.Background(), tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != cappuccino {
		t.Errorf("got %+v\nwant [%+v]", got, cappuccino)
	}
}

func TestProductListSortsByNameIgnoringCase(t *testing.T) {
	repo := newProductRepo(t)
	tenantID := uuid.New()
	for _, name := range []string{"latte", "Espresso", "cappuccino", "Americano"} {
		createProduct(t, repo, newProduct(t, tenantID, name, 250))
	}
	got, err := repo.List(context.Background(), tenantID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, product := range got {
		names = append(names, product.Name)
	}
	want := []string{"Americano", "cappuccino", "Espresso", "latte"}
	if len(names) != len(want) {
		t.Fatalf("got %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("got %v, want %v", names, want)
		}
	}
}

func TestProductListReturnsAnEmptyListForANewTenant(t *testing.T) {
	repo := newProductRepo(t)
	got, err := repo.List(context.Background(), uuid.New())
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v; want no products and no error", got, err)
	}
}

func TestDuplicateProductNameIsRejectedIgnoringCase(t *testing.T) {
	repo := newProductRepo(t)
	tenantID := uuid.New()
	createProduct(t, repo, newProduct(t, tenantID, "Flat white", 380))

	err := repo.Create(context.Background(), newProduct(t, tenantID, "FLAT WHITE", 400))
	if !errors.Is(err, domain.ErrProductNameTaken) {
		t.Errorf("err = %v, want ErrProductNameTaken", err)
	}
}

func TestProductTenantsAreIsolated(t *testing.T) {
	repo := newProductRepo(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()

	createProduct(t, repo, newProduct(t, tenantA, "Cappuccino", 350))
	createProduct(t, repo, newProduct(t, tenantA, "Espresso", 180))
	// The same name is fine in another tenant.
	createProduct(t, repo, newProduct(t, tenantB, "Cappuccino", 320))

	gotA, err := repo.List(ctx, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	gotB, err := repo.List(ctx, tenantB)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotA) != 2 || len(gotB) != 1 {
		t.Fatalf("tenant A has %d products, B has %d; want 2 and 1", len(gotA), len(gotB))
	}
	for _, product := range gotA {
		if product.TenantID != tenantA {
			t.Errorf("tenant A's list contains %+v", product)
		}
	}
	if gotB[0].TenantID != tenantB {
		t.Errorf("tenant B's list contains %+v", gotB[0])
	}
}

// The CHECK constraint is a second line of defence behind the domain rules.
func TestDatabaseRejectsANegativePrice(t *testing.T) {
	repo := newProductRepo(t)
	product := newProduct(t, uuid.New(), "Cappuccino", 350)
	product.PriceCents = -1
	err := repo.Create(context.Background(), product)
	if err == nil || errors.Is(err, domain.ErrProductNameTaken) {
		t.Errorf("err = %v, want a check constraint error", err)
	}
}
