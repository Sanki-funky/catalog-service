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

// productHandlers maps HTTP requests to the product use cases.
type productHandlers struct {
	products *usecase.Products
	logger   *slog.Logger
}

type productResponse struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PriceCents int       `json:"priceCents"`
	CreatedAt  time.Time `json:"createdAt"`
}

func toProductResponse(product domain.Product) productResponse {
	return productResponse{
		ID:         product.ID,
		Name:       product.Name,
		PriceCents: product.PriceCents,
		CreatedAt:  product.CreatedAt,
	}
}

type createProductRequest struct {
	Name       string `json:"name"`
	PriceCents int    `json:"priceCents"`
}

// create handles POST /products.
func (h productHandlers) create(w http.ResponseWriter, r *http.Request) {
	var body createProductRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	product, err := h.products.Create(r.Context(), usecase.CreateProduct{Name: body.Name, PriceCents: body.PriceCents})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toProductResponse(product))
}

type productListResponse struct {
	Items []productResponse `json:"items"`
}

// list handles GET /products.
func (h productHandlers) list(w http.ResponseWriter, r *http.Request) {
	products, err := h.products.List(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	response := productListResponse{Items: make([]productResponse, 0, len(products))}
	for _, product := range products {
		response.Items = append(response.Items, toProductResponse(product))
	}
	writeJSON(w, http.StatusOK, response)
}

// writeError turns a use case error into a response, the same way as for
// ingredients: expected errors get a helpful message, anything else is
// logged and the client gets a generic one.
func (h productHandlers) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *domain.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeProblem(w, http.StatusUnprocessableEntity, invalid.Error())
	case errors.Is(err, domain.ErrProductNameTaken):
		writeProblem(w, http.StatusConflict, err.Error())
	default:
		h.logger.ErrorContext(r.Context(), "request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeProblem(w, http.StatusInternalServerError, "something went wrong; try again later")
	}
}
