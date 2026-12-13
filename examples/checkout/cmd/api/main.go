// Command api illustrates a checkout endpoint for the architecture viewer.
package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
)

type checkout struct {
	db     *pgxpool.Pool
	cache  *redis.Client
	events *kafka.Writer
}

func main() {
	db, err := pgxpool.New(context.Background(), os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_ADDR")})
	defer cache.Close()
	writer := &kafka.Writer{Addr: kafka.TCP(os.Getenv("KAFKA_ADDR")), Topic: "orders"}
	defer writer.Close()
	api := &checkout{db, cache, writer}
	http.HandleFunc("POST /orders", api.place)
	http.HandleFunc("GET /orders/{id}", api.status)
	log.Print(http.ListenAndServe("127.0.0.1:8099", nil))
}

func (c *checkout) place(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var id string
	if err := c.db.QueryRow(ctx, "INSERT INTO orders DEFAULT VALUES RETURNING id").Scan(&id); err != nil {
		http.Error(w, "insert failed", 500)
		return
	}
	if err := c.events.WriteMessages(ctx, kafka.Message{Value: []byte(id)}); err != nil {
		http.Error(w, "publish failed", 503)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(id))
}

func (c *checkout) status(w http.ResponseWriter, r *http.Request) {
	value, err := c.cache.Get(r.Context(), "order:"+r.PathValue("id")).Result()
	if err != nil {
		http.Error(w, "not cached", 404)
		return
	}
	_, _ = w.Write([]byte(value))
}
