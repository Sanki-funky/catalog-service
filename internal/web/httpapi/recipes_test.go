package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
)

// memoryRecipeRepo is an in-memory usecase.RecipeRepository. Like the real
// one, it checks the product and ingredients against the other in-memory
// repositories and numbers versions per product.
type memoryRecipeRepo struct {
	mu          sync.Mutex
	recipes     []domain.Recipe
	products    *memoryProductRepo
	ingredients *memoryRepo
}

func (m *memoryRecipeRepo) Create(ctx context.Context, recipe domain.Recipe) (domain.Recipe, error) {
	products, _ := m.products.List(ctx, recipe.TenantID)
	if !containsProduct(products, recipe.ProductID) {
		return domain.Recipe{}, domain.ErrProductNotFound
	}
	ingredients, _ := m.ingredients.List(ctx, recipe.TenantID)
	for i, line := range recipe.Lines {
		ingredient, ok := findIngredient(ingredients, line.IngredientID)
		if !ok {
			return domain.Recipe{}, domain.UnknownIngredientError(i)
		}
		recipe.Lines[i].IngredientName = ingredient.Name
		recipe.Lines[i].Unit = ingredient.Unit
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	recipe.Version = 1
	for _, existing := range m.recipes {
		if existing.TenantID == recipe.TenantID && existing.ProductID == recipe.ProductID && existing.Version >= recipe.Version {
			recipe.Version = existing.Version + 1
		}
	}
	m.recipes = append(m.recipes, recipe)
	return recipe, nil
}

func (m *memoryRecipeRepo) Get(ctx context.Context, tenantID, productID uuid.UUID, version int) (domain.Recipe, error) {
	m.mu.Lock()
	var best *domain.Recipe
	for i, recipe := range m.recipes {
		if recipe.TenantID != tenantID || recipe.ProductID != productID {
			continue
		}
		if (version == 0 && (best == nil || recipe.Version > best.Version)) || recipe.Version == version {
			best = &m.recipes[i]
		}
	}
	m.mu.Unlock()
	if best != nil {
		return *best, nil
	}
	products, _ := m.products.List(ctx, tenantID)
	if !containsProduct(products, productID) {
		return domain.Recipe{}, domain.ErrProductNotFound
	}
	return domain.Recipe{}, domain.ErrRecipeNotFound
}

func containsProduct(products []domain.Product, id uuid.UUID) bool {
	for _, product := range products {
		if product.ID == id {
			return true
		}
	}
	return false
}

func findIngredient(ingredients []domain.Ingredient, id uuid.UUID) (domain.Ingredient, bool) {
	for _, ingredient := range ingredients {
		if ingredient.ID == id {
			return ingredient, true
		}
	}
	return domain.Ingredient{}, false
}

// cappuccinoSetup creates a cappuccino, coffee and milk for tenant A through
// the API and returns their ids.
func cappuccinoSetup(t *testing.T, api testAPI) (product, coffee, milk string) {
	t.Helper()
	product = decode[productResponse](t, api.call(http.MethodPost, "/products", tenantA, `{"name": "Cappuccino", "priceCents": 350}`)).ID.String()
	coffee = decode[ingredientResponse](t, api.call(http.MethodPost, "/ingredients", tenantA, `{"name": "Coffee", "unit": "g"}`)).ID.String()
	milk = decode[ingredientResponse](t, api.call(http.MethodPost, "/ingredients", tenantA, `{"name": "Milk", "unit": "ml"}`)).ID.String()
	return product, coffee, milk
}

func recipeBody(coffee, milk string, coffeeGrams int) string {
	return fmt.Sprintf(`{"lines": [{"ingredientId": %q, "quantity": %d}, {"ingredientId": %q, "quantity": 150}]}`, coffee, coffeeGrams, milk)
}

func TestCreateAndGetRecipe(t *testing.T) {
	api := newTestAPI()
	product, coffee, milk := cappuccinoSetup(t, api)

	response := api.call(http.MethodPost, "/products/"+product+"/recipe", tenantA, recipeBody(coffee, milk, 18))
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", response.Code, response.Body.String())
	}
	created := decode[recipeResponse](t, response)
	if created.Version != 1 || len(created.Lines) != 2 {
		t.Fatalf("created %+v, want version 1 with 2 lines", created)
	}

	got := decode[recipeResponse](t, api.call(http.MethodGet, "/products/"+product+"/recipe", tenantA, ""))
	if got.Version != 1 || got.ProductID.String() != product || len(got.Lines) != 2 {
		t.Fatalf("got %+v", got)
	}
	first := got.Lines[0]
	if first.IngredientID.String() != coffee || first.IngredientName != "Coffee" || first.Unit != "g" || first.Quantity != 18 {
		t.Errorf("first line = %+v, want 18 g Coffee", first)
	}
}

