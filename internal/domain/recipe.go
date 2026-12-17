package domain

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	// MaxRecipeLines is the most ingredients one recipe can use.
	MaxRecipeLines = 50
	// MaxQuantity is the largest amount of one ingredient in a recipe, in
	// the ingredient's unit (100 kg, 100 l or 100000 pieces).
	MaxQuantity = 100_000
)

var (
	// ErrProductNotFound means the tenant has no product with that id.
	ErrProductNotFound = errors.New("product not found")
	// ErrRecipeNotFound means the product has no recipe yet, or not the
	// requested version.
	ErrRecipeNotFound = errors.New("recipe not found")
	// ErrRecipeChanged means another request saved a new version of the
	// same recipe at the same moment.
	ErrRecipeChanged = errors.New("the recipe was changed at the same time; try again")
)

// Recipe is one version of what a product is made of, such as "a cappuccino
// uses 18 g coffee and 150 ml milk". Versions never change once saved:
// editing a recipe saves version N+1, so a sale can always be processed with
// the recipe that applied when it happened.
type Recipe struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	ProductID uuid.UUID
	// Version starts at 1. The repository assigns it when the recipe is saved.
	Version   int
	Lines     []RecipeLine
	CreatedAt time.Time
}

// RecipeLine is how much of one ingredient a recipe uses.
type RecipeLine struct {
	IngredientID uuid.UUID
	// Quantity is a whole number in the ingredient's unit, so stock
	// arithmetic stays exact.
	Quantity int

	// IngredientName and Unit describe the ingredient. The repository fills
	// them in when it saves or reads a recipe; they are not stored with it.
	IngredientName string
	Unit           Unit
}

// NewRecipe checks the lines and builds a recipe without a version. Each
// ingredient may appear only once, every quantity must be positive, and a
// recipe needs at least one line. Whether the product and ingredients exist
// is checked by the repository, which can see them.
func NewRecipe(id, tenantID, productID uuid.UUID, lines []RecipeLine, createdAt time.Time) (Recipe, error) {
	switch {
	case len(lines) == 0:
		return Recipe{}, &ValidationError{Field: "lines", Message: "must contain at least one ingredient"}
	case len(lines) > MaxRecipeLines:
		return Recipe{}, &ValidationError{Field: "lines", Message: fmt.Sprintf("must contain at most %d ingredients", MaxRecipeLines)}
	}
	seen := make(map[uuid.UUID]bool, len(lines))
	cleaned := make([]RecipeLine, 0, len(lines))
	for i, line := range lines {
		switch {
		case line.IngredientID == uuid.Nil:
			return Recipe{}, &ValidationError{Field: fmt.Sprintf("lines[%d].ingredientId", i), Message: "is required"}
		case seen[line.IngredientID]:
			return Recipe{}, &ValidationError{Field: fmt.Sprintf("lines[%d].ingredientId", i), Message: "appears more than once"}
		case line.Quantity <= 0:
			return Recipe{}, &ValidationError{Field: fmt.Sprintf("lines[%d].quantity", i), Message: "must be greater than 0"}
		case line.Quantity > MaxQuantity:
			return Recipe{}, &ValidationError{Field: fmt.Sprintf("lines[%d].quantity", i), Message: fmt.Sprintf("must be at most %d", MaxQuantity)}
		}
		seen[line.IngredientID] = true
		// Only the id and quantity come from the caller.
		cleaned = append(cleaned, RecipeLine{IngredientID: line.IngredientID, Quantity: line.Quantity})
	}
	return Recipe{ID: id, TenantID: tenantID, ProductID: productID, Lines: cleaned, CreatedAt: createdAt}, nil
}

// UnknownIngredientError is the validation error for a recipe line whose
// ingredient the tenant doesn't have.
func UnknownIngredientError(index int) *ValidationError {
	return &ValidationError{Field: fmt.Sprintf("lines[%d].ingredientId", index), Message: "no such ingredient"}
}
