package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNewProductCleansUpTheName(t *testing.T) {
	product, err := NewProduct(uuid.New(), uuid.New(), "  Flat \t  white\n", 380, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if product.Name != "Flat white" || product.PriceCents != 380 {
		t.Errorf("got %q %d, want \"Flat white\" 380", product.Name, product.PriceCents)
	}
}

func TestNewProductAcceptsTheLimits(t *testing.T) {
	for _, price := range []int{0, MaxPriceCents} {
		if _, err := NewProduct(uuid.New(), uuid.New(), "Water", price, time.Now()); err != nil {
			t.Errorf("price %d was rejected: %v", price, err)
		}
	}
}

func TestNewProductRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name, productName string
		priceCents        int
		wantField         string
	}{
		{"empty name", "", 350, "name"},
		{"only spaces", "   ", 350, "name"},
		{"name too long", strings.Repeat("a", MaxNameLength+1), 350, "name"},
		{"negative price", "Cappuccino", -1, "priceCents"},
		{"price too high", "Cappuccino", MaxPriceCents + 1, "priceCents"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewProduct(uuid.New(), uuid.New(), test.productName, test.priceCents, time.Now())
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
