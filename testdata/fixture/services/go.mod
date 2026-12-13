module example.com/services

go 1.22

require (
	github.com/jackc/pgx/v5 v5.0.0
	github.com/redis/go-redis/v9 v9.0.0
	github.com/segmentio/kafka-go v0.0.0
)

replace github.com/redis/go-redis/v9 => ./stubs/redis

replace github.com/segmentio/kafka-go => ./stubs/kafka

replace github.com/jackc/pgx/v5 => ./stubs/pgx
