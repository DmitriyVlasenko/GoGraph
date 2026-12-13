// Command login is a stub for exploring the architecture view.
// It performs no authentication and accepts no credentials.
package main

import (
	"log"
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", login)
	log.Fatal(http.ListenAndServe("127.0.0.1:8089", mux))
}

func login(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
