package main

import (
	"database/sql"
	"net/http"
	"os"
)

type local struct{}

func (local) HandleFunc(string, http.HandlerFunc) {}

func handle(http.ResponseWriter, *http.Request) {}

func main() {
	const prefix = "GET "
	http.HandleFunc(prefix+"/health", handle)
	http.HandleFunc(os.Getenv("ROUTE"), handle)
	local{}.HandleFunc("/ignore", handle)
	_, _ = sql.Open("sqlite", "secret-dsn")
}
