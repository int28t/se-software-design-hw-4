package payments

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"se-software-design-hw-4/internal/httpapi"
)

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /payments/account", s.create)
	mux.HandleFunc("GET /payments/account", s.balance)
	mux.HandleFunc("POST /payments/account/top-ups", s.topUp)
	return mux
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	user, ok := httpapi.User(w, r)
	if !ok {
		return
	}
	a, err := s.Create(r.Context(), user)
	switch {
	case errors.Is(err, ErrExists):
		httpapi.Error(w, http.StatusConflict, err.Error())
	case err != nil:
		httpapi.InternalError(w, err)
	default:
		httpapi.JSON(w, http.StatusCreated, a)
	}
}

func (s *Service) balance(w http.ResponseWriter, r *http.Request) {
	user, ok := httpapi.User(w, r)
	if !ok {
		return
	}
	a, err := s.Balance(r.Context(), user)
	s.respond(w, a, err)
}

func (s *Service) topUp(w http.ResponseWriter, r *http.Request) {
	user, ok := httpapi.User(w, r)
	if !ok {
		return
	}
	var body struct {
		Amount int64 `json:"amount"`
	}
	if !httpapi.Decode(w, r, &body) {
		return
	}
	a, err := s.TopUp(r.Context(), user, body.Amount)
	s.respond(w, a, err)
}

func (s *Service) respond(w http.ResponseWriter, a Account, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpapi.Error(w, http.StatusNotFound, "account not found")
	case errors.Is(err, ErrAmount):
		httpapi.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrOverflow):
		httpapi.Error(w, http.StatusConflict, err.Error())
	case err != nil:
		httpapi.InternalError(w, err)
	default:
		httpapi.JSON(w, http.StatusOK, a)
	}
}
