// Command worker illustrates a Kafka consumer updating Redis.
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
)

func main() {
	cache := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_ADDR")})
	defer cache.Close()
	reader := kafka.NewReader(kafka.ReaderConfig{Brokers: []string{os.Getenv("KAFKA_ADDR")}, Topic: "orders", GroupID: "cache"})
	defer reader.Close()
	if err := consume(context.Background(), reader, cache); err != nil {
		log.Print(err)
	}
}

func consume(ctx context.Context, reader *kafka.Reader, cache *redis.Client) error {
	for {
		msg, err := reader.ReadMessage(ctx)
		if err != nil {
			return err
		}
		if err := cache.Set(ctx, "order:"+string(msg.Value), "received", time.Hour).Err(); err != nil {
			return err
		}
	}
}
