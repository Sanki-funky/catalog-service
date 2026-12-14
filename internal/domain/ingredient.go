// Package domain holds catalog's entities and business rules. It knows
// nothing about HTTP, SQL or NATS.
package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Unit is how an ingredient is measured in recipes and stock.
type Unit string

const (
	Grams       Unit = "g"
	Millilitres Unit = "ml"
	Pieces      Unit = "pcs"
)

// Units lists every valid unit.
var Units = []Unit{Grams, Millilitres, Pieces}

// MaxNameLength is the longest ingredient name, in characters.
const MaxNameLength = 100

// Ingredient is something a bar or café buys and uses in its products,
// such as coffee beans or oat milk. It belongs to one tenant.
type Ingredient struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	Name      string
	Unit      Unit
	CreatedAt time.Time
}

// ErrIngredientNameTaken means the tenant already has an ingredient with
// that name, ignoring case.
var ErrIngredientNameTaken = errors.New("an ingredient with this name already exists")

// ValidationError is input that breaks a business rule. Field names the
// input it's about.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}

// NewIngredient checks the input and builds an ingredient. The name is
// trimmed, and runs of spaces inside it become one space, so "  Oat   milk "
// is stored as "Oat milk".
func NewIngredient(id, tenantID uuid.UUID, name, unit string, createdAt time.Time) (Ingredient, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return Ingredient{}, &ValidationError{Field: "name", Message: "must not be empty"}
	case utf8.RuneCountInString(name) > MaxNameLength:
		return Ingredient{}, &ValidationError{Field: "name", Message: "must be at most 100 characters"}
	}
	parsedUnit, err := ParseUnit(unit)
	if err != nil {
		return Ingredient{}, err
	}
	return Ingredient{ID: id, TenantID: tenantID, Name: name, Unit: parsedUnit, CreatedAt: createdAt}, nil
}

// ParseUnit accepts exactly "g", "ml" or "pcs".
func ParseUnit(raw string) (Unit, error) {
	for _, unit := range Units {
		if raw == string(unit) {
			return unit, nil
		}
	}
	return "", &ValidationError{Field: "unit", Message: `must be "g", "ml" or "pcs"`}
}
