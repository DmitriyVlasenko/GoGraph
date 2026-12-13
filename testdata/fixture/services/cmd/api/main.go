package main

import (
	"database/sql"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	kv "github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
)

var cache = kv.NewClient("secret-host")
var db = pgxpool.New("secret-dsn")
var broker = kafka.Writer{}

func main() {
	http.HandleFunc("POST /orders", place)
	http.HandleFunc("GET /orders", get)
	_, _ = sql.Open("pgx", "secret-dsn")
	_, _ = sql.Open(os.Getenv("DRIVER"), "secret-dsn")
	kv.Options{}.Get("ignore")
	local{}.WriteMessages("ignore")
}
func place(http.ResponseWriter, *http.Request) {
	db.Exec("secret-sql")
	broker.WriteMessages("secret-payload")
}
func get(http.ResponseWriter, *http.Request) { cache.Get("secret-key") }

type local struct{}

func (local) WriteMessages(string) {}
func unused()                      { _, _ = sql.Open("mysql", "secret-dsn") }