func TestSavingARecipeAgainAddsAVersion(t *testing.T) {
	api := newTestAPI()
	product, coffee, milk := cappuccinoSetup(t, api)
	path := "/products/" + product + "/recipe"
	api.call(http.MethodPost, path, tenantA, recipeBody(coffee, milk, 18))
	second := decode[recipeResponse](t, api.call(http.MethodPost, path, tenantA, recipeBody(coffee, milk, 20)))
	if second.Version != 2 {
		t.Fatalf("second save is version %d, want 2", second.Version)
	}

	latest := decode[recipeResponse](t, api.call(http.MethodGet, path, tenantA, ""))
	if latest.Version != 2 || latest.Lines[0].Quantity != 20 {
		t.Errorf("latest = %+v, want version 2 with 20 g coffee", latest)
	}
	first := decode[recipeResponse](t, api.call(http.MethodGet, path+"?version=1", tenantA, ""))
	if first.Version != 1 || first.Lines[0].Quantity != 18 {
		t.Errorf("version 1 = %+v, want 18 g coffee", first)
	}
}

func TestRecipeErrors(t *testing.T) {
	api := newTestAPI()
	product, coffee, milk := cappuccinoSetup(t, api)
	path := "/products/" + product + "/recipe"
	missing := uuid.NewString()

	tests := []struct {
		name, method, path, tenantID, body string
		status                             int
		detail                             string
	}{
		{"no recipe yet", http.MethodGet, path, tenantA, "", http.StatusNotFound, "recipe not found"},
		{"unknown product", http.MethodGet, "/products/" + missing + "/recipe", tenantA, "", http.StatusNotFound, "product not found"},
		{"another tenant's product", http.MethodGet, path, tenantB, "", http.StatusNotFound, "product not found"},
		{"bad product id", http.MethodGet, "/products/cappuccino/recipe", tenantA, "", http.StatusBadRequest, "must be a UUID"},
		{"bad version", http.MethodGet, path + "?version=0", tenantA, "", http.StatusBadRequest, "version must be"},
		{"no lines", http.MethodPost, path, tenantA, `{"lines": []}`, http.StatusUnprocessableEntity, "lines: must contain"},
		{"unknown ingredient", http.MethodPost, path, tenantA, recipeBody(coffee, missing, 18), http.StatusUnprocessableEntity, "lines[1].ingredientId: no such ingredient"},
		{"zero quantity", http.MethodPost, path, tenantA, recipeBody(coffee, milk, 0), http.StatusUnprocessableEntity, "lines[0].quantity"},
		{"save for unknown product", http.MethodPost, "/products/" + missing + "/recipe", tenantA, recipeBody(coffee, milk, 18), http.StatusNotFound, "product not found"},
		{"no tenant", http.MethodGet, path, "", "", http.StatusBadRequest, "is required"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			expectProblem(t, api.call(test.method, test.path, test.tenantID, test.body), test.status, test.detail)
		})
	}
}
