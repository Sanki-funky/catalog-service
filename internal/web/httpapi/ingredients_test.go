package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
)

// memoryRepo is an in-memory usecase.IngredientRepository, enough to test
// the HTTP layer without a database. It enforces unique names per tenant
// like the real table does.
type memoryRepo struct {
	mu          sync.Mutex
	ingredients []domain.Ingredient
	err         error // returned by every call when set
}

func (m *memoryRepo) Create(_ context.Context, ingredient domain.Ingredient) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	for _, existing := range m.ingredients {
		if existing.TenantID == ingredient.TenantID && strings.EqualFold(existing.Name, ingredient.Name) {
			return domain.ErrIngredientNameTaken
		}
	}
	m.ingredients = append(m.ingredients, ingredient)
	return nil
}

func (m *memoryRepo) List(_ context.Context, tenantID uuid.UUID) ([]domain.Ingredient, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	var found []domain.Ingredient
	for _, ingredient := range m.ingredients {
		if ingredient.TenantID == tenantID {
			found = append(found, ingredient)
		}
	}
	return found, nil
}

const (
	tenantA = "0193f3c2-1111-7000-8000-00000000000a"
	tenantB = "0193f3c2-1111-7000-8000-00000000000b"
)

// call sends a request as the given tenant; an empty tenant sends no header.
func (api testAPI) call(method, path, tenantID, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if tenantID != "" {
		request.Header.Set(TenantHeader, tenantID)
	}
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	api.handler.ServeHTTP(response, request)
	return response
}

func decode[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var body T
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not the expected JSON: %v", response.Body.String(), err)
	}
	return body
}

func expectProblem(t *testing.T, response *httptest.ResponseRecorder, status int, detailContains string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body %s", response.Code, status, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", got)
	}
	body := decode[problem](t, response)
	if body.Status != status || !strings.Contains(body.Detail, detailContains) {
		t.Errorf("problem = %+v, want status %d and a detail containing %q", body, status, detailContains)
	}
}

