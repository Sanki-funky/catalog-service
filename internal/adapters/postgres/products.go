package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sanki-funky/catalog-service/internal/domain"
)

// ProductRepository implements usecase.ProductRepository. Every query
// filters by tenant_id.
type ProductRepository struct {
	pool *pgxpool.Pool
}

func NewProductRepository(pool *pgxpool.Pool) *ProductRepository {
	return &ProductRepository{pool: pool}
}

func (r *ProductRepository) Create(ctx context.Context, product domain.Product) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO products (id, tenant_id, name, price_cents, created_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		product.ID, product.TenantID, product.Name, product.PriceCents, product.CreatedAt)

	// As with ingredients, the unique index decides whether a name is taken.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == "products_tenant_name_key" {
		return domain.ErrProductNameTaken
	}
	if err != nil {
		return fmt.Errorf("insert product: %w", err)
	}
	return nil
}

func (r *ProductRepository) List(ctx context.Context, tenantID uuid.UUID) ([]domain.Product, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, tenant_id, name, price_cents, created_at
		 FROM products
		 WHERE tenant_id = $1
		 ORDER BY lower(name), id`,
		tenantID)
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	products, err := pgx.CollectRows(rows, scanProduct)
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	return products, nil
}

func scanProduct(row pgx.CollectableRow) (domain.Product, error) {
	var product domain.Product
	err := row.Scan(&product.ID, &product.TenantID, &product.Name, &product.PriceCents, &product.CreatedAt)
	product.CreatedAt = product.CreatedAt.UTC()
	return product, err
}
