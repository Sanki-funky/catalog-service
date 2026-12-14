package usecase

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/internal/tenant"
)

// ProductRepository stores products. Every method works inside one tenant.
// The PostgreSQL adapter implements it.
type ProductRepository interface {
	// Create saves a new product. It returns domain.ErrProductNameTaken when
	// the tenant already has one with the same name, ignoring case.
	Create(ctx context.Context, product domain.Product) error
	// List returns the tenant's products sorted by name, ignoring case.
	List(ctx context.Context, tenantID uuid.UUID) ([]domain.Product, error)
}

// Products is the create and list operations for products.
type Products struct {
	repo  ProductRepository
	newID func() (uuid.UUID, error)
	now   func() time.Time
}

func NewProducts(repo ProductRepository) *Products {
	return &Products{repo: repo, newID: uuid.NewV7, now: time.Now}
}

// CreateProduct is the input for Create.
type CreateProduct struct {
	Name       string
	PriceCents int
}

// Create adds a product to the current tenant.
func (s *Products) Create(ctx context.Context, input CreateProduct) (domain.Product, error) {
	tenantID, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Product{}, err
	}
	id, err := s.newID()
	if err != nil {
		return domain.Product{}, fmt.Errorf("generate id: %w", err)
	}
	// Postgres stores microseconds, so drop the rest: the returned product
	// then equals the stored one.
	createdAt := s.now().UTC().Truncate(time.Microsecond)

	product, err := domain.NewProduct(id, tenantID, input.Name, input.PriceCents, createdAt)
	if err != nil {
		return domain.Product{}, err
	}
	if err := s.repo.Create(ctx, product); err != nil {
		return domain.Product{}, err
	}
	return product, nil
}

// List returns the current tenant's products sorted by name.
func (s *Products) List(ctx context.Context) ([]domain.Product, error) {
	tenantID, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.List(ctx, tenantID)
}
