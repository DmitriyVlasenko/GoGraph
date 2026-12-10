// Package httpapi exposes the shop over HTTP.
package httpapi

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"example.com/bookshop/catalog"
	"example.com/bookshop/orders"
	"example.com/bookshop/store"
)

// Server routes HTTP requests to the catalog and the order service.
type Server struct {
	mux    *http.ServeMux
	books  store.Repository
	orders *orders.Service
}

// NewServer wires the routes.
func NewServer(books store.Repository, svc *orders.Service) *Server {
	s := &Server{mux: http.NewServeMux(), books: books, orders: svc}
	s.mux.HandleFunc("GET /books", s.handleListBooks)
	s.mux.HandleFunc("POST /orders", s.handlePlaceOrder)
	return s
}

// ServeHTTP makes Server an http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleListBooks(w http.ResponseWriter, r *http.Request) {
	books, err := s.books.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

func (s *Server) handlePlaceOrder(w http.ResponseWriter, r *http.Request) {
	qty, err := strconv.Atoi(r.FormValue("qty"))
	if err != nil {
		http.Error(w, "qty must be a number", http.StatusBadRequest)
		return
	}
	o, err := s.orders.PlaceOrder(r.Context(), r.FormValue("book"), qty)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

// writeError maps domain errors to HTTP status codes.
func writeError(w http.ResponseWriter, err error) {
	var oos *catalog.OutOfStockError
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.As(err, &oos):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

// Logging logs every request with its duration.
func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %v", r.Method, r.URL.Path, time.Since(start))
	})
}
