package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// MaxPriceCents is the highest menu price, 10,000.00. It keeps prices well
// inside the database's INTEGER column.
const MaxPriceCents = 1_000_000

// Product is something on the menu that the till sells, such as a
// cappuccino. It belongs to one tenant. Its recipe is stored separately,
// because recipes are versioned.
type Product struct {
	ID         uuid.UUID
	TenantID   uuid.UUID
	Name       string
	PriceCents int
	CreatedAt  time.Time
}

// ErrProductNameTaken means the tenant already has a product with that
// name, ignoring case.
var ErrProductNameTaken = errors.New("a product with this name already exists")

// NewProduct checks the input and builds a product. The name is cleaned up
// the same way as an ingredient's: "  Flat   white " becomes "Flat white".
func NewProduct(id, tenantID uuid.UUID, name string, priceCents int, createdAt time.Time) (Product, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return Product{}, &ValidationError{Field: "name", Message: "must not be empty"}
	case utf8.RuneCountInString(name) > MaxNameLength:
		return Product{}, &ValidationError{Field: "name", Message: "must be at most 100 characters"}
	case priceCents < 0:
		return Product{}, &ValidationError{Field: "priceCents", Message: "must not be negative"}
	case priceCents > MaxPriceCents:
		return Product{}, &ValidationError{Field: "priceCents", Message: "must be at most 1000000 (10,000.00)"}
	}
	return Product{ID: id, TenantID: tenantID, Name: name, PriceCents: priceCents, CreatedAt: createdAt}, nil
}
