package main

import (
	"database/sql"
	"net/http"
	"os"
)

func main() {
	_, _ = http.Get("https://user:secret@example.invalid/health?token=secret#hidden")
	_, _ = http.DefaultClient.Get(os.Getenv("DEST"))
	_, _ = http.Post("https://example.invalid/health", "text/plain", nil)
	run(probe{})
}

type probe struct{}

func (probe) check() { _, _ = sql.Open("sqlite", "secret-dsn") }

func run(p interface{ check() }) { p.check() }
