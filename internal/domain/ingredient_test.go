package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNewIngredientCleansUpTheName(t *testing.T) {
	ingredient, err := NewIngredient(uuid.New(), uuid.New(), "  Oat \t  milk\n", "ml", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if ingredient.Name != "Oat milk" || ingredient.Unit != Millilitres {
		t.Errorf("got %q %q, want \"Oat milk\" \"ml\"", ingredient.Name, ingredient.Unit)
	}
}

func TestNewIngredientRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name, ingredientName, unit, wantField string
	}{
		{"empty name", "", "g", "name"},
		{"only spaces", "   ", "g", "name"},
		{"name too long", strings.Repeat("a", MaxNameLength+1), "g", "name"},
		{"unknown unit", "Coffee", "kg", "unit"},
		{"empty unit", "Coffee", "", "unit"},
		{"unit in capitals", "Coffee", "G", "unit"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewIngredient(uuid.New(), uuid.New(), test.ingredientName, test.unit, time.Now())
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

func TestNameLengthCountsCharactersNotBytes(t *testing.T) {
	// "č" is 2 bytes in UTF-8, so this name is 100 characters but 200 bytes.
	name := strings.Repeat("č", MaxNameLength)
	if _, err := NewIngredient(uuid.New(), uuid.New(), name, "pcs", time.Now()); err != nil {
		t.Errorf("a %d-character name was rejected: %v", MaxNameLength, err)
	}
}

func TestParseUnitAcceptsEveryUnit(t *testing.T) {
	for _, unit := range Units {
		if got, err := ParseUnit(string(unit)); err != nil || got != unit {
			t.Errorf("ParseUnit(%q) = %q, %v", unit, got, err)
		}
	}
}
