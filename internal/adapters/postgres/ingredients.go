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

// uniqueViolation is Postgres' error code for a duplicate key.
const uniqueViolation = "23505"

// IngredientRepository implements usecase.IngredientRepository. Every query
// filters by tenant_id.
type IngredientRepository struct {
	pool *pgxpool.Pool
}

func NewIngredientRepository(pool *pgxpool.Pool) *IngredientRepository {
	return &IngredientRepository{pool: pool}
}

func (r *IngredientRepository) Create(ctx context.Context, ingredient domain.Ingredient) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO ingredients (id, tenant_id, name, unit, created_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		ingredient.ID, ingredient.TenantID, ingredient.Name, string(ingredient.Unit), ingredient.CreatedAt)

	// The unique index decides whether a name is taken. Checking with a SELECT
	// first would let two requests at the same time both pass the check.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == "ingredients_tenant_name_key" {
		return domain.ErrIngredientNameTaken
	}
	if err != nil {
		return fmt.Errorf("insert ingredient: %w", err)
	}
	return nil
}

func (r *IngredientRepository) List(ctx context.Context, tenantID uuid.UUID) ([]domain.Ingredient, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, tenant_id, name, unit, created_at
		 FROM ingredients
		 WHERE tenant_id = $1
		 ORDER BY lower(name), id`,
		tenantID)
	if err != nil {
		return nil, fmt.Errorf("list ingredients: %w", err)
	}
	ingredients, err := pgx.CollectRows(rows, scanIngredient)
	if err != nil {
		return nil, fmt.Errorf("list ingredients: %w", err)
	}
	return ingredients, nil
}

func scanIngredient(row pgx.CollectableRow) (domain.Ingredient, error) {
	var ingredient domain.Ingredient
	var unit string
	err := row.Scan(&ingredient.ID, &ingredient.TenantID, &ingredient.Name, &unit, &ingredient.CreatedAt)
	ingredient.Unit = domain.Unit(unit)
	ingredient.CreatedAt = ingredient.CreatedAt.UTC()
	return ingredient, err
}
