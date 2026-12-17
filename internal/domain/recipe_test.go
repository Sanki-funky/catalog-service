package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNewRecipeKeepsTheLines(t *testing.T) {
	coffee, milk := uuid.New(), uuid.New()
	lines := []RecipeLine{
		{IngredientID: coffee, Quantity: 18, IngredientName: "ignored"},
		{IngredientID: milk, Quantity: 150},
	}
	recipe, err := NewRecipe(uuid.New(), uuid.New(), uuid.New(), lines, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	want := []RecipeLine{{IngredientID: coffee, Quantity: 18}, {IngredientID: milk, Quantity: 150}}
	if len(recipe.Lines) != 2 || recipe.Lines[0] != want[0] || recipe.Lines[1] != want[1] {
		t.Errorf("lines = %+v, want %+v", recipe.Lines, want)
	}
	if recipe.Version != 0 {
		t.Errorf("version = %d, want 0 until the repository assigns one", recipe.Version)
	}
}

func TestNewRecipeRejectsInvalidLines(t *testing.T) {
	coffee := uuid.New()
	tooMany := make([]RecipeLine, MaxRecipeLines+1)
	for i := range tooMany {
		tooMany[i] = RecipeLine{IngredientID: uuid.New(), Quantity: 1}
	}
	tests := []struct {
		name      string
		lines     []RecipeLine
		wantField string
	}{
		{"no lines", nil, "lines"},
		{"too many lines", tooMany, "lines"},
		{"missing ingredient", []RecipeLine{{Quantity: 18}}, "lines[0].ingredientId"},
		{"ingredient twice", []RecipeLine{{IngredientID: coffee, Quantity: 18}, {IngredientID: coffee, Quantity: 2}}, "lines[1].ingredientId"},
		{"zero quantity", []RecipeLine{{IngredientID: coffee, Quantity: 0}}, "lines[0].quantity"},
		{"negative quantity", []RecipeLine{{IngredientID: coffee, Quantity: -18}}, "lines[0].quantity"},
		{"quantity too large", []RecipeLine{{IngredientID: coffee, Quantity: MaxQuantity + 1}}, "lines[0].quantity"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewRecipe(uuid.New(), uuid.New(), uuid.New(), test.lines, time.Now())
			var invalid *ValidationError
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want a ValidationError", err)
			}
			if invalid.Field != test.wantField {
				t.Errorf("field = %q, want %q", invalid.Field, test.wantField)
			}
		})
	}
}
