package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/internal/usecase"
)

// ingredientHandlers maps HTTP requests to the ingredient use cases. The
// request and response shapes are documented in api/openapi.yaml.
type ingredientHandlers struct {
	ingredients *usecase.Ingredients
	logger      *slog.Logger
}

type ingredientResponse struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Unit      string    `json:"unit"`
	CreatedAt time.Time `json:"createdAt"`
}

func toIngredientResponse(ingredient domain.Ingredient) ingredientResponse {
	return ingredientResponse{
		ID:        ingredient.ID,
		Name:      ingredient.Name,
		Unit:      string(ingredient.Unit),
		CreatedAt: ingredient.CreatedAt,
	}
}

type createIngredientRequest struct {
	Name string `json:"name"`
	Unit string `json:"unit"`
}

// create handles POST /ingredients.
func (h ingredientHandlers) create(w http.ResponseWriter, r *http.Request) {
	var body createIngredientRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	ingredient, err := h.ingredients.Create(r.Context(), usecase.CreateIngredient{Name: body.Name, Unit: body.Unit})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toIngredientResponse(ingredient))
}

type ingredientListResponse struct {
	Items []ingredientResponse `json:"items"`
}

// list handles GET /ingredients.
func (h ingredientHandlers) list(w http.ResponseWriter, r *http.Request) {
	ingredients, err := h.ingredients.List(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	// An object rather than a bare array, so fields such as a page cursor
	// can be added later without breaking clients.
	response := ingredientListResponse{Items: make([]ingredientResponse, 0, len(ingredients))}
	for _, ingredient := range ingredients {
		response.Items = append(response.Items, toIngredientResponse(ingredient))
	}
	writeJSON(w, http.StatusOK, response)
}

// writeError turns a use case error into a response. Expected errors get a
// helpful message. Anything else is a bug or an outage: it's logged, and the
// client only gets a generic message, so no internals leak.
func (h ingredientHandlers) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *domain.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeProblem(w, http.StatusUnprocessableEntity, invalid.Error())
	case errors.Is(err, domain.ErrIngredientNameTaken):
		writeProblem(w, http.StatusConflict, err.Error())
	default:
		h.logger.ErrorContext(r.Context(), "request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeProblem(w, http.StatusInternalServerError, "something went wrong; try again later")
	}
}
