package main

import (
	"net/http"
	"os"
)

func main() {
	a, b := http.NewServeMux(), http.NewServeMux()
	a.HandleFunc("GET /shared", first)
	b.HandleFunc("GET /shared", second)
	b.HandleFunc(os.Getenv("ROUTE"), func(http.ResponseWriter, *http.Request) { unreachable() })
	a.HandleFunc("GET /wrapped", wrap(first))
	shared()
}

func first(http.ResponseWriter, *http.Request)  { shared(); _ = unreachable }
func second(http.ResponseWriter, *http.Request) { shared() }
func shared()                                   { recurse(2) }
func recurse(i int) {
	if i > 0 {
		recurse(i - 1)
	}
}
func unreachable()                             {}
func wrap(h http.HandlerFunc) http.HandlerFunc { return h }