func TestCreateIngredient(t *testing.T) {
	api := newTestAPI()
	response := api.call(http.MethodPost, "/ingredients", tenantA, `{"name": "  Oat milk ", "unit": "ml"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", response.Code, response.Body.String())
	}
	got := decode[map[string]any](t, response)
	if got["name"] != "Oat milk" || got["unit"] != "ml" || got["id"] == "" || got["createdAt"] == "" {
		t.Errorf("body = %v", got)
	}
	if _, leaked := got["tenantId"]; leaked {
		t.Error("the response includes the tenant id")
	}
	if len(api.repo.ingredients) != 1 || api.repo.ingredients[0].TenantID.String() != tenantA {
		t.Errorf("stored %+v, want one ingredient of tenant A", api.repo.ingredients)
	}
}

func TestCreateIngredientRejectsBadRequests(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
		detail     string
	}{
		{"not JSON", `name=Milk`, http.StatusBadRequest, "not valid JSON"},
		{"empty body", ``, http.StatusBadRequest, "invalid body"},
		{"unknown field", `{"name": "Milk", "unti": "ml"}`, http.StatusBadRequest, "unti"},
		{"wrong type", `{"name": 5, "unit": "ml"}`, http.StatusBadRequest, "name must be a string"},
		{"two objects", `{"name": "Milk", "unit": "ml"} {}`, http.StatusBadRequest, "single JSON object"},
		{"too large", `{"name": "` + strings.Repeat("a", maxBodyBytes) + `"}`, http.StatusBadRequest, "at most"},
		{"empty name", `{"name": " ", "unit": "ml"}`, http.StatusUnprocessableEntity, "name: must not be empty"},
		{"unknown unit", `{"name": "Milk", "unit": "l"}`, http.StatusUnprocessableEntity, "unit: must be"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			api := newTestAPI()
			expectProblem(t, api.call(http.MethodPost, "/ingredients", tenantA, test.body), test.status, test.detail)
			if len(api.repo.ingredients) != 0 {
				t.Error("an ingredient was stored")
			}
		})
	}
}

func TestCreateIngredientWithATakenName(t *testing.T) {
	api := newTestAPI()
	api.call(http.MethodPost, "/ingredients", tenantA, `{"name": "Milk", "unit": "ml"}`)
	response := api.call(http.MethodPost, "/ingredients", tenantA, `{"name": "MILK", "unit": "ml"}`)
	expectProblem(t, response, http.StatusConflict, "already exists")
}

func TestListIngredients(t *testing.T) {
	api := newTestAPI()
	api.call(http.MethodPost, "/ingredients", tenantA, `{"name": "Milk", "unit": "ml"}`)
	response := api.call(http.MethodGet, "/ingredients", tenantA, "")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
	got := decode[ingredientListResponse](t, response)
	if len(got.Items) != 1 || got.Items[0].Name != "Milk" {
		t.Errorf("items = %+v, want Milk", got.Items)
	}
}

func TestListIngredientsIsAnEmptyArrayNotNull(t *testing.T) {
	response := newTestAPI().call(http.MethodGet, "/ingredients", tenantA, "")
	if strings.TrimSpace(response.Body.String()) != `{"items":[]}` {
		t.Errorf("body = %s, want {\"items\":[]}", response.Body.String())
	}
}

func TestTenantsOnlySeeTheirOwnIngredients(t *testing.T) {
	api := newTestAPI()
	api.call(http.MethodPost, "/ingredients", tenantA, `{"name": "Milk", "unit": "ml"}`)
	// The same name is allowed for another tenant.
	if response := api.call(http.MethodPost, "/ingredients", tenantB, `{"name": "Milk", "unit": "ml"}`); response.Code != http.StatusCreated {
		t.Fatalf("tenant B could not create Milk: %d %s", response.Code, response.Body.String())
	}
	api.call(http.MethodPost, "/ingredients", tenantB, `{"name": "Sugar", "unit": "g"}`)

	listA := decode[ingredientListResponse](t, api.call(http.MethodGet, "/ingredients", tenantA, ""))
	listB := decode[ingredientListResponse](t, api.call(http.MethodGet, "/ingredients", tenantB, ""))
	if len(listA.Items) != 1 || len(listB.Items) != 2 {
		t.Errorf("tenant A sees %d ingredients, B sees %d; want 1 and 2", len(listA.Items), len(listB.Items))
	}
}

func TestIngredientRoutesNeedATenant(t *testing.T) {
	tests := []struct{ name, tenantID, detail string }{
		{"missing", "", "is required"},
		{"not a UUID", "tenant-a", "must be a UUID"},
		{"nil UUID", "00000000-0000-0000-0000-000000000000", "must be a UUID"},
		{"URN form", "urn:uuid:" + tenantA, "must be a UUID"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			api := newTestAPI()
			expectProblem(t, api.call(http.MethodGet, "/ingredients", test.tenantID, ""), http.StatusBadRequest, test.detail)
			expectProblem(t, api.call(http.MethodPost, "/ingredients", test.tenantID, `{"name": "Milk", "unit": "ml"}`), http.StatusBadRequest, test.detail)
			if len(api.repo.ingredients) != 0 {
				t.Error("an ingredient was stored without a valid tenant")
			}
		})
	}
}

func TestHealthNeedsNoTenant(t *testing.T) {
	if response := newTestAPI().do(http.MethodGet, "/health/ready"); response.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", response.Code)
	}
}

func TestUnexpectedErrorsAreLoggedButNotShown(t *testing.T) {
	api := newTestAPI()
	api.repo.err = errors.New("connection to 10.0.0.7 refused")
	response := api.call(http.MethodGet, "/ingredients", tenantA, "")
	expectProblem(t, response, http.StatusInternalServerError, "something went wrong")
	if strings.Contains(response.Body.String(), "10.0.0.7") {
		t.Error("the response shows the internal error")
	}
	if !strings.Contains(api.logs.String(), "10.0.0.7") {
		t.Error("the internal error was not logged")
	}
}

func TestMetricsUseTheRoutePattern(t *testing.T) {
	api := newTestAPI()
	api.call(http.MethodGet, "/ingredients", tenantA, "")
	metrics := api.do(http.MethodGet, "/metrics").Body.String()
	if !strings.Contains(metrics, `http_requests_total{method="GET",route="/ingredients",status="200"} 1`) {
		t.Error("no request metric for the /ingredients route")
	}
}
