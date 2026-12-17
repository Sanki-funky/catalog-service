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

// fakeProductRepo records calls instead of using a database.
type fakeProductRepo struct {
	created   []domain.Product
	listedFor uuid.UUID
	products  []domain.Product
	err       error
}

func (f *fakeProductRepo) Create(_ context.Context, product domain.Product) error {
	if f.err != nil {
		return f.err
	}
	f.created = append(f.created, product)
	return nil
}

func (f *fakeProductRepo) List(_ context.Context, tenantID uuid.UUID) ([]domain.Product, error) {
	f.listedFor = tenantID
	return f.products, f.err
}

func newTestProducts(repo *fakeProductRepo) *Products {
	s := NewProducts(repo)
	s.newID = func() (uuid.UUID, error) { return fixedID, nil }
	s.now = func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 123456789, time.FixedZone("CET", 3600)) }
	return s
}

func TestCreateProductSavesItForTheContextTenant(t *testing.T) {
	repo := &fakeProductRepo{}
	ctx := tenant.WithID(context.Background(), tenantA)

	got, err := newTestProducts(repo).Create(ctx, CreateProduct{Name: " Cappuccino ", PriceCents: 350})
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Product{
		ID:         fixedID,
		TenantID:   tenantA,
		Name:       "Cappuccino",
		PriceCents: 350,
		CreatedAt:  time.Date(2026, 12, 14, 9, 0, 0, 123456000, time.UTC),
	}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if len(repo.created) != 1 || repo.created[0] != want {
		t.Errorf("saved %+v, want exactly %+v", repo.created, want)
	}
}

func TestCreateProductUsesTimeOrderedIDs(t *testing.T) {
	ctx := tenant.WithID(context.Background(), tenantA)
	got, err := NewProducts(&fakeProductRepo{}).Create(ctx, CreateProduct{Name: "Cappuccino", PriceCents: 350})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID.Version() != 7 {
		t.Errorf("id %s is UUID version %d, want 7", got.ID, got.ID.Version())
	}
}

func TestCreateProductNeedsATenant(t *testing.T) {
	repo := &fakeProductRepo{}
	_, err := newTestProducts(repo).Create(context.Background(), CreateProduct{Name: "Cappuccino", PriceCents: 350})
	if !errors.Is(err, tenant.ErrMissing) {
		t.Errorf("err = %v, want tenant.ErrMissing", err)
	}
	if len(repo.created) != 0 {
		t.Error("saved a product without a tenant")
	}
}

func TestCreateProductDoesNotSaveInvalidInput(t *testing.T) {
	repo := &fakeProductRepo{}
	ctx := tenant.WithID(context.Background(), tenantA)
	_, err := newTestProducts(repo).Create(ctx, CreateProduct{Name: "Cappuccino", PriceCents: -5})
	var invalid *domain.ValidationError
	if !errors.As(err, &invalid) {
		t.Errorf("err = %v, want a ValidationError", err)
	}
	if len(repo.created) != 0 {
		t.Error("saved an invalid product")
	}
}

func TestCreateProductPassesOnRepositoryErrors(t *testing.T) {
	repo := &fakeProductRepo{err: domain.ErrProductNameTaken}
	ctx := tenant.WithID(context.Background(), tenantA)
	_, err := newTestProducts(repo).Create(ctx, CreateProduct{Name: "Cappuccino", PriceCents: 350})
	if !errors.Is(err, domain.ErrProductNameTaken) {
		t.Errorf("err = %v, want ErrProductNameTaken", err)
	}
}

func TestListProductsAsksForTheContextTenant(t *testing.T) {
	repo := &fakeProductRepo{products: []domain.Product{{Name: "Cappuccino"}}}
	ctx := tenant.WithID(context.Background(), tenantA)
	got, err := newTestProducts(repo).List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if repo.listedFor != tenantA || len(got) != 1 {
		t.Errorf("listed for %s and got %v, want tenant %s and 1 product", repo.listedFor, got, tenantA)
	}
}

func TestListProductsNeedsATenant(t *testing.T) {
	if _, err := newTestProducts(&fakeProductRepo{}).List(context.Background()); !errors.Is(err, tenant.ErrMissing) {
		t.Errorf("err = %v, want tenant.ErrMissing", err)
	}
}
