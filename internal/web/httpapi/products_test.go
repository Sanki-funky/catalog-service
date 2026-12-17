package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
)

// memoryProductRepo is an in-memory usecase.ProductRepository. It enforces
// unique names per tenant like the real table does.
type memoryProductRepo struct {
	mu       sync.Mutex
	products []domain.Product
}

func (m *memoryProductRepo) Create(_ context.Context, product domain.Product) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.products {
		if existing.TenantID == product.TenantID && strings.EqualFold(existing.Name, product.Name) {
			return domain.ErrProductNameTaken
		}
	}
	m.products = append(m.products, product)
	return nil
}

func (m *memoryProductRepo) List(_ context.Context, tenantID uuid.UUID) ([]domain.Product, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found []domain.Product
	for _, product := range m.products {
		if product.TenantID == tenantID {
			found = append(found, product)
		}
	}
	return found, nil
}

func TestCreateProduct(t *testing.T) {
	api := newTestAPI()
	response := api.call(http.MethodPost, "/products", tenantA, `{"name": " Cappuccino ", "priceCents": 350}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", response.Code, response.Body.String())
	}
	got := decode[map[string]any](t, response)
	if got["name"] != "Cappuccino" || got["priceCents"] != float64(350) || got["id"] == "" || got["createdAt"] == "" {
		t.Errorf("body = %v", got)
	}
	if _, leaked := got["tenantId"]; leaked {
		t.Error("the response includes the tenant id")
	}
	if len(api.products.products) != 1 || api.products.products[0].TenantID.String() != tenantA {
		t.Errorf("stored %+v, want one product of tenant A", api.products.products)
	}
}

func TestCreateProductRejectsBadRequests(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
		detail     string
	}{
		{"not JSON", `name=Cappuccino`, http.StatusBadRequest, "not valid JSON"},
		{"unknown field", `{"name": "Cappuccino", "price": 350}`, http.StatusBadRequest, "price"},
		{"price as text", `{"name": "Cappuccino", "priceCents": "3.50"}`, http.StatusBadRequest, "priceCents"},
		{"empty name", `{"name": " ", "priceCents": 350}`, http.StatusUnprocessableEntity, "name: must not be empty"},
		{"negative price", `{"name": "Cappuccino", "priceCents": -1}`, http.StatusUnprocessableEntity, "priceCents: must not be negative"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			api := newTestAPI()
			expectProblem(t, api.call(http.MethodPost, "/products", tenantA, test.body), test.status, test.detail)
			if len(api.products.products) != 0 {
				t.Error("a product was stored")
			}
		})
	}
}

func TestCreateProductWithATakenName(t *testing.T) {
	api := newTestAPI()
	api.call(http.MethodPost, "/products", tenantA, `{"name": "Cappuccino", "priceCents": 350}`)
	response := api.call(http.MethodPost, "/products", tenantA, `{"name": "CAPPUCCINO", "priceCents": 350}`)
	expectProblem(t, response, http.StatusConflict, "already exists")
}

func TestListProducts(t *testing.T) {
	api := newTestAPI()
	api.call(http.MethodPost, "/products", tenantA, `{"name": "Cappuccino", "priceCents": 350}`)
	response := api.call(http.MethodGet, "/products", tenantA, "")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
	got := decode[productListResponse](t, response)
	if len(got.Items) != 1 || got.Items[0].Name != "Cappuccino" || got.Items[0].PriceCents != 350 {
		t.Errorf("items = %+v, want Cappuccino for 350", got.Items)
	}
}

func TestListProductsIsAnEmptyArrayNotNull(t *testing.T) {
	response := newTestAPI().call(http.MethodGet, "/products", tenantA, "")
	if strings.TrimSpace(response.Body.String()) != `{"items":[]}` {
		t.Errorf("body = %s, want {\"items\":[]}", response.Body.String())
	}
}

func TestTenantsOnlySeeTheirOwnProducts(t *testing.T) {
	api := newTestAPI()
	api.call(http.MethodPost, "/products", tenantA, `{"name": "Cappuccino", "priceCents": 350}`)
	if response := api.call(http.MethodPost, "/products", tenantB, `{"name": "Cappuccino", "priceCents": 320}`); response.Code != http.StatusCreated {
		t.Fatalf("tenant B could not create Cappuccino: %d %s", response.Code, response.Body.String())
	}
	api.call(http.MethodPost, "/products", tenantB, `{"name": "Espresso", "priceCents": 180}`)

	listA := decode[productListResponse](t, api.call(http.MethodGet, "/products", tenantA, ""))
	listB := decode[productListResponse](t, api.call(http.MethodGet, "/products", tenantB, ""))
	if len(listA.Items) != 1 || len(listB.Items) != 2 {
		t.Errorf("tenant A sees %d products, B sees %d; want 1 and 2", len(listA.Items), len(listB.Items))
	}
}

func TestProductRoutesNeedATenant(t *testing.T) {
	api := newTestAPI()
	expectProblem(t, api.call(http.MethodGet, "/products", "", ""), http.StatusBadRequest, "is required")
	expectProblem(t, api.call(http.MethodPost, "/products", "", `{"name": "Cappuccino", "priceCents": 350}`), http.StatusBadRequest, "is required")
	if len(api.products.products) != 0 {
		t.Error("a product was stored without a tenant")
	}
}
