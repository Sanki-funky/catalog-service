package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/internal/usecase"
)

// recipeHandlers maps HTTP requests to the recipe use cases.
type recipeHandlers struct {
	recipes *usecase.Recipes
	logger  *slog.Logger
}

type recipeLineResponse struct {
	IngredientID   uuid.UUID `json:"ingredientId"`
	IngredientName string    `json:"ingredientName"`
	Unit           string    `json:"unit"`
	Quantity       int       `json:"quantity"`
}

type recipeResponse struct {
	ID        uuid.UUID            `json:"id"`
	ProductID uuid.UUID            `json:"productId"`
	Version   int                  `json:"version"`
	Lines     []recipeLineResponse `json:"lines"`
	CreatedAt time.Time            `json:"createdAt"`
}

func toRecipeResponse(recipe domain.Recipe) recipeResponse {
	lines := make([]recipeLineResponse, 0, len(recipe.Lines))
	for _, line := range recipe.Lines {
		lines = append(lines, recipeLineResponse{
			IngredientID:   line.IngredientID,
			IngredientName: line.IngredientName,
			Unit:           string(line.Unit),
			Quantity:       line.Quantity,
		})
	}
	return recipeResponse{
		ID:        recipe.ID,
		ProductID: recipe.ProductID,
		Version:   recipe.Version,
		Lines:     lines,
		CreatedAt: recipe.CreatedAt,
	}
}

type createRecipeRequest struct {
	Lines []struct {
		IngredientID uuid.UUID `json:"ingredientId"`
		Quantity     int       `json:"quantity"`
	} `json:"lines"`
}

// create handles POST /products/{id}/recipe: it saves a new version.
func (h recipeHandlers) create(w http.ResponseWriter, r *http.Request) {
	productID, ok := productIDFromPath(w, r)
	if !ok {
		return
	}
	var body createRecipeRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	input := usecase.CreateRecipe{ProductID: productID}
	for _, line := range body.Lines {
		input.Lines = append(input.Lines, usecase.RecipeLineInput{IngredientID: line.IngredientID, Quantity: line.Quantity})
	}
	recipe, err := h.recipes.Create(r.Context(), input)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toRecipeResponse(recipe))
}

// get handles GET /products/{id}/recipe: the latest version, or the one
// named by ?version=N.
func (h recipeHandlers) get(w http.ResponseWriter, r *http.Request) {
	productID, ok := productIDFromPath(w, r)
	if !ok {
		return
	}
	version := 0
	if raw := r.URL.Query().Get("version"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			writeProblem(w, http.StatusBadRequest, "version must be a whole number, 1 or more")
			return
		}
		version = parsed
	}
	recipe, err := h.recipes.Get(r.Context(), productID, version)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toRecipeResponse(recipe))
}

// productIDFromPath reads {id} from the path. On an invalid id it writes a
// 400 response and returns false.
func productIDFromPath(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := r.PathValue("id")
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 {
		writeProblem(w, http.StatusBadRequest, "the product id must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

// writeError turns a use case error into a response, the same way as for
// ingredients and products.
func (h recipeHandlers) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *domain.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeProblem(w, http.StatusUnprocessableEntity, invalid.Error())
	case errors.Is(err, domain.ErrProductNotFound):
		writeProblem(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrRecipeNotFound):
		writeProblem(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrRecipeChanged):
		writeProblem(w, http.StatusConflict, err.Error())
	default:
		h.logger.ErrorContext(r.Context(), "request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeProblem(w, http.StatusInternalServerError, "something went wrong; try again later")
	}
}
