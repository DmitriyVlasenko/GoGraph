package main

import (
	"context"
	"net/http"
	"os"
	"path"

	"example.com/routers/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/gorilla/mux"
)

func main() {
	r := chi.NewRouter()
	r.Get("/health", health)
	sub := chi.NewRouter()
	register(sub)
	handlers.Register(sub)
	r.Mount("/api", sub)
	r.Route("/catalog", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.With(middleware).MethodFunc(http.MethodGet, "/{id:[0-9]+}", health)
			r.Get("/files/*", health)
		})
	})
	unknown := chi.NewRouter()
	unknown.Head("/unknown", health)
	r.Mount(os.Getenv("PREFIX"), unknown)

	m := mux.NewRouter()
	api := m.PathPrefix("/v2/").Subrouter()
	api.HandleFunc("/items", health).Methods(http.MethodGet, "post")
	api.Methods(http.MethodDelete).Path("/items/{id}").HandlerFunc(health)
	route := api.HandleFunc("/save", health)
	route.Methods(http.MethodPut)
	api.Handle("/any", http.HandlerFunc(health))
	api.HandleFunc("/computed", health).Methods(os.Getenv("METHOD"))
	api.PathPrefix("/assets/").HandlerFunc(health)
	m.PathPrefix(os.Getenv("PREFIX")).Subrouter().HandleFunc("/unknown", health)
	joined := joinPrefix(os.Getenv("PREFIX"), "/joined/{id}")
	m.HandleFunc(joined, health).Methods("GET")
	m.HandleFunc(path.Join("/fixed", "/joined"), health).Methods("POST")
	changed := "/not-evidence"
	changed = path.Join("/fixed", os.Getenv("SUFFIX"))
	m.HandleFunc(changed, health).Methods("PUT")
	m.HandleFunc("/"+os.Getenv("NAME")+"/tail", health).Methods("DELETE")
	foreignRouter().HandleFunc("/router-local", health).Methods("PATCH")
	pathRequests(context.Background(), os.Getenv("URL"))
}

func joinPrefix(prefix, suffix string) string { return path.Join(prefix, suffix) }

func foreignRouter() *mux.Router { return mux.NewRouter() }

func pathRequests(ctx context.Context, address string) {
	known, _ := http.NewRequest(http.MethodPost, "https://fixture-secret.invalid/report?key=fixture-private", nil)
	known.Header.Set("Accept", "application/json")
	_, _ = http.DefaultClient.Do(known.WithContext(ctx))

	methodOnly, _ := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	_, _ = http.DefaultClient.Do(methodOnly)

	mutated, _ := http.NewRequest(http.MethodDelete, "https://fixture-secret.invalid/not-evidence", nil)
	mutated.Method = http.MethodPut
	_, _ = http.DefaultClient.Do(mutated)
}

func register(r chi.Router) {
	sub := chi.NewRouter()
	sub.Post("/entries", handler{}.save)
	r.Mount("/write", sub)
}

type handler struct{}

func (handler) save(w http.ResponseWriter, r *http.Request) { health(w, r) }
func health(w http.ResponseWriter, _ *http.Request)         { w.WriteHeader(http.StatusNoContent) }
func middleware(next http.Handler) http.Handler             { return next }
