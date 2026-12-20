package orders

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"se-software-design-hw-4/internal/httpapi"
)

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", s.create)
	mux.HandleFunc("GET /orders", s.list)
	mux.HandleFunc("GET /orders/{id}", s.get)
	return mux
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	user, ok := httpapi.User(w, r)
	if !ok {
		return
	}
	var body struct {
		Amount      int64  `json:"amount"`
		Description string `json:"description"`
	}
	if !httpapi.Decode(w, r, &body) {
		return
	}
	order, err := s.Create(r.Context(), user, body.Amount, body.Description)
	switch {
	case errors.Is(err, ErrInvalidOrder):
		httpapi.Error(w, http.StatusBadRequest, err.Error())
	case err != nil:
		httpapi.InternalError(w, err)
	default:
		httpapi.JSON(w, http.StatusCreated, order)
	}
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	user, ok := httpapi.User(w, r)
	if !ok {
		return
	}
	orders, err := s.List(r.Context(), user)
	if err != nil {
		httpapi.InternalError(w, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, orders)
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	user, ok := httpapi.User(w, r)
	if !ok {
		return
	}
	order, err := s.Get(r.Context(), user, r.PathValue("id"))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpapi.Error(w, http.StatusNotFound, "order not found")
	case err != nil:
		httpapi.InternalError(w, err)
	default:
		httpapi.JSON(w, http.StatusOK, order)
	}
}
