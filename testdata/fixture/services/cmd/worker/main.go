package main

import (
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
)

func main() {
	reader := kafka.NewReader("secret-broker")
	reader.ReadMessage()
	redis.NewClient("secret-host").Set("secret-key", "secret-value")
}
