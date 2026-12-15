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

// RecipeRepository implements usecase.RecipeRepository. Every query
// filters by tenant_id.
type RecipeRepository struct {
	pool *pgxpool.Pool
}

func NewRecipeRepository(pool *pgxpool.Pool) *RecipeRepository {
	return &RecipeRepository{pool: pool}
}

// Create saves recipe as the product's next version and returns it with the
// version and the ingredients' names and units filled in. Everything happens
// in one transaction, so a failed save leaves no half-written recipe.
func (r *RecipeRepository) Create(ctx context.Context, recipe domain.Recipe) (domain.Recipe, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op after Commit

	// Lock the product row. Two requests saving a recipe for the same
	// product then take turns, so they can't both pick the same version.
	var locked uuid.UUID
	err = tx.QueryRow(ctx,
		`SELECT id FROM products WHERE tenant_id = $1 AND id = $2 FOR UPDATE`,
		recipe.TenantID, recipe.ProductID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Recipe{}, domain.ErrProductNotFound
	}
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("lock product: %w", err)
	}

	// The ingredients must belong to the same tenant. The foreign key only
	// checks that they exist at all.
	ids := make([]uuid.UUID, len(recipe.Lines))
	for i, line := range recipe.Lines {
		ids[i] = line.IngredientID
	}
	rows, err := tx.Query(ctx,
		`SELECT id, name, unit FROM ingredients WHERE tenant_id = $1 AND id = ANY($2)`,
		recipe.TenantID, ids)
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("look up ingredients: %w", err)
	}
	found := map[uuid.UUID]domain.RecipeLine{}
	var id uuid.UUID
	var name, unit string
	_, err = pgx.ForEachRow(rows, []any{&id, &name, &unit}, func() error {
		found[id] = domain.RecipeLine{IngredientName: name, Unit: domain.Unit(unit)}
		return nil
	})
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("look up ingredients: %w", err)
	}
	for i, line := range recipe.Lines {
		ingredient, ok := found[line.IngredientID]
		if !ok {
			return domain.Recipe{}, domain.UnknownIngredientError(i)
		}
		recipe.Lines[i].IngredientName = ingredient.IngredientName
		recipe.Lines[i].Unit = ingredient.Unit
	}

	err = tx.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM recipes WHERE tenant_id = $1 AND product_id = $2`,
		recipe.TenantID, recipe.ProductID).Scan(&recipe.Version)
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("next version: %w", err)
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO recipes (id, tenant_id, product_id, version, created_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		recipe.ID, recipe.TenantID, recipe.ProductID, recipe.Version, recipe.CreatedAt)
	// The lock should prevent this; the unique index is the safety net.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return domain.Recipe{}, domain.ErrRecipeChanged
	}
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("insert recipe: %w", err)
	}
	for _, line := range recipe.Lines {
		_, err = tx.Exec(ctx,
			`INSERT INTO recipe_lines (recipe_id, tenant_id, ingredient_id, quantity)
			 VALUES ($1, $2, $3, $4)`,
			recipe.ID, recipe.TenantID, line.IngredientID, line.Quantity)
		if err != nil {
			return domain.Recipe{}, fmt.Errorf("insert recipe line: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Recipe{}, fmt.Errorf("commit: %w", err)
	}
	return recipe, nil
}

// Get returns one version of the product's recipe, or the latest one when
// version is 0. Its lines are sorted by ingredient name.
func (r *RecipeRepository) Get(ctx context.Context, tenantID, productID uuid.UUID, version int) (domain.Recipe, error) {
	var recipe domain.Recipe
	err := r.pool.QueryRow(ctx,
		`SELECT id, tenant_id, product_id, version, created_at
		 FROM recipes
		 WHERE tenant_id = $1 AND product_id = $2 AND ($3 = 0 OR version = $3)
		 ORDER BY version DESC
		 LIMIT 1`,
		tenantID, productID, version).
		Scan(&recipe.ID, &recipe.TenantID, &recipe.ProductID, &recipe.Version, &recipe.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Recipe{}, r.notFound(ctx, tenantID, productID)
	}
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("get recipe: %w", err)
	}
	recipe.CreatedAt = recipe.CreatedAt.UTC()

	rows, err := r.pool.Query(ctx,
		`SELECT l.ingredient_id, l.quantity, i.name, i.unit
		 FROM recipe_lines l
		 JOIN ingredients i ON i.id = l.ingredient_id
		 WHERE l.tenant_id = $1 AND l.recipe_id = $2
		 ORDER BY lower(i.name), i.id`,
		tenantID, recipe.ID)
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("get recipe lines: %w", err)
	}
	recipe.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.RecipeLine, error) {
		var line domain.RecipeLine
		var unit string
		err := row.Scan(&line.IngredientID, &line.Quantity, &line.IngredientName, &unit)
		line.Unit = domain.Unit(unit)
		return line, err
	})
	if err != nil {
		return domain.Recipe{}, fmt.Errorf("get recipe lines: %w", err)
	}
	return recipe, nil
}

// notFound tells apart a product that doesn't exist from one without the
// requested recipe, so the client gets the right message.
func (r *RecipeRepository) notFound(ctx context.Context, tenantID, productID uuid.UUID) error {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM products WHERE tenant_id = $1 AND id = $2)`,
		tenantID, productID).Scan(&exists)
	switch {
	case err != nil:
		return fmt.Errorf("check product: %w", err)
	case !exists:
		return domain.ErrProductNotFound
	default:
		return domain.ErrRecipeNotFound
	}
}
