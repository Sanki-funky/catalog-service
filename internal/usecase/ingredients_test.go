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

// fakeRepo records calls instead of using a database. The PostgreSQL
// adapter has its own tests against a real database.
type fakeRepo struct {
	created     []domain.Ingredient
	listedFor   uuid.UUID
	ingredients []domain.Ingredient
	err         error
}

func (f *fakeRepo) Create(_ context.Context, ingredient domain.Ingredient) error {
	if f.err != nil {
		return f.err
	}
	f.created = append(f.created, ingredient)
	return nil
}

func (f *fakeRepo) List(_ context.Context, tenantID uuid.UUID) ([]domain.Ingredient, error) {
	f.listedFor = tenantID
	return f.ingredients, f.err
}

var (
	tenantA = uuid.MustParse("0193f3c2-1111-7000-8000-00000000000a")
	fixedID = uuid.MustParse("0193f3c2-2222-7000-8000-000000000001")
)

func newTestIngredients(repo *fakeRepo) *Ingredients {
	s := NewIngredients(repo)
	s.newID = func() (uuid.UUID, error) { return fixedID, nil }
	// Nanoseconds and a non-UTC zone, to check Create normalizes both.
	s.now = func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 123456789, time.FixedZone("CET", 3600)) }
	return s
}

func TestCreateSavesTheIngredientForTheContextTenant(t *testing.T) {
	repo := &fakeRepo{}
	ctx := tenant.WithID(context.Background(), tenantA)

	got, err := newTestIngredients(repo).Create(ctx, CreateIngredient{Name: " Milk ", Unit: "ml"})
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Ingredient{
		ID:        fixedID,
		TenantID:  tenantA,
		Name:      "Milk",
		Unit:      domain.Millilitres,
		CreatedAt: time.Date(2026, 12, 14, 9, 0, 0, 123456000, time.UTC),
	}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if len(repo.created) != 1 || repo.created[0] != want {
		t.Errorf("saved %+v, want exactly %+v", repo.created, want)
	}
}

func TestCreateUsesTimeOrderedIDs(t *testing.T) {
	repo := &fakeRepo{}
	ctx := tenant.WithID(context.Background(), tenantA)
	got, err := NewIngredients(repo).Create(ctx, CreateIngredient{Name: "Milk", Unit: "ml"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID.Version() != 7 {
		t.Errorf("id %s is UUID version %d, want 7", got.ID, got.ID.Version())
	}
}

func TestCreateNeedsATenant(t *testing.T) {
	repo := &fakeRepo{}
	_, err := newTestIngredients(repo).Create(context.Background(), CreateIngredient{Name: "Milk", Unit: "ml"})
	if !errors.Is(err, tenant.ErrMissing) {
		t.Errorf("err = %v, want tenant.ErrMissing", err)
	}
	if len(repo.created) != 0 {
		t.Error("saved an ingredient without a tenant")
	}
}

func TestCreateDoesNotSaveInvalidInput(t *testing.T) {
	repo := &fakeRepo{}
	ctx := tenant.WithID(context.Background(), tenantA)
	_, err := newTestIngredients(repo).Create(ctx, CreateIngredient{Name: "Milk", Unit: "litres"})
	var invalid *domain.ValidationError
	if !errors.As(err, &invalid) {
		t.Errorf("err = %v, want a ValidationError", err)
	}
	if len(repo.created) != 0 {
		t.Error("saved an invalid ingredient")
	}
}

func TestCreatePassesOnRepositoryErrors(t *testing.T) {
	repo := &fakeRepo{err: domain.ErrIngredientNameTaken}
	ctx := tenant.WithID(context.Background(), tenantA)
	_, err := newTestIngredients(repo).Create(ctx, CreateIngredient{Name: "Milk", Unit: "ml"})
	if !errors.Is(err, domain.ErrIngredientNameTaken) {
		t.Errorf("err = %v, want ErrIngredientNameTaken", err)
	}
}

func TestListAsksForTheContextTenant(t *testing.T) {
	repo := &fakeRepo{ingredients: []domain.Ingredient{{Name: "Milk"}}}
	ctx := tenant.WithID(context.Background(), tenantA)
	got, err := newTestIngredients(repo).List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if repo.listedFor != tenantA || len(got) != 1 {
		t.Errorf("listed for %s and got %v, want tenant %s and 1 ingredient", repo.listedFor, got, tenantA)
	}
}

func TestListNeedsATenant(t *testing.T) {
	if _, err := newTestIngredients(&fakeRepo{}).List(context.Background()); !errors.Is(err, tenant.ErrMissing) {
		t.Errorf("err = %v, want tenant.ErrMissing", err)
	}
}
